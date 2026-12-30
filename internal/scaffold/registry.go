package scaffold

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Source is a directory of templates (one sub-directory per template).
type Source struct {
	Origin string
	FS     fs.FS
}

// Registry looks templates up in its sources, first match wins.
type Registry struct {
	Sources []Source
	// Update downloads remote templates again instead of using the cache.
	Update bool
	// Searched lists the template directories looked at, existing or not,
	// for the not-found error.
	Searched []string
}

// DirSource returns a Source for dir when it exists.
func DirSource(origin, dir string) (Source, bool) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return Source{}, false
	}
	return Source{Origin: origin, FS: os.DirFS(dir)}, true
}

// UserDir is the per-user template directory ($XDG_CONFIG_HOME/wp/templates).
func UserDir() string {
	if dir := os.Getenv("WP_TEMPLATES"); dir != "" {
		return dir
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cfg, "wp", "templates")
}

// Find returns a template:
//
//   - a go-getter source (git URL, github.com/..., archive) is downloaded to
//     the cache, see RemoteSpec;
//   - ./dir, ../dir, /dir or ~/dir is read from that directory;
//   - anything else is a name looked up in the sources.
func (r *Registry) Find(name string) (*Template, error) {
	if IsRemote(name) {
		spec := RemoteSpec{Src: name}
		dir, err := spec.Fetch(context.Background(), r.Update)
		if err != nil {
			return nil, err
		}
		return Load(spec.Name(), name, os.DirFS(dir))
	}
	if strings.HasPrefix(name, ".") || filepath.IsAbs(name) || strings.HasPrefix(name, "~") {
		if strings.HasPrefix(name, "~") {
			home, _ := os.UserHomeDir()
			name = filepath.Join(home, strings.TrimPrefix(name, "~"))
		}
		abs, err := filepath.Abs(name)
		if err != nil {
			return nil, err
		}
		src, ok := DirSource(abs, abs)
		if !ok {
			return nil, fmt.Errorf("template directory %s not found", abs)
		}
		return Load(filepath.Base(abs), abs, src.FS)
	}
	for _, s := range r.Sources {
		if info, err := fs.Stat(s.FS, name); err == nil && info.IsDir() {
			sub, err := fs.Sub(s.FS, name)
			if err != nil {
				return nil, err
			}
			return Load(name, s.Origin, sub)
		}
	}
	if len(r.Searched) > 0 {
		return nil, fmt.Errorf("template %q not found in %s (see `wp template list`)", name, strings.Join(r.Searched, ", "))
	}
	return nil, fmt.Errorf("template %q not found (see `wp template list`)", name)
}

// Entry describes a template in List.
type Entry struct {
	Name        string
	Origin      string
	Description string
	Shadows     []string // origins of templates with the same name it hides
}

// List returns every template, the first source winning on name clashes.
// Templates whose name starts with "_" are internal and hidden.
func (r *Registry) List() ([]Entry, error) {
	byName := map[string]*Entry{}
	for _, s := range r.Sources {
		dirs, err := fs.ReadDir(s.FS, ".")
		if err != nil {
			continue
		}
		for _, d := range dirs {
			if !d.IsDir() || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") {
				continue
			}
			if e, ok := byName[d.Name()]; ok {
				e.Shadows = append(e.Shadows, s.Origin)
				continue
			}
			e := &Entry{Name: d.Name(), Origin: s.Origin}
			if t, err := r.Find(d.Name()); err == nil {
				e.Description = t.Manifest.Description
			} else {
				e.Description = "error: " + err.Error()
			}
			byName[d.Name()] = e
		}
	}
	out := make([]Entry, 0, len(byName))
	for _, e := range byName {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
