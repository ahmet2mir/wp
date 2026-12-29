package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/check"
	"github.com/ahmet2mir/wp/internal/workspace"
)

type openOptions struct {
	agent   string
	exec    string
	noCheck bool
	print   bool
}

func completeProjects(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return projectNames(), cobra.ShellCompDirectiveNoFileComp
}

func newOpenCmd() *cobra.Command {
	var (
		pathOnly bool
		noCheck  bool
	)
	cmd := &cobra.Command{
		Use:     "open <project>",
		Aliases: []string{"o"},
		Short:   "Go to a project workspace (cd)",
		Long: `Go to the workspace of a project.

A program cannot change the directory of the shell that started it, so:

  - with the shell function of "wp shell" (recommended), wp open does a
    real cd in the current shell:
        eval "$(wp shell)"        # in ~/.bashrc or ~/.zshrc
        wp o infrapi

  - without it, wp open starts a sub-shell ($SHELL) in the workspace;
    "exit" comes back.

  wp o .                    # the root of the current workspace
  wp o infrapi --path       # only print the directory

To run the agent there instead, use wp oa (wp open-agent).`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeProjects,
		RunE: func(cmd *cobra.Command, args []string) error {
			wsDir, ws, err := resolveProject(args[0])
			if err != nil {
				return err
			}
			if ws != nil && !noCheck {
				checkSummary(ws)
			}
			if pathOnly {
				fmt.Println(wsDir)
				return nil
			}
			sh := os.Getenv("SHELL")
			if sh == "" {
				sh = "/bin/sh"
			}
			fmt.Fprintf(os.Stderr, "%s sub-shell in %s, exit to come back %s\n",
				blue("»"), wsDir, dim(`(real cd: eval "$(wp shell)")`))
			return execIn(wsDir, []string{sh})
		},
	}
	cmd.Flags().BoolVar(&pathOnly, "path", false, "print the workspace directory (used by the wp shell function)")
	cmd.Flags().BoolVar(&noCheck, "no-check", false, "skip the quick wp check summary")
	return cmd
}

func newOpenAgentCmd() *cobra.Command {
	opts := &openOptions{}
	cmd := &cobra.Command{
		Use:               "open-agent <project> [-- agent args...]",
		Aliases:           []string{"oa"},
		Short:             "Run the agent (claude...) in a project workspace",
		Long:              openAgentLong,
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completeProjects,
		RunE: func(cmd *cobra.Command, args []string) error {
			return openAgent(args[0], args[1:], opts)
		},
	}
	cmd.Flags().StringVarP(&opts.agent, "agent", "a", "", "named agent of the user config (agents:)")
	cmd.Flags().StringVarP(&opts.exec, "exec", "x", "", `command to run instead of the agent (e.g. "codex"), split on spaces`)
	cmd.Flags().BoolVar(&opts.noCheck, "no-check", false, "skip the quick wp check summary")
	cmd.Flags().BoolVar(&opts.print, "print", false, "print the directory and the command instead of running them")
	return cmd
}

const openAgentLong = `Run the agent in the workspace of a project, replacing wp (same terminal,
same signals): the former ":pc" shell function.

  wp oa infrapi                 # the agent in ~/workspaces/projects/infrapi/workspace
  wp oa infrapi -- --continue   # extra arguments go to the agent
  wp oa infrapi -a codex        # named agent from the user config
  wp oa infrapi -x codex        # any command
  wp oa .                       # the current workspace

The agent command is, first match wins: --exec, --agent, $WP_AGENT, the
"agent" of the project .wp.yaml, the "agent" of ~/.config/wp/config.yaml
(see wp config), then "claude":

  # ~/.config/wp/config.yaml
  agent: claude-code -s
  agents:              # wp oa <project> -a <name>
    codex: codex

WP_PROJECT and WP_WORKSPACE are exported to the command.`

// resolveProject returns the workspace directory of a project name ("."
// for the current workspace) and its loaded configuration (nil when the
// workspace has no .wp.yaml).
func resolveProject(name string) (string, *workspace.Workspace, error) {
	var wsDir string
	if name == "." {
		root, err := workspace.Find(g.dir)
		if err != nil {
			return "", nil, err
		}
		wsDir = root
	} else {
		if err := validName(name); err != nil {
			return "", nil, err
		}
		wsDir = filepath.Join(defaultRoot(), name, "workspace")
		if _, err := os.Stat(wsDir); err != nil {
			return "", nil, fmt.Errorf("no project %q in %s (create it: wp init %s)", name, defaultRoot(), name)
		}
	}
	if _, err := os.Stat(filepath.Join(wsDir, workspace.ManifestName)); err != nil {
		return wsDir, nil, nil
	}
	ws, err := workspace.LoadAt(wsDir)
	return wsDir, ws, err
}

func openAgent(name string, extra []string, opts *openOptions) error {
	ucfg, err := workspace.LoadUser()
	if err != nil {
		return err
	}
	wsDir, ws, err := resolveProject(name)
	if err != nil {
		return err
	}
	argv, err := agentCommand(opts, ucfg, ws)
	if err != nil {
		return err
	}
	argv = append(argv, extra...)
	if opts.print {
		fmt.Printf("cd %s && %s\n", wsDir, strings.Join(argv, " "))
		return nil
	}
	if ws != nil && !opts.noCheck {
		checkSummary(ws)
	}
	return execIn(wsDir, argv)
}

// execIn replaces wp with argv, started in dir.
func execIn(dir string, argv []string) error {
	bin, err := exec.LookPath(workspace.ExpandHome(argv[0]))
	if err != nil {
		return fmt.Errorf("command %q not found: %w", argv[0], err)
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	env := append(os.Environ(),
		"WP_PROJECT="+filepath.Base(filepath.Dir(dir)),
		"WP_WORKSPACE="+dir,
		"PWD="+dir,
	)
	return syscall.Exec(bin, argv, env)
}

// agentCommand resolves the command to run, see openAgentLong.
func agentCommand(opts *openOptions, ucfg workspace.UserConfig, ws *workspace.Workspace) ([]string, error) {
	switch {
	case opts.exec != "":
		return strings.Fields(opts.exec), nil
	case opts.agent != "":
		cmd, ok := ucfg.Agents[opts.agent]
		if !ok || len(cmd) == 0 {
			names := make([]string, 0, len(ucfg.Agents))
			for n := range ucfg.Agents {
				names = append(names, n)
			}
			sort.Strings(names)
			return nil, fmt.Errorf("no agent %q in %s (known: %s)", opts.agent, workspace.UserConfigPath(), strings.Join(names, ", "))
		}
		return append([]string(nil), cmd...), nil
	case os.Getenv("WP_AGENT") != "":
		return strings.Fields(os.Getenv("WP_AGENT")), nil
	}
	// The workspace settings already merge .wp.yaml over the user config.
	if ws != nil && len(ws.Config.Agent) > 0 {
		return append([]string(nil), ws.Config.Agent...), nil
	}
	if len(ucfg.Agent) > 0 {
		return append([]string(nil), ucfg.Agent...), nil
	}
	return []string{"claude"}, nil
}

// checkSummary prints one line when the workspace needs attention.
func checkSummary(ws *workspace.Workspace) {
	reports, err := check.Run(ws, check.Options{})
	if err != nil {
		return
	}
	var errs, warns []string
	for _, r := range reports {
		switch r.Level() {
		case check.Error:
			errs = append(errs, r.Path)
		case check.Warn:
			warns = append(warns, r.Path)
		}
	}
	if len(errs)+len(warns) == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "%s %s, %s (details: wp check)\n", bold("wp check:"),
		red(fmt.Sprintf("%d error(s)", len(errs))), yellow(fmt.Sprintf("%d warning(s)", len(warns))))
}

// projectNames lists the projects of the root directory.
func projectNames() []string {
	entries, err := os.ReadDir(defaultRoot())
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(defaultRoot(), e.Name(), "workspace")); err == nil {
				names = append(names, e.Name())
			}
		}
	}
	return names
}

func newProjectsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "projects",
		Short: "List the projects of the root directory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			t := &table{}
			t.add(dim("PROJECT"), dim("REPOS"), dim("WORKSPACE"))
			for _, n := range projectNames() {
				dir := filepath.Join(defaultRoot(), n, "workspace")
				repos := dim("not a wp workspace")
				if ws, err := workspace.LoadAt(dir); err == nil {
					if r, err := ws.Repos(); err == nil {
						repos = fmt.Sprint(len(r))
					}
				}
				t.add(bold(n), repos, dim(dir))
			}
			t.print()
			return nil
		},
	}
}
