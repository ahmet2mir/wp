package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/workspace"
)

// WorkspaceTemplate is the template rendered by `wp init`.
const WorkspaceTemplate = "_workspace"

func newInitCmd() *cobra.Command {
	var (
		root     string
		sets     []string
		yes      bool
		force    bool
		template string
	)
	cmd := &cobra.Command{
		Use:   "init [project | path]",
		Short: "Create a project (or complete an existing one)",
		Long: `Create a project directory with its private folders and its workspace:

  wp init infrapi           ->  $WP_ROOT/infrapi (default ~/workspaces/projects)
  wp init ./infrapi         ->  ./infrapi
  wp init                   ->  the current project (run from it or from its workspace/)

On an existing project only missing files are written (--force overwrites),
which makes "wp init" + "wp adopt" the way to migrate an old project.

The remote pattern, branch and kinds come from ~/.config/wp/config.yaml
(wp config init); the generated .wp.yaml only names the project and can
override them.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			projectDir, err := resolveProjectDir(args, root)
			if err != nil {
				return err
			}
			if r, _ := filepath.Abs(root); r == projectDir {
				return fmt.Errorf("%s is the projects root, not a project: wp init <name>", projectDir)
			}
			project := filepath.Base(projectDir)
			wsDir := filepath.Join(projectDir, "workspace")

			for _, d := range append(workspace.PrivateDirs, "workspace") {
				if err := os.MkdirAll(filepath.Join(projectDir, d), 0o755); err != nil {
					return err
				}
			}
			// Private folders must not be readable by others.
			for _, d := range []string{"config", "private"} {
				_ = os.Chmod(filepath.Join(projectDir, d), 0o700)
			}

			values, err := parseSets(sets)
			if err != nil {
				return err
			}
			user, err := workspace.LoadUser()
			if err != nil {
				return err
			}
			eff := workspace.Effective(user.Settings, workspace.Settings{})
			values["Name"], values["Project"] = project, project
			values["Kind"], values["Path"] = "workspace", wsDir
			values["remote"], values["branch"] = eff.Remote, eff.Branch

			// Templates from an existing workspace (.wp/templates) apply too.
			var existing *workspace.Workspace
			if _, err := os.Stat(filepath.Join(wsDir, workspace.ManifestName)); err == nil {
				existing, _ = workspace.LoadAt(wsDir)
			}
			tpl, err := registry(existing).Find(template)
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "%s project %s in %s\n", bold("init"), bold(project), projectDir)
			if err := tpl.Resolve(values, asker(yes)); err != nil {
				return err
			}
			res, err := tpl.Render(wsDir, values, force)
			if err != nil {
				return err
			}
			for _, f := range res.Created {
				fmt.Printf("  %s %s\n", green("create"), filepath.Join("workspace", f))
			}
			for _, f := range res.Skipped {
				fmt.Printf("  %s %s\n", dim("exists"), filepath.Join("workspace", f))
			}

			ws, err := workspace.LoadAt(wsDir)
			if err != nil {
				return err
			}
			dirs := []string{"bin"}
			for _, k := range ws.KindNames() {
				dirs = append(dirs, ws.Config.Kinds[k].Path)
			}
			for _, d := range dirs {
				if err := ensureDir(filepath.Join(wsDir, d)); err != nil {
					return err
				}
			}

			if !git.IsRepo(wsDir) {
				if _, err := git.Run(wsDir, "init", "--quiet", "--initial-branch="+ws.Config.Branch); err != nil {
					return err
				}
				fmt.Printf("  %s git repository (branch %s)\n", green("init"), ws.Config.Branch)
			}
			if url, _ := values["workspace_remote"].(string); url != "" && git.RemoteURL(wsDir, "origin") == "" {
				if _, err := git.Run(wsDir, "remote", "add", "origin", url); err != nil {
					return err
				}
				fmt.Printf("  %s origin %s\n", green("remote"), url)
			}
			if _, err := ws.UpdateAgent(); err != nil {
				return err
			}

			fmt.Printf("\nNext:\n  cd %s\n  wp add chart my-app        # scaffold a new repository\n  wp add code my-lib --url git@...  # or add an existing one\n  wp check\n", wsDir)
			return nil
		},
	}
	cmd.Flags().StringVar(&root, "root", defaultRoot(), "directory holding projects ($WP_ROOT)")
	cmd.Flags().StringArrayVar(&sets, "set", nil, "answer a template question (key=value), repeatable")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "accept defaults, ask nothing")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite existing files")
	cmd.Flags().StringVarP(&template, "template", "t", WorkspaceTemplate, "workspace skeleton template")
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
			return "", fmt.Errorf("%s is not a project (no workspace/ directory): give a name, e.g. wp init my-project", cwd)
		}
	case strings.ContainsRune(args[0], os.PathSeparator) || strings.HasPrefix(args[0], "."):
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
