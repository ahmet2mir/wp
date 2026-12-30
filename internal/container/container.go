// Package container builds the podman or docker command line running an
// agent whose kind is container (agents.<name>.container in the user
// configuration). It is pure (see Host), tested without an engine; images
// are built outside wp.
package container

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/ahmet2mir/wp/internal/workspace"
)

// DefaultOAuthPort is the MCP OAuth callback port of claude mcp add
// --callback-port.
const DefaultOAuthPort = 33418

// Host describes the machine the container starts on.
type Host struct {
	OS      string // runtime.GOOS
	User    string
	UID     int // -1 when unknown (Windows)
	GID     int
	Home    string
	TZ      string
	SELinux bool // enforcing
	Getenv  func(string) (string, bool)
	Exists  func(string) bool
}

// DetectHost returns the current host.
func DetectHost() Host {
	h := Host{OS: runtime.GOOS, UID: os.Getuid(), GID: os.Getgid(), TZ: timezone(),
		Getenv: os.LookupEnv,
		Exists: func(p string) bool { _, err := os.Stat(p); return err == nil },
	}
	h.Home, _ = os.UserHomeDir()
	if u, err := user.Current(); err == nil {
		h.User = u.Username
		if i := strings.LastIndexAny(h.User, `\`); i >= 0 { // DOMAIN\user
			h.User = h.User[i+1:]
		}
	}
	if h.User == "" {
		h.User = os.Getenv("USER")
	}
	if h.OS == "linux" {
		data, err := os.ReadFile("/sys/fs/selinux/enforce")
		h.SELinux = err == nil && strings.TrimSpace(string(data)) == "1"
	}
	return h
}

func timezone() string {
	if tz := os.Getenv("TZ"); tz != "" {
		return strings.TrimPrefix(tz, ":")
	}
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		if tz := strings.TrimSpace(string(data)); tz != "" {
			return tz
		}
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if _, tz, ok := strings.Cut(target, "zoneinfo/"); ok {
			return tz
		}
	}
	return "UTC"
}

// Engine returns the engine binary: podman or docker as configured, auto
// (or empty) tries podman then docker.
func Engine(pref string) (string, error) {
	candidates := []string{pref}
	if pref == "" || pref == "auto" {
		candidates = []string{"podman", "docker"}
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("container engine not found (tried %s)", strings.Join(candidates, ", "))
}

// Project is a project whose workspace is mounted.
type Project struct {
	Name      string
	Workspace string // host path
}

// Options are the per-run choices.
type Options struct {
	Projects    []Project
	Agent       []string // the agent command and its arguments
	OAuthPort   int      // published when > 0
	Interactive bool     // allocate a terminal (-t)
	Name        string   // container name
}

// Plan is a resolved run.
type Plan struct {
	Argv    []string // engine and its arguments
	Mkdirs  []string // host directories to create first (rw mounts)
	Mounted []string // the host paths mounted besides the workspaces
	Skipped []string // ro mounts whose source does not exist
	Workdir string   // where the agent starts in the container
	Paths   []string // container path of each project workspace
}

// home is the home directory in the container: container.home with its
// placeholders other than {home}, else /home/{user}.
func home(cfg workspace.ContainerConfig, h Host) string {
	if cfg.Home == "" {
		return "/home/" + h.User
	}
	return path.Clean(strings.NewReplacer(
		"{user}", h.User, "{uid}", strconv.Itoa(h.UID), "{gid}", strconv.Itoa(h.GID),
		"{host_home}", filepath.ToSlash(h.Home),
	).Replace(cfg.Home))
}

// expand replaces the placeholders of s.
func expand(s string, cfg workspace.ContainerConfig, h Host) string {
	if !strings.Contains(s, "{") {
		return s
	}
	return strings.NewReplacer(
		"{user}", h.User,
		"{uid}", strconv.Itoa(h.UID),
		"{gid}", strconv.Itoa(h.GID),
		"{home}", home(cfg, h),
		"{host_home}", h.Home,
		"{tz}", h.TZ,
	).Replace(s)
}

// Mount is a parsed mount.
type Mount struct {
	Src, Dst string
	RW       bool
}

// ParseMount parses "src[:dst][:ro|rw]" against the host and container
// homes: a relative (or ~/) source is under the host home, a relative (or
// ~/) destination under the container home, the default destination
// mirrors the source.
func ParseMount(spec, hostHome, ctrHome string) (Mount, error) {
	parts := strings.Split(spec, ":")
	// A Windows drive letter: C:\x or C:/x.
	if runtime.GOOS == "windows" && len(parts) > 1 && len(parts[0]) == 1 && (strings.HasPrefix(parts[1], `\`) || strings.HasPrefix(parts[1], "/")) {
		parts = append([]string{parts[0] + ":" + parts[1]}, parts[2:]...)
	}
	var m Mount
	if n := len(parts); n > 1 && (parts[n-1] == "ro" || parts[n-1] == "rw") {
		m.RW = parts[n-1] == "rw"
		parts = parts[:n-1]
	}
	if len(parts) == 0 || len(parts) > 2 || strings.TrimSpace(parts[0]) == "" {
		return m, fmt.Errorf("mount %q: want src[:dst][:ro|rw]", spec)
	}
	src := strings.TrimSpace(parts[0])
	rel := ""
	switch {
	case src == "~" || strings.HasPrefix(src, "~/"):
		rel = strings.TrimPrefix(strings.TrimPrefix(src, "~"), "/")
		m.Src = filepath.Join(hostHome, filepath.FromSlash(rel))
	case filepath.IsAbs(src) || strings.HasPrefix(src, "/"):
		m.Src = filepath.Clean(src)
		if r, err := filepath.Rel(hostHome, m.Src); err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			rel = filepath.ToSlash(r)
		}
	default:
		rel = filepath.ToSlash(src)
		m.Src = filepath.Join(hostHome, filepath.FromSlash(src))
	}
	dst := ""
	if len(parts) == 2 {
		dst = strings.TrimSpace(parts[1])
	}
	switch {
	case dst == "" && rel != "":
		m.Dst = path.Join(ctrHome, rel)
	case dst == "":
		m.Dst = filepath.ToSlash(m.Src)
	case dst == "~" || strings.HasPrefix(dst, "~/"):
		m.Dst = path.Join(ctrHome, strings.TrimPrefix(dst, "~"))
	case strings.HasPrefix(dst, "/"):
		m.Dst = path.Clean(dst)
	default:
		m.Dst = path.Join(ctrHome, dst)
	}
	return m, nil
}

// readMountsFile returns the mounts listed in file, one per line.
func readMountsFile(file string) ([]string, error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out, sc.Err()
}

// Run resolves the command line starting the container.
func Run(cfg workspace.ContainerConfig, engine string, h Host, o Options) (*Plan, error) {
	if cfg.Image == "" {
		return nil, errors.New("no container image")
	}
	if len(o.Projects) == 0 {
		return nil, errors.New("no project to mount")
	}
	ctrHome := home(cfg, h)
	label := ""
	if cfg.SELinux == "on" || ((cfg.SELinux == "" || cfg.SELinux == "auto") && h.SELinux) {
		label = "z"
	}
	opts := func(rw bool) string {
		var o []string
		if !rw {
			o = append(o, "ro")
		}
		if label != "" {
			o = append(o, label)
		}
		if len(o) == 0 {
			return ""
		}
		return ":" + strings.Join(o, ",")
	}

	p := &Plan{}
	argv := []string{engine, "run", "--rm", "-i"}
	if o.Interactive {
		argv = append(argv, "-t")
	}
	if o.Name != "" {
		argv = append(argv, "--name", o.Name)
	}
	if cfg.Hostname != "" {
		argv = append(argv, "--hostname", expand(cfg.Hostname, cfg, h))
	}
	if cfg.User != "image" && h.UID >= 0 && h.OS != "windows" {
		if engine == "docker" {
			argv = append(argv, "--user", fmt.Sprintf("%d:%d", h.UID, h.GID), "--env", "HOME="+ctrHome)
		} else {
			argv = append(argv, "--userns=keep-id")
		}
	}

	// The workspaces, each at workdir/<project>, one project or several.
	workdir := "/workspace"
	if cfg.Workdir != "" {
		workdir = path.Clean(expand(cfg.Workdir, cfg, h))
	}
	seen := map[string]bool{}
	for _, pr := range o.Projects {
		if seen[pr.Name] {
			return nil, fmt.Errorf("project %s given twice", pr.Name)
		}
		seen[pr.Name] = true
		dst := path.Join(workdir, pr.Name)
		p.Paths = append(p.Paths, dst)
		argv = append(argv, "--volume", pr.Workspace+":"+dst+opts(true))
	}
	// Start above the workspaces, not in the first one.
	p.Workdir = workdir
	argv = append(argv, "--workdir", p.Workdir)

	// The user's mounts, nothing by default.
	specs := append([]string(nil), cfg.Mounts...)
	if cfg.MountsFile != "" {
		more, err := readMountsFile(cfg.MountsFile)
		if err != nil {
			return nil, err
		}
		for _, m := range more {
			if !strings.HasSuffix(m, ":rw") && !strings.HasSuffix(m, ":ro") {
				m += ":ro"
			}
			specs = append(specs, m)
		}
	}
	for _, s := range specs {
		m, err := ParseMount(expand(s, cfg, h), h.Home, ctrHome)
		if err != nil {
			return nil, err
		}
		for _, ws := range p.Paths {
			if m.Dst == ws || strings.HasPrefix(ws, m.Dst+"/") || strings.HasPrefix(m.Dst, ws+"/") {
				return nil, fmt.Errorf("mount %q: %s overlaps the workspace mount %s", s, m.Dst, ws)
			}
		}
		if !h.Exists(m.Src) {
			if !m.RW {
				p.Skipped = append(p.Skipped, m.Src)
				continue
			}
			p.Mkdirs = append(p.Mkdirs, m.Src)
		}
		p.Mounted = append(p.Mounted, m.Src)
		argv = append(argv, "--volume", m.Src+":"+m.Dst+opts(m.RW))
	}

	// Environment.
	env := map[string]string{}
	pass := append([]string{"TERM"}, cfg.PassEnv...)
	for _, k := range pass {
		if v, ok := h.Getenv(k); ok && v != "" {
			env[k] = v
		}
	}
	for k, v := range cfg.Env {
		env[k] = expand(v, cfg, h)
	}
	names := make([]string, len(o.Projects))
	for i, pr := range o.Projects {
		names[i] = pr.Name
	}
	env["WP_PROJECT"] = names[0]
	env["WP_PROJECTS"] = strings.Join(names, " ")
	env["WP_WORKSPACE"] = p.Paths[0]
	env["WP_WORKSPACES"] = strings.Join(p.Paths, " ")
	if o.OAuthPort > 0 {
		port := strconv.Itoa(o.OAuthPort)
		argv = append(argv, "--publish", "127.0.0.1:"+port+":"+port)
		env["OAUTH_CALLBACK_PORT"] = port
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		argv = append(argv, "--env", k+"="+env[k])
	}

	for _, a := range cfg.Args {
		argv = append(argv, expand(a, cfg, h))
	}
	argv = append(argv, cfg.Image)

	// The agent command, wrapped.
	if len(o.Agent) > 0 {
		for _, a := range cfg.Wrapper {
			argv = append(argv, expand(a, cfg, h))
		}
		agent := o.Agent
		if len(agent) > 0 {
			argv = append(argv, expand(agent[0], cfg, h))
		}
		for _, extra := range p.Paths[1:] {
			for _, a := range cfg.ExtraProjectArgs {
				argv = append(argv, strings.ReplaceAll(expand(a, cfg, h), "{path}", extra))
			}
		}
		if len(agent) > 1 {
			argv = append(argv, agent[1:]...)
		}
	}
	p.Argv = argv
	return p, nil
}
