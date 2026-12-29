// Package workspace loads the workspace manifest (.wp.yaml) and knows the
// layout of a project:
//
//	<project>/
//	  config/ private/ tests/ trash/   never shown to agents
//	  workspace/                        git superproject, agents start here
//	    .wp.yaml AGENT.md CLAUDE.md
//	    code/ deploy/{packages,images,charts,puppet}/ ci/ docs/ bin/
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/ahmet2mir/wp/internal/git"
)

// ManifestName is the file that marks the root of a workspace.
const ManifestName = ".wp.yaml"

// PrivateDirs are the project directories that live next to workspace/ and
// must never be exposed to agents.
var PrivateDirs = []string{"config", "private", "tests", "trash"}

// Kind is a family of repositories living in the same directory.
type Kind struct {
	// Path of the directory holding the repositories, relative to the workspace.
	Path string `yaml:"path"`
	// Template scaffolded by `wp add` when no --template is given.
	// Empty means an empty repository.
	Template string `yaml:"template,omitempty"`
	// Remote overrides Config.Remote for this kind.
	Remote string `yaml:"remote,omitempty"`
	// Description is shown by `wp kinds`.
	Description string `yaml:"description,omitempty"`
}

// Config is the effective configuration of a workspace: the project name
// from .wp.yaml and the settings merged from the built-in defaults, the user
// configuration and .wp.yaml.
type Config struct {
	Project  string `yaml:"project"`
	Settings `yaml:",inline"`
}

// DefaultKinds is the layout used when the user configuration defines no kind.
func DefaultKinds() map[string]Kind {
	return map[string]Kind{
		"code":      {Path: "code", Description: "application and library source code"},
		"deploy":    {Path: "deploy/envs", Template: "deploy", Description: "deployments, one directory per environment"},
		"package":   {Path: "deploy/packages", Description: "OS packages (rpm, deb)"},
		"terraform": {Path: "deploy/terraform", Template: "terraform", Description: "Terraform/OpenTofu stacks"},
		"image":     {Path: "deploy/images", Template: "image", Description: "container images"},
		"chart":     {Path: "deploy/charts", Template: "chart", Description: "Helm charts"},
		"puppet":    {Path: "deploy/puppet", Template: "puppet", Description: "Puppet modules and control repos"},
		"ci":        {Path: "ci", Template: "ci", Description: "CI/CD pipelines and components"},
		"docs":      {Path: "docs", Template: "docs", Description: "documentation sites"},
	}
}

// Workspace is a loaded workspace.
type Workspace struct {
	Root   string // absolute path of workspace/
	Config Config
}

// Find walks up from dir until it finds a directory holding .wp.yaml.
func Find(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ManifestName)); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("no %s found in %s or its parents (run `wp init`)", ManifestName, abs)
		}
	}
}

// Load finds and loads the workspace containing dir.
func Load(dir string) (*Workspace, error) {
	root, err := Find(dir)
	if err != nil {
		return nil, err
	}
	return LoadAt(root)
}

// LoadAt loads the workspace rooted at root, merged with the user
// configuration.
func LoadAt(root string) (*Workspace, error) {
	user, err := LoadUser()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, ManifestName))
	if err != nil {
		return nil, err
	}
	var local Config
	if err := yaml.Unmarshal(data, &local); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestName, err)
	}
	if err := local.Settings.normalize(root); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(root, ManifestName), err)
	}
	cfg := Config{Project: local.Project, Settings: Effective(user.Settings, local.Settings)}
	if cfg.Project == "" {
		cfg.Project = filepath.Base(filepath.Dir(root))
	}
	return &Workspace{Root: root, Config: cfg}, nil
}

// ProjectDir is the parent of the workspace (holding config/, private/...).
func (w *Workspace) ProjectDir() string { return filepath.Dir(w.Root) }

// KindNames returns the kind names sorted by path.
func (w *Workspace) KindNames() []string {
	names := make([]string, 0, len(w.Config.Kinds))
	for n := range w.Config.Kinds {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return w.Config.Kinds[names[i]].Path < w.Config.Kinds[names[j]].Path
	})
	return names
}

// Kind returns the kind named name.
func (w *Workspace) Kind(name string) (Kind, error) {
	k, ok := w.Config.Kinds[name]
	if !ok {
		return Kind{}, fmt.Errorf("unknown kind %q (known: %s)", name, strings.Join(w.KindNames(), ", "))
	}
	return k, nil
}

// KindOf returns the kind whose directory directly holds rel ("" if none).
// Each kind is a directory of repositories: a repository located at the
// kind path itself (ci/ being a repository) belongs to no kind.
func (w *Workspace) KindOf(rel string) string {
	parent := path.Dir(filepath.ToSlash(rel))
	for name, k := range w.Config.Kinds {
		if k.Path == parent {
			return name
		}
	}
	return ""
}

// LayoutHint explains how to fix a repository outside the kinds: the kind
// whose path looks like its parent directory (deploy/chart -> chart), or
// adding a kind for that directory.
func (w *Workspace) LayoutHint(rel string) string {
	rel = filepath.ToSlash(rel)
	for _, name := range w.KindNames() {
		if w.Config.Kinds[name].Path == rel {
			return fmt.Sprintf("%s is the directory of the %s kind, its repositories go inside: wp mv %s %s/<name>", rel, name, rel, name)
		}
	}
	parent := path.Dir(rel)
	best, bestDist := "", 3
	for _, name := range w.KindNames() {
		if d := distance(w.Config.Kinds[name].Path, parent); d < bestDist {
			best, bestDist = name, d
		}
	}
	if best != "" {
		return fmt.Sprintf("move it: wp mv %s %s (-> %s/%s)", rel, best, w.Config.Kinds[best].Path, path.Base(rel))
	}
	return fmt.Sprintf("add a kind with path %q (wp config edit, or kinds: in %s), or wp mv %s <kind>", parent, ManifestName, rel)
}

// distance is the Levenshtein distance between a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// RemoteProblem reports why the remote pattern used for kind cannot create
// repositories ("" when it is fine): without {name}, every new repository
// would get the same origin.
func (w *Workspace) RemoteProblem(kind string) string {
	pattern, where := w.Config.Remote, "remote"
	if k, ok := w.Config.Kinds[kind]; ok && k.Remote != "" {
		pattern, where = k.Remote, "kinds."+kind+".remote"
	}
	if pattern != "" && !strings.Contains(pattern, "{name}") {
		return fmt.Sprintf("%s %q has no {name}: every new repository would get the same origin (it is a pattern for new repositories, not the URL of the workspace)", where, pattern)
	}
	return ""
}

// RemoteProblems checks the global and per-kind remote patterns.
func (w *Workspace) RemoteProblems() []string {
	var out []string
	if p := w.RemoteProblem(""); p != "" {
		out = append(out, p)
	}
	for _, name := range w.KindNames() {
		if w.Config.Kinds[name].Remote == "" {
			continue
		}
		if p := w.RemoteProblem(name); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// RemoteFor expands the remote pattern of kind for a repository name.
func (w *Workspace) RemoteFor(kind, name string) string {
	pattern := w.Config.Remote
	if k, ok := w.Config.Kinds[kind]; ok && k.Remote != "" {
		pattern = k.Remote
	}
	if pattern == "" {
		return ""
	}
	return strings.NewReplacer(
		"{project}", w.Config.Project,
		"{kind}", kind,
		"{name}", name,
	).Replace(pattern)
}

// Repo is a repository known to the workspace.
type Repo struct {
	git.Submodule
	Kind string
}

// Repos returns the submodules declared in .gitmodules.
func (w *Workspace) Repos() ([]Repo, error) {
	subs, err := git.Submodules(w.Root)
	if err != nil {
		return nil, err
	}
	repos := make([]Repo, 0, len(subs))
	for _, s := range subs {
		repos = append(repos, Repo{Submodule: s, Kind: w.KindOf(s.Path)})
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Path < repos[j].Path })
	return repos, nil
}

// skipDirs are never scanned for nested repositories.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, ".terraform": true, ".venv": true,
	"vendor": true, "__pycache__": true, ".tox": true, ".cache": true,
}

// NestedRepos walks the workspace and returns the paths (relative, slash
// separated) of every git repository below the root. It does not descend
// into the repositories it finds.
func (w *Workspace) NestedRepos() ([]string, error) {
	var found []string
	err := filepath.WalkDir(w.Root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				return filepath.SkipDir
			}
			return err
		}
		if !d.IsDir() || p == w.Root {
			return nil
		}
		if skipDirs[d.Name()] {
			return filepath.SkipDir
		}
		if git.IsRepo(p) {
			rel, _ := filepath.Rel(w.Root, p)
			found = append(found, filepath.ToSlash(rel))
			return filepath.SkipDir
		}
		return nil
	})
	sort.Strings(found)
	return found, err
}

// Ignored reports whether rel is listed in Config.Ignore (or below an entry).
func (w *Workspace) Ignored(rel string) bool {
	for _, ig := range w.Config.Ignore {
		ig = strings.TrimSuffix(filepath.ToSlash(ig), "/")
		if rel == ig || strings.HasPrefix(rel, ig+"/") {
			return true
		}
		if ok, _ := path.Match(ig, rel); ok {
			return true
		}
	}
	return false
}
