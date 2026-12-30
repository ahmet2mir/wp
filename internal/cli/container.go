package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/container"
	"github.com/ahmet2mir/wp/internal/scaffold"
	"github.com/ahmet2mir/wp/internal/workspace"
)

// containerFlags override the container of an agent for one run.
type containerFlags struct {
	engine, image, workdir string
	oauth                  int // -1: the configured port
	mounts, env            []string
	print                  bool
}

// containerFlagNames are the flags valid with a container agent only.
var containerFlagNames = []string{"engine", "image", "workdir", "oauth", "mount", "env"}

func (f *containerFlags) bind(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.engine, "engine", "", "container agent: engine, auto, podman or docker")
	cmd.Flags().StringVar(&f.image, "image", "", "container agent: image to run")
	cmd.Flags().StringVar(&f.workdir, "workdir", "", "container agent: directory the agent starts in, each workspace at <workdir>/<project> (default /workspace)")
	cmd.Flags().IntVar(&f.oauth, "oauth", 0, "container agent: publish the MCP OAuth callback port on 127.0.0.1 (--oauth: oauth_port, else 33418)")
	cmd.Flags().Lookup("oauth").NoOptDefVal = "-1"
	cmd.Flags().StringArrayVar(&f.mounts, "mount", nil, "container agent: also mount src[:dst][:ro|rw] (repeatable)")
	cmd.Flags().StringArrayVarP(&f.env, "env", "e", nil, "container agent: set K=V, or pass the host K (repeatable)")
}

// apply returns the container overridden by the flags.
func (f *containerFlags) apply(cfg workspace.ContainerConfig) (workspace.ContainerConfig, error) {
	if f.engine != "" {
		switch f.engine {
		case "auto", "podman", "docker":
		default:
			return cfg, fmt.Errorf("--engine %q: want auto, podman or docker", f.engine)
		}
		cfg.Engine = f.engine
	}
	if f.image != "" {
		cfg.Image = f.image
	}
	if f.workdir != "" {
		cfg.Workdir = f.workdir
	}
	cfg.Mounts = append(append([]string(nil), cfg.Mounts...), f.mounts...)
	env := make(map[string]string, len(cfg.Env)+len(f.env))
	for k, v := range cfg.Env {
		env[k] = v
	}
	for _, e := range f.env {
		k, v, ok := strings.Cut(e, "=")
		if k == "" {
			return cfg, fmt.Errorf("--env %q: want K=V or K", e)
		}
		if !ok {
			var set bool
			if v, set = os.LookupEnv(k); !set {
				continue
			}
		}
		env[k] = v
	}
	cfg.Env = env
	return cfg, nil
}

// oauthPort is the port to publish (0: none).
func (f *containerFlags) oauthPort(cfg workspace.ContainerConfig) int {
	switch {
	case f.oauth > 0:
		return f.oauth
	case f.oauth < 0 && cfg.OAuthPort > 0:
		return cfg.OAuthPort
	case f.oauth < 0:
		return container.DefaultOAuthPort
	}
	return 0
}

// agentProjects resolves the projects an agent works on: names given,
// else the current workspace.
func agentProjects(names []string) ([]container.Project, []*workspace.Workspace, error) {
	if len(names) == 0 {
		names = []string{"."}
	}
	var (
		projects []container.Project
		loaded   []*workspace.Workspace
		seen     = map[string]bool{}
	)
	for _, n := range names {
		wsDir, ws, err := resolveProject(n)
		if err != nil {
			return nil, nil, err
		}
		if seen[wsDir] {
			continue
		}
		seen[wsDir] = true
		name := n
		if n == "." {
			name = workspace.DeclaredProject(wsDir)
			if name == "" && ws != nil {
				name = ws.Config.Project
			}
		}
		projects = append(projects, container.Project{Name: name, Workspace: wsDir})
		loaded = append(loaded, ws)
	}
	return projects, loaded, nil
}

// runContainer starts the container of an agent, replacing wp.
func runContainer(cfg workspace.ContainerConfig, f *containerFlags, projects []container.Project, command []string) error {
	o := container.Options{
		Projects:    projects,
		Agent:       command,
		OAuthPort:   f.oauthPort(cfg),
		Interactive: scaffold.IsTerminal(os.Stdin) && scaffold.IsTerminal(os.Stdout),
	}
	names := make([]string, len(projects))
	for i, p := range projects {
		names[i] = p.Name
	}
	o.Name = "wp-" + strings.Join(names, "-") + "-" + strconv.Itoa(os.Getpid())

	engine, err := container.Engine(cfg.Engine)
	if err != nil {
		return err
	}
	plan, err := container.Run(cfg, engine, container.DetectHost(), o)
	if err != nil {
		return err
	}
	if f.print {
		fmt.Println(shellJoin(plan.Argv))
		return nil
	}
	for _, d := range plan.Mkdirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	for i, p := range projects {
		fmt.Fprintf(os.Stderr, "  %s %s → %s\n", badge("mount"), p.Workspace, plan.Paths[i])
	}
	for _, m := range plan.Mounted {
		fmt.Fprintf(os.Stderr, "  %s %s\n", badge("mount"), m)
	}
	for _, m := range plan.Skipped {
		fmt.Fprintf(os.Stderr, "  %s %s (missing)\n", badge("skip"), m)
	}
	if exec.Command(engine, "image", "inspect", cfg.Image).Run() != nil {
		fmt.Fprintf(os.Stderr, "  %s image %s not found locally\n", badge("warn"), cfg.Image)
	}
	bin, err := exec.LookPath(engine)
	if err != nil {
		return err
	}
	return replaceProcess(bin, plan.Argv, os.Environ())
}

// shellJoin quotes argv for a POSIX shell.
func shellJoin(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && !strings.ContainsAny(a, " \t\n'\"\\$`;&|<>()*?[]{}!#~") {
			out[i] = a
			continue
		}
		out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}
