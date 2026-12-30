package workspace

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Settings are shared by the user configuration (~/.config/wp/config.yaml)
// and the workspace manifest (.wp.yaml); the workspace overrides the user.
type Settings struct {
	// Remote is the remote URL pattern of new repositories.
	// Placeholders: {project}, {kind}, {name}.
	Remote string `yaml:"remote,omitempty"`
	// Branch is the default branch of new repositories.
	Branch string `yaml:"branch,omitempty"`
	// TemplateDirs are extra template directories, searched before
	// <workspace>/.wp/templates, the user and the built-in templates.
	// Relative paths are relative to the file declaring them.
	TemplateDirs []string `yaml:"template_dirs,omitempty"`
	// Kinds map `wp repo add <kind> <name>` to <path>/<name> and a template.
	Kinds map[string]Kind `yaml:"kinds,omitempty"`
	// Ignore lists paths (relative to the workspace) that `wp project check` must not
	// report as orphan repositories.
	Ignore []string `yaml:"ignore,omitempty"`
	// Agent is the default agent of `wp oa`: the name of an agent of the user
	// configuration (agents:), or in the user configuration only a command.
	Agent Command `yaml:"agent,omitempty"`
	// AgentFile is the file (relative to the workspace) whose wp:repos block
	// wp keeps up to date with the submodules; empty disables it.
	AgentFile string `yaml:"agent_file,omitempty"`
	// CommitsDir holds the prepared commit messages (relative to the
	// workspace). Default: .commits
	CommitsDir string `yaml:"commits_dir,omitempty"`
}

// InitSettings tune `wp project new`; user configuration only.
type InitSettings struct {
	// Dirs are created next to workspace/ in the project directory.
	Dirs []string `yaml:"dirs,omitempty"`
	// Template is rendered into workspace/; empty writes only .wp.yaml.
	Template string `yaml:"template,omitempty"`
}

// Command is a command line given in YAML either as a string ("claude -s")
// or as a list (["claude", "-s"]).
type Command []string

// UnmarshalYAML accepts a string or a list.
func (c *Command) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		*c = strings.Fields(n.Value)
		return nil
	case yaml.SequenceNode:
		var list []string
		if err := n.Decode(&list); err != nil {
			return err
		}
		*c = list
		return nil
	}
	return fmt.Errorf("line %d: expected a command string or list", n.Line)
}

// UserConfig is ~/.config/wp/config.yaml ($WP_CONFIG).
type UserConfig struct {
	// Root is the directory holding the projects.
	Root string `yaml:"root,omitempty"`
	// Agents are the named agents: commands or containers, see Agent.
	Agents map[string]Agent `yaml:"agents,omitempty"`
	// Init tunes `wp project new`.
	Init     InitSettings `yaml:"init,omitempty"`
	Settings `yaml:",inline"`
}

// UserConfigPath is $WP_CONFIG or ~/.config/wp/config.yaml.
func UserConfigPath() string {
	if p := os.Getenv("WP_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "wp", "config.yaml")
}

// LoadUser reads the user configuration; a missing file is not an error.
func LoadUser() (UserConfig, error) {
	var cfg UserConfig
	p := UserConfigPath()
	if p == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", p, err)
	}
	cfg.Root = ExpandHome(cfg.Root)
	if err := cfg.Settings.normalize(filepath.Dir(p)); err != nil {
		return cfg, fmt.Errorf("%s: %w", p, err)
	}
	for name, a := range cfg.Agents {
		if a.Container != nil {
			if err := a.Container.normalize(filepath.Dir(p)); err != nil {
				return cfg, fmt.Errorf("%s: agents.%s: %w", p, name, err)
			}
		}
	}
	for _, d := range cfg.Init.Dirs {
		if c := path.Clean(filepath.ToSlash(d)); c == "workspace" || c == "." || path.IsAbs(c) || strings.HasPrefix(c, "..") {
			return cfg, fmt.Errorf("%s: init.dirs: %q must be a directory of the project other than workspace", p, d)
		}
	}
	return cfg, nil
}

// normalize validates the settings and makes template dirs absolute.
func (s *Settings) normalize(base string) error {
	if strings.ContainsAny(s.Remote, " \t\n") {
		return fmt.Errorf("remote %q: a URL pattern cannot contain spaces", s.Remote)
	}
	for _, rel := range []string{s.AgentFile, s.CommitsDir} {
		if c := path.Clean(filepath.ToSlash(rel)); rel != "" && (path.IsAbs(c) || strings.HasPrefix(c, "..")) {
			return fmt.Errorf("%q must be inside the workspace", rel)
		}
	}
	for i, d := range s.TemplateDirs {
		d = ExpandHome(d)
		if !filepath.IsAbs(d) {
			d = filepath.Join(base, d)
		}
		s.TemplateDirs[i] = d
	}
	for name, k := range s.Kinds {
		if k.Path == "" {
			return fmt.Errorf("kind %q has no path", name)
		}
		if strings.ContainsAny(k.Remote, " \t\n") {
			return fmt.Errorf("kind %q: remote %q cannot contain spaces", name, k.Remote)
		}
		k.Path = path.Clean(filepath.ToSlash(k.Path))
		if path.IsAbs(k.Path) || strings.HasPrefix(k.Path, "..") {
			return fmt.Errorf("kind %q: path %q must be inside the workspace", name, k.Path)
		}
		s.Kinds[name] = k
	}
	return nil
}

// Merge returns base overridden by over: scalars when set, kinds by name
// (a kind set in over replaces the base kind of the same name), template
// dirs and ignores are concatenated, over first.
func Merge(base, over Settings) Settings {
	out := base
	if over.Remote != "" {
		out.Remote = over.Remote
	}
	if over.Branch != "" {
		out.Branch = over.Branch
	}
	if len(over.Agent) > 0 {
		out.Agent = over.Agent
	}
	if over.AgentFile != "" {
		out.AgentFile = over.AgentFile
	}
	if over.CommitsDir != "" {
		out.CommitsDir = over.CommitsDir
	}
	out.TemplateDirs = append(append([]string(nil), over.TemplateDirs...), base.TemplateDirs...)
	out.Ignore = append(append([]string(nil), over.Ignore...), base.Ignore...)
	out.Kinds = make(map[string]Kind, len(base.Kinds)+len(over.Kinds))
	for n, k := range base.Kinds {
		out.Kinds[n] = k
	}
	for n, k := range over.Kinds {
		out.Kinds[n] = k
	}
	return out
}

// Defaults are the tool conventions, below the user configuration. They
// define no structure: no kind, no template, no agent file.
func Defaults() Settings {
	return Settings{Branch: "main", Agent: Command{"claude"}, CommitsDir: ".commits"}
}

// Effective returns the settings of a workspace whose manifest holds ws:
// tool defaults, then the user configuration, then the workspace.
func Effective(user Settings, ws Settings) Settings {
	return Merge(Merge(Defaults(), user), ws)
}

// ExpandHome expands a leading ~ and environment variables.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return os.ExpandEnv(p)
}
