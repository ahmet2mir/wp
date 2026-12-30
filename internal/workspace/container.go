package workspace

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ContainerConfig is the container of an agent (agents.<name>.container in
// the user configuration): `wp oa` runs the agent in a podman or docker
// container holding only the workspaces of the projects. It is read from
// the user configuration only, never from a workspace .wp.yaml, which the
// agent can write: a workspace could otherwise mount any host directory.
// The image is built outside wp.
//
// Strings accept the placeholders {user}, {uid}, {gid}, {home} (home in
// the container), {host_home} and {tz}.
type ContainerConfig struct {
	// Engine is podman, docker or auto (podman, else docker).
	Engine string `yaml:"engine,omitempty"`
	// Image is the image to run.
	Image string `yaml:"image,omitempty"`
	// Hostname of the container (default: the engine's).
	Hostname string `yaml:"hostname,omitempty"`
	// Workdir holds the workspaces: each one is mounted at
	// <workdir>/<project>, one project or several, and the agent starts in
	// <workdir> itself. Default: /workspace.
	Workdir string `yaml:"workdir,omitempty"`
	// Home is the home directory in the container. Default: /home/{user}.
	Home string `yaml:"home,omitempty"`
	// User is "host" (default: run as the host user, podman
	// --userns=keep-id or docker --user uid:gid) or "image".
	User string `yaml:"user,omitempty"`
	// SELinux relabels the mounts (:z): auto (default, when enforcing), on
	// or off.
	SELinux string `yaml:"selinux,omitempty"`
	// Mounts are host paths mounted in the container, nothing by default:
	// "src[:dst][:ro|rw]". A relative src is under the host home, a
	// relative dst under the container home (default: same as src). Read
	// only unless :rw. A missing ro source is skipped, a missing rw source
	// is created as a directory.
	Mounts []string `yaml:"mounts,omitempty"`
	// MountsFile lists more read-only mounts, one per line (# comments).
	MountsFile string `yaml:"mounts_file,omitempty"`
	// Env sets variables in the container.
	Env map[string]string `yaml:"env,omitempty"`
	// PassEnv copies these host variables when they are set (TERM always).
	PassEnv []string `yaml:"pass_env,omitempty"`
	// OAuthPort is published on 127.0.0.1 with --oauth (also exported as
	// OAUTH_CALLBACK_PORT). Default: 33418.
	OAuthPort int `yaml:"oauth_port,omitempty"`
	// Command is the agent in the container. Default: claude.
	Command Command `yaml:"command,omitempty"`
	// Wrapper is prepended to the agent command, e.g. a bash -c starting a
	// helper before exec "$@".
	Wrapper Command `yaml:"wrapper,omitempty"`
	// ExtraProjectArgs are appended to the agent command once per project
	// after the first, {path} being its workspace in the container:
	// [--dir, "{path}"]. Rarely needed, the agent starts above them all.
	ExtraProjectArgs []string `yaml:"extra_project_args,omitempty"`
	// Args are extra options of `<engine> run`.
	Args []string `yaml:"args,omitempty"`
}

// normalize checks the values and expands the host paths.
func (c *ContainerConfig) normalize(base string) error {
	switch c.Engine {
	case "", "auto", "podman", "docker":
	default:
		return fmt.Errorf("container.engine %q: want auto, podman or docker", c.Engine)
	}
	switch c.User {
	case "", "host", "image":
	default:
		return fmt.Errorf("container.user %q: want host or image", c.User)
	}
	switch c.SELinux {
	case "", "auto", "on", "off":
	default:
		return fmt.Errorf("container.selinux %q: want auto, on or off", c.SELinux)
	}
	if c.OAuthPort < 0 || c.OAuthPort > 65535 {
		return fmt.Errorf("container.oauth_port %d: not a port", c.OAuthPort)
	}
	abs := func(p string) string {
		if p == "" {
			return ""
		}
		p = ExpandHome(p)
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		return p
	}
	c.MountsFile = abs(c.MountsFile)
	if c.Image == "" {
		return fmt.Errorf("container.image is required")
	}
	return nil
}

// IgnoredKeys returns the keys of the .wp.yaml of wsDir that only the
// user configuration may set (agents, container), which wp ignores there.
func IgnoredKeys(wsDir string) []string {
	data, err := os.ReadFile(filepath.Join(wsDir, ManifestName))
	if err != nil {
		return nil
	}
	var m map[string]yaml.Node
	if yaml.Unmarshal(data, &m) != nil {
		return nil
	}
	var out []string
	for _, k := range []string{"agents", "container"} {
		if _, ok := m[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// Agent is an entry of agents: in the user configuration, a command run on
// the host in the workspace (a string, a list, or {command: ...}) or a
// container ({container: ...}).
type Agent struct {
	Command   Command          `yaml:"command,omitempty"`
	Container *ContainerConfig `yaml:"container,omitempty"`
}

// UnmarshalYAML accepts a command string or list, or a mapping with either
// command or container.
func (a *Agent) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return n.Decode(&a.Command)
	}
	type plain Agent
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	if (len(p.Command) > 0) == (p.Container != nil) {
		return fmt.Errorf("line %d: an agent has either command or container", n.Line)
	}
	*a = Agent(p)
	return nil
}

// Kind is "command" or "container".
func (a Agent) Kind() string {
	if a.Container != nil {
		return "container"
	}
	return "command"
}
