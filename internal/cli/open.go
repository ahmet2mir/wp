package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/check"
	"github.com/ahmet2mir/wp/internal/container"
	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/workspace"
)

type openOptions struct {
	agent   string
	exec    string
	noCheck bool
	print   bool
	ct      containerFlags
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

  - with the shell function of "wp shell" (recommended), wp o does a
    real cd in the current shell:
        eval "$(wp shell)"        # in ~/.bashrc or ~/.zshrc
        wp o infrapi

  - without it, wp o starts a sub-shell in the workspace ($SHELL;
    pwsh, powershell or cmd on Windows); "exit" comes back.

  wp o .                    # the root of the current workspace
  wp o infrapi --path       # only print the directory

To run the agent there instead, use wp oa (wp project agent).`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeProjects,
		RunE: func(cmd *cobra.Command, args []string) error {
			wsDir, ws, err := resolveProject(projectName(args))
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
			fmt.Fprintf(os.Stderr, "%s sub-shell in %s, exit to come back %s\n",
				blue("»"), wsDir, dim("(real cd: see wp shell --help)"))
			return execIn(wsDir, defaultShell())
		},
	}
	cmd.Flags().BoolVar(&pathOnly, "path", false, "print the workspace directory (used by the wp shell function)")
	cmd.Flags().BoolVar(&noCheck, "no-check", false, "skip the quick status summary")
	return cmd
}

func newOpenAgentCmd() *cobra.Command {
	opts := &openOptions{}
	cmd := &cobra.Command{
		Use:               "open-agent <project> [-- agent args...]",
		Aliases:           []string{"oa"},
		Short:             "Run the agent (claude...) in a project workspace",
		Long:              openAgentLong,
		Args:              cobra.ArbitraryArgs,
		Annotations:       map[string]string{multiProject: "true"},
		ValidArgsFunction: completeProjectList,
		RunE: func(cmd *cobra.Command, args []string) error {
			// wp oa [project...] [-- agent args]: the projects are before "--".
			before, extra := args, []string(nil)
			if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				before, extra = args[:dash], args[dash:]
			}
			names := append(append([]string(nil), before...), g.projects...)
			var changed []string
			for _, n := range containerFlagNames {
				if cmd.Flags().Changed(n) {
					changed = append(changed, "--"+n)
				}
			}
			return openAgent(names, extra, changed, opts)
		},
	}
	cmd.Flags().StringVarP(&opts.agent, "agent", "a", "", "agent of the user config (agents:) instead of the default one")
	cmd.Flags().StringVarP(&opts.exec, "exec", "x", "", `command to run instead of the agent's (e.g. "bash"), in its container for a container agent`)
	cmd.Flags().BoolVar(&opts.noCheck, "no-check", false, "skip the quick status summary")
	cmd.Flags().BoolVar(&opts.print, "print", false, "print the directory and the command instead of running them")
	opts.ct.bind(cmd)
	return cmd
}

// completeProjectList completes any number of project names.
func completeProjectList(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	var out []string
	for _, n := range projectNames() {
		if !contains(args, n) {
			out = append(out, n)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

const openAgentLong = `Run the default agent in the workspace of a project, replacing wp (same
terminal, same signals): the former ":pc" shell function.

  wp oa infrapi                 # the default agent in infrapi's workspace
  wp oa infrapi -- --continue   # extra arguments go to the agent
  wp oa infrapi -a codex        # another agent of the user config
  wp oa infrapi -x bash         # another command, in the agent's container if any
  wp oa .                       # the current workspace
  wp oa -p infrapi -p puppet    # several projects (container agents)

Agents are defined in ~/.config/wp/config.yaml: a command, run on the
host in the workspace, or a container (podman/docker) holding only the
workspaces, each at /workspace/<project> (one project or several), the
agent starting in the first:

  agent: claude-box                # the default agent
  agents:
    claude: claude                 # a command (string or list)
    codex: {command: [codex, --full-auto]}
    claude-box:
      container:
        image: localhost/claude-code:latest
        mounts: [.gitconfig]       # nothing but the workspaces by default
        extra_project_args: [--add-dir, "{path}"]

The agent is, first match wins: -a, $WP_AGENT (a name or a command), the
agent of the project .wp.yaml (a name of agents: only), the agent of the
user config (a name or a command), then "claude". -x replaces its
command. For a container agent --engine, --image, --workdir, --mount,
-e and --oauth override its settings and --print shows the command line
(images are built outside wp): wp oa --print and wp oa -x bash try a
container.

WP_PROJECT(S) and WP_WORKSPACE(S) are exported to the agent.`

// projectName is the project of open/agent: the argument, else --project,
// else "." (the current workspace).
func projectName(args []string) string {
	switch {
	case len(args) > 0:
		return args[0]
	case g.project != "":
		return g.project
	}
	return "."
}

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
		dir, err := workspace.FindProject(defaultRoot(), name)
		if err != nil {
			return "", nil, err
		}
		wsDir = dir
	}
	ws, err := workspace.LoadAt(wsDir)
	return wsDir, ws, err
}

// agent is a resolved agent.
type agent struct {
	Name      string   // its name in agents:, "" for a command
	Command   []string // run on the host, or in the container
	Container *workspace.ContainerConfig
}

func (a agent) label() string {
	if a.Name != "" {
		return a.Name
	}
	return strings.Join(a.Command, " ")
}

// resolveAgent picks the agent, see openAgentLong.
func resolveAgent(opts *openOptions, ucfg workspace.UserConfig, ws *workspace.Workspace) (agent, error) {
	lookup := func(v []string, commandOK bool) (agent, error) {
		if len(v) == 1 {
			if a, ok := ucfg.Agents[v[0]]; ok {
				r := agent{Name: v[0], Command: append([]string(nil), a.Command...), Container: a.Container}
				if a.Container != nil {
					r.Command = append([]string(nil), a.Container.Command...)
					if len(r.Command) == 0 {
						r.Command = []string{"claude"}
					}
				}
				return r, nil
			}
		}
		if !commandOK {
			names := make([]string, 0, len(ucfg.Agents))
			for n := range ucfg.Agents {
				names = append(names, n)
			}
			sort.Strings(names)
			return agent{}, fmt.Errorf("no agent %q in %s (known: %s)", strings.Join(v, " "), workspace.UserConfigPath(), strings.Join(names, ", "))
		}
		return agent{Command: append([]string(nil), v...)}, nil
	}
	var (
		a   agent
		err error
	)
	switch {
	case opts.agent != "":
		a, err = lookup([]string{opts.agent}, false)
	case os.Getenv("WP_AGENT") != "":
		a, err = lookup(strings.Fields(os.Getenv("WP_AGENT")), true)
	case ws != nil && len(ws.Config.Agent) > 0:
		// Merged: a name from .wp.yaml, else the user's agent, else claude.
		a, err = lookup(ws.Config.Agent, true)
	case len(ucfg.Agent) > 0:
		a, err = lookup(ucfg.Agent, true)
	default:
		a, err = lookup([]string{"claude"}, true)
	}
	if err != nil {
		return a, err
	}
	if opts.exec != "" {
		a.Command = strings.Fields(opts.exec)
	}
	return a, nil
}

// openAgent runs the agent on the projects, replacing wp.
func openAgent(names, extra, containerFlags []string, opts *openOptions) error {
	ucfg, err := workspace.LoadUser()
	if err != nil {
		return err
	}
	projects, loaded, err := agentProjects(names)
	if err != nil {
		return err
	}
	if ws := loaded[0]; ws != nil && ws.IgnoredAgent != "" {
		fmt.Fprintf(os.Stderr, "%s %s: agent %q ignored, it must name an agent of %s\n",
			badge("warn"), workspace.ManifestName, ws.IgnoredAgent, workspace.UserConfigPath())
	}
	a, err := resolveAgent(opts, ucfg, loaded[0])
	if err != nil {
		return err
	}
	if a.Container == nil && len(containerFlags) > 0 {
		return fmt.Errorf("%s: agent %s is not a container", strings.Join(containerFlags, ", "), a.label())
	}
	command := append(a.Command, extra...)
	if !opts.print && !opts.noCheck {
		for _, ws := range loaded {
			if ws != nil {
				checkSummary(ws)
			}
		}
	}
	if a.Container != nil {
		cfg, err := opts.ct.apply(*a.Container)
		if err != nil {
			return err
		}
		opts.ct.print = opts.print
		return runContainer(cfg, &opts.ct, projects, command)
	}
	if opts.print {
		fmt.Printf("cd %s && %s\n", projects[0].Workspace, shellJoin(command))
		return nil
	}
	return execIn(projects[0].Workspace, command, projectEnv(projects)...)
}

// projectEnv lists the projects for a command run on the host.
func projectEnv(projects []container.Project) []string {
	names, dirs := make([]string, len(projects)), make([]string, len(projects))
	for i, p := range projects {
		names[i], dirs[i] = p.Name, p.Workspace
	}
	return []string{
		"WP_PROJECT=" + names[0],
		"WP_PROJECTS=" + strings.Join(names, " "),
		"WP_WORKSPACES=" + strings.Join(dirs, string(os.PathListSeparator)),
	}
}

// execIn replaces wp with argv, started in dir.
func execIn(dir string, argv []string, env ...string) error {
	bin, err := exec.LookPath(workspace.ExpandHome(argv[0]))
	if err != nil {
		return fmt.Errorf("command %q not found: %w", argv[0], err)
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	env = append(append(os.Environ(),
		"WP_PROJECT="+filepath.Base(filepath.Dir(dir)),
		"WP_WORKSPACE="+dir,
		"PWD="+dir,
	), env...)
	return replaceProcess(bin, argv, env)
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
	fmt.Fprintf(os.Stderr, "%s %s, %s (details: wp st)\n", bold("status:"),
		red(fmt.Sprintf("%d error(s)", len(errs))), yellow(fmt.Sprintf("%d warning(s)", len(warns))))
}

// projectNames lists the projects of the root directory.
func projectNames() []string {
	projects, _ := workspace.ListProjects(defaultRoot())
	names := make([]string, 0, len(projects))
	for _, p := range projects {
		names = append(names, p.Name)
	}
	return names
}

func newProjectsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "projects",
		Short: "List the projects of the root directory",
		Long: `List the projects of the root directory: the <dir>/workspace whose
.wp.yaml declares a project name ("project: <name>"), with the number of
repositories and the origin of the workspace. The name is required
for a project to be known to wp (list, -p, open, completion); directories
without one are reported below the table, and so are the conflicting names:
a name declared by several workspaces, or the directory name of another
project.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			projects, skipped := workspace.ListProjects(defaultRoot())
			conflicts := workspace.Conflicts(defaultRoot(), projects)
			if len(projects) > 0 {
				t := &table{}
				t.add("PROJECT", "REPOS", "REMOTE", "WORKSPACE")
				for _, p := range projects {
					repos := "-"
					if ws, err := workspace.LoadAt(p.Workspace); err == nil {
						if r, err := ws.Repos(); err == nil {
							repos = fmt.Sprint(len(r))
						}
					}
					name := bold(p.Name)
					if _, ok := conflicts[p.Workspace]; ok {
						name = yellow(p.Name)
					}
					remote := git.RemoteURL(p.Workspace, "origin")
					if remote == "" {
						remote = "-"
					}
					t.add(name, repos, remote, dim(p.Workspace))
				}
				t.print()
			} else {
				fmt.Printf("no project in %s\n", defaultRoot())
			}
			for _, p := range projects {
				if msg, ok := conflicts[p.Workspace]; ok {
					fmt.Printf("  %s %s: %s\n", badge("warn"), filepath.Dir(p.Workspace), msg)
				}
			}
			for _, d := range skipped {
				fmt.Printf("  %s %s: no project name in workspace/%s, not listed (add \"project: <name>\")\n",
					badge("skip"), d, workspace.ManifestName)
			}
			return nil
		},
	}
}
