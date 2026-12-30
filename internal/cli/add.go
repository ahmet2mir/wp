package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/ui"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newAddCmd() *cobra.Command {
	var (
		url      string
		remote   string
		template string
		empty    bool
		sets     []string
		yes      bool
		noCommit bool
		branch   string
		noRemote bool
	)
	cmd := &cobra.Command{
		Use:   "add <kind> <name>",
		Short: "Add a repository: clone an existing one or scaffold a new one",
		Long: `Add a repository as a submodule in the directory of its kind.

Existing repository (cloned with git submodule add):
  wp repo add code infrapi-gateway --url git@gitlab:infrapi/gateway.git

New repository (scaffolded, git init, initial commit, registered):
  wp repo add chart gateway                    # kind template (.wp.yaml), questions asked
  wp repo add code gateway -t go --set module=gitlab.example.com/infrapi/gateway
  wp repo add package gateway --empty          # empty repository

The origin of a new repository is --remote, or the remote pattern of
.wp.yaml ({project}, {kind}, {name}). Without a remote the repository is
created but cannot be registered yet: set origin, then run wp repo adopt.

Nothing is committed in the workspace: .gitmodules and the gitlink are staged.`,
		Args: cobra.ExactArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			ws, err := loadWorkspace()
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return ws.KindNames(), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			kindName, name := args[0], args[1]
			if len(ws.Config.Kinds) == 0 {
				return fmt.Errorf("no kind defined: add kinds: to %s (or to %s)", workspace.UserConfigPath(), workspace.ManifestName)
			}
			kind, err := ws.Kind(kindName)
			if err != nil {
				return err
			}
			if err := validName(name); err != nil {
				return err
			}
			rel := path.Join(kind.Path, name)
			abs := filepath.Join(ws.Root, filepath.FromSlash(rel))
			if entries, err := os.ReadDir(abs); err == nil && len(entries) > 0 {
				if git.IsRepo(abs) {
					return fmt.Errorf("%s already exists and is a git repository (register it with: wp repo adopt %s)", rel, rel)
				}
				return fmt.Errorf("%s already exists and is not empty", rel)
			}
			if branch == "" {
				branch = ws.Config.Branch
			}

			// Existing repository: clone it as a submodule.
			if url != "" {
				if cmd.Flags().Changed("template") || empty {
					return fmt.Errorf("--url clones an existing repository; use --remote to scaffold a new one")
				}
				if err := ui.Spin("cloning "+url, func() error {
					_, err := git.Run(ws.Root, "submodule", "add", "--", url, rel)
					return err
				}); err != nil {
					return fmt.Errorf("%s\n(an empty remote must be scaffolded instead: wp repo add %s %s --remote %s)", firstLine(err), kindName, name, url)
				}
				fmt.Printf("  %s %s %s\n", badge("clone"), rel, dim(url))
				return finishAdd(ws, rel, false)
			}

			// New repository.
			if !cmd.Flags().Changed("template") {
				template = kind.Template
			}
			if empty {
				template = ""
			}
			if remote == "" && !noRemote {
				if p := ws.RemoteProblem(kindName); p != "" {
					return fmt.Errorf("%s; fix it (wp config) or pass --remote / --no-remote", p)
				}
				remote = ws.RemoteFor(kindName, name)
			}
			if err := os.MkdirAll(abs, 0o755); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "%s %s %s", bold("new"), kindName, bold(rel))
			if template != "" {
				fmt.Fprintf(os.Stderr, " from template %s", template)
			}
			fmt.Fprintln(os.Stderr)
			if template != "" {
				tpl, err := registry(ws).Find(template)
				if err != nil {
					return cleanup(abs, err)
				}
				values, err := parseSets(sets)
				if err != nil {
					return cleanup(abs, err)
				}
				values["Name"], values["Project"], values["Kind"] = name, ws.Config.Project, kindName
				values["Path"], values["Remote"], values["Branch"] = rel, remote, branch
				if err := tpl.Resolve(values, asker(yes)); err != nil {
					return cleanup(abs, err)
				}
				res, err := tpl.Render(abs, values, false)
				if err != nil {
					return cleanup(abs, err)
				}
				for _, f := range res.Created {
					fmt.Printf("  %s %s\n", badge("create"), path.Join(rel, f))
				}
			}

			steps := [][]string{{"init", "--quiet", "--initial-branch=" + branch}}
			if remote != "" {
				steps = append(steps, []string{"remote", "add", "origin", remote})
			}
			if !noCommit {
				steps = append(steps, []string{"add", "--all"},
					[]string{"commit", "--quiet", "--allow-empty", "-m", "chore: initial scaffold"})
			}
			for _, s := range steps {
				if _, err := git.Run(abs, s...); err != nil {
					return err
				}
			}
			fmt.Printf("  %s git repository (branch %s)\n", badge("init"), branch)

			registered := false
			switch {
			case remote == "":
				fmt.Printf("  %s no remote: set one then register it:\n          git -C %s remote add origin <url> && wp repo adopt %s\n", badge("todo"), rel, rel)
			case noCommit:
				fmt.Printf("  %s not registered (no commit): commit, then: wp repo adopt %s\n", badge("todo"), rel)
			default:
				if _, err := git.Run(ws.Root, "submodule", "add", "-b", branch, "--", remote, rel); err != nil {
					return err
				}
				registered = true
			}
			if err := finishAdd(ws, rel, registered); err != nil {
				return err
			}
			if remote != "" {
				fmt.Printf("  %s publish it: git -C %s push -u origin %s\n", badge("next"), rel, branch)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&url, "url", "", "clone this existing repository")
	cmd.Flags().StringVar(&remote, "remote", "", "origin of a new repository (default: remote pattern of .wp.yaml)")
	cmd.Flags().StringVarP(&template, "template", "t", "", "template to scaffold (default: the kind template)")
	cmd.Flags().BoolVar(&empty, "empty", false, "create an empty repository, ignore the kind template")
	cmd.Flags().StringArrayVar(&sets, "set", nil, "answer a template question (key=value), repeatable")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "accept defaults, ask nothing")
	cmd.Flags().BoolVar(&noCommit, "no-commit", false, "do not create the initial commit (the repository is not registered)")
	cmd.Flags().BoolVar(&noRemote, "no-remote", false, "do not set an origin (the repository is not registered)")
	cmd.Flags().StringVarP(&branch, "branch", "b", "", "branch of a new repository (default: branch of .wp.yaml)")
	return cmd
}

func finishAdd(ws *workspace.Workspace, rel string, registered bool) error {
	// The kind directory is no longer empty: its placeholder can go.
	dropGitkeep(ws, path.Dir(rel))
	if registered {
		fmt.Printf("  %s submodule %s (staged in the workspace)\n", badge("add"), rel)
	}
	if ok, err := ws.UpdateAgent(); err != nil {
		return err
	} else if ok {
		fmt.Printf("  %s %s repository table\n", badge("update"), ws.Config.AgentFile)
	}
	return nil
}

// cleanup removes a directory created by a failed add.
func cleanup(dir string, err error) error {
	_ = os.RemoveAll(dir)
	return err
}
