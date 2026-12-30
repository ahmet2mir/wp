package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/scaffold"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newInitCmd() *cobra.Command {
	var (
		sets       []string
		yes        bool
		force      bool
		template   string
		noTemplate bool
		origin     string
	)
	cmd := &cobra.Command{
		Use:   "init [project | path]",
		Short: "Create a project (or complete an existing one)",
		Long: `Create <project>/workspace/, the git superproject:

  wp project new infrapi           ->  $WP_ROOT/infrapi (default ~/workspaces/projects)
  wp project new ./infrapi         ->  ./infrapi
  wp project new                   ->  the current project (run from it or from its workspace/)

Everything else comes from ~/.config/wp/config.yaml:

  init:
    dirs: [config, private, tests, trash]   # created next to workspace/
    template: workspace                     # rendered into workspace/ (AGENT.md...)

plus a directory per kind. Without init.template only .wp.yaml is written.
On an existing project only missing files are written (--force overwrites),
which makes "wp project new" + "wp repo adopt" the way to migrate an old project.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := defaultRoot()
			projectDir, err := resolveProjectDir(args, root)
			if err != nil {
				return err
			}
			if r, _ := filepath.Abs(root); r == projectDir {
				return fmt.Errorf("%s is the projects root, not a project: wp project new <name>", projectDir)
			}
			user, err := workspace.LoadUser()
			if err != nil {
				return err
			}
			project := filepath.Base(projectDir)
			wsDir := filepath.Join(projectDir, "workspace")
			fmt.Fprintf(os.Stderr, "%s project %s in %s\n", bold("init"), bold(project), projectDir)

			if !cmd.Flags().Changed("template") {
				template = user.Init.Template
			}
			if noTemplate {
				template = ""
			}
			values, err := parseSets(sets)
			if err != nil {
				return err
			}
			var tpl *scaffold.Template
			if template != "" {
				eff := workspace.Effective(user.Settings, workspace.Settings{})
				values["Name"], values["Project"] = project, project
				values["Kind"], values["Path"] = "workspace", wsDir
				values["remote"], values["branch"] = eff.Remote, eff.Branch

				// Templates of an existing workspace (.wp/templates) apply too.
				var existing *workspace.Workspace
				if _, err := os.Stat(filepath.Join(wsDir, workspace.ManifestName)); err == nil {
					existing, _ = workspace.LoadAt(wsDir)
				}
				tpl, err = registry(existing).Find(template)
				if err != nil {
					return err
				}
				if err := tpl.Resolve(values, asker(yes)); err != nil {
					return err
				}
			}
			// Nothing is created before the template is found and answered.
			for _, d := range append([]string{"workspace"}, user.Init.Dirs...) {
				if err := os.MkdirAll(filepath.Join(projectDir, filepath.FromSlash(d)), 0o755); err != nil {
					return err
				}
			}
			if tpl != nil {
				res, err := tpl.Render(wsDir, values, force)
				if err != nil {
					return err
				}
				for _, f := range res.Created {
					fmt.Printf("  %s %s\n", badge("create"), filepath.Join("workspace", f))
				}
				for _, f := range res.Skipped {
					fmt.Printf("  %s %s\n", badge("exists"), filepath.Join("workspace", f))
				}
			}
			manifest := filepath.Join(wsDir, workspace.ManifestName)
			if _, err := os.Stat(manifest); os.IsNotExist(err) {
				if err := os.WriteFile(manifest, []byte("project: "+project+"\n"), 0o644); err != nil {
					return err
				}
				fmt.Printf("  %s %s\n", badge("create"), filepath.Join("workspace", workspace.ManifestName))
			}

			ws, err := workspace.LoadAt(wsDir)
			if err != nil {
				return err
			}
			for _, k := range ws.KindNames() {
				if err := ensureDir(filepath.Join(wsDir, filepath.FromSlash(ws.Config.Kinds[k].Path))); err != nil {
					return err
				}
			}

			if !git.IsRepo(wsDir) {
				if _, err := git.Run(wsDir, "init", "--quiet", "--initial-branch="+ws.Config.Branch); err != nil {
					return err
				}
				fmt.Printf("  %s git repository (branch %s)\n", badge("init"), ws.Config.Branch)
			}
			if origin == "" {
				origin, _ = values["workspace_remote"].(string)
			}
			if origin != "" && git.RemoteURL(wsDir, "origin") == "" {
				if _, err := git.Run(wsDir, "remote", "add", "origin", origin); err != nil {
					return err
				}
				fmt.Printf("  %s origin %s\n", badge("remote"), origin)
			}
			if _, err := ws.UpdateAgent(); err != nil {
				return err
			}

			fmt.Printf("\nNext:\n  wp o %s\n  wp repo add <kind> <name> [--url <git url>]\n  wp project check\n", project)
			if len(ws.Config.Kinds) == 0 {
				fmt.Printf("  %s no kind defined yet: add kinds: to %s (wp config edit)\n", badge("note"), workspace.UserConfigPath())
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&sets, "set", nil, "answer a template question (key=value), repeatable")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "accept defaults, ask nothing")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite existing files")
	cmd.Flags().StringVarP(&template, "template", "t", "", "workspace template (default: init.template of the user config)")
	cmd.Flags().BoolVar(&noTemplate, "no-template", false, "render no template, only write .wp.yaml")
	cmd.Flags().StringVar(&origin, "origin", "", "origin remote of the workspace repository")
	return cmd
}

func resolveProjectDir(args []string, root string) (string, error) {
	var dir string
	switch {
	case len(args) == 0:
		// Only an existing project: the current directory must be the
		// project (holding workspace/) or its workspace.
		cwd, err := filepath.Abs(g.dir)
		if err != nil {
			return "", err
		}
		switch {
		case filepath.Base(cwd) == "workspace":
			dir = filepath.Dir(cwd)
		case isDir(filepath.Join(cwd, "workspace")):
			dir = cwd
		default:
			return "", fmt.Errorf("%s is not a project (no workspace/ directory): give a name, e.g. wp project new my-project", cwd)
		}
	case strings.ContainsAny(args[0], `/\`) || strings.HasPrefix(args[0], "."):
		dir = args[0]
	default:
		if err := validName(args[0]); err != nil {
			return "", err
		}
		dir = filepath.Join(root, args[0])
	}
	return filepath.Abs(dir)
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// ensureDir creates dir and keeps it in git with a .gitkeep when empty.
func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) > 0 {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".gitkeep"), nil, 0o644)
}
