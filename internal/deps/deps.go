// Package deps updates the dependencies of the repositories of a workspace.
// Each technology is an Ecosystem; Go is the only one today, Ruby (bundler)
// and Python (pip/uv/poetry) only need to implement the same interface.
package deps

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Dependency change or available update.
type Dependency struct {
	Path     string `json:"path"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Indirect bool   `json:"indirect,omitempty"`
	// Directive is a language/toolchain requirement (the go line of go.mod).
	Directive bool `json:"directive,omitempty"`
}

func (d Dependency) String() string {
	switch {
	case d.Directive:
		return fmt.Sprintf("%s directive %s -> %s", d.Path, d.From, d.To)
	case d.From == "":
		return fmt.Sprintf("%s %s (new)", d.Path, d.To)
	case d.To == "":
		return fmt.Sprintf("%s %s (removed)", d.Path, d.From)
	}
	return fmt.Sprintf("%s %s -> %s", d.Path, d.From, d.To)
}

// Options tune an update.
type Options struct {
	Patch bool      // only patch releases
	Test  bool      // build and test after the update
	Log   io.Writer // command output (verbose), nil to discard
}

// Ecosystem is a dependency manager.
type Ecosystem interface {
	// Name is the short name used by --eco (go, ruby, python...).
	Name() string
	// Title is the name used in commit messages (Go, Ruby, Python...).
	Title() string
	// Manifests returns the directories of repo holding a project of this
	// ecosystem, relative to repo ("." for the root).
	Manifests(repo string) []string
	// Files are the manifest and lock files an update may change.
	Files() []string
	// Outdated lists the direct dependencies with an available update.
	Outdated(ctx context.Context, dir string) ([]Dependency, error)
	// Update upgrades the dependencies and returns what changed.
	Update(ctx context.Context, dir string, opts Options) ([]Dependency, error)
}

// All returns every supported ecosystem.
func All() []Ecosystem {
	return []Ecosystem{Go{}}
}

// Find returns the ecosystems named in names (all when empty).
func Find(names []string) ([]Ecosystem, error) {
	if len(names) == 0 {
		return All(), nil
	}
	var out []Ecosystem
	for _, n := range names {
		found := false
		for _, e := range All() {
			if e.Name() == n {
				out = append(out, e)
				found = true
			}
		}
		if !found {
			var known []string
			for _, e := range All() {
				known = append(known, e.Name())
			}
			return nil, fmt.Errorf("unknown ecosystem %q (supported: %s)", n, strings.Join(known, ", "))
		}
	}
	return out, nil
}

// skipDirs are never searched for manifests.
var skipDirs = map[string]bool{
	"vendor": true, "testdata": true, "node_modules": true, ".git": true,
	".terraform": true, ".venv": true, "venv": true, "__pycache__": true,
}

// findFiles returns the directories of repo (relative) holding file, without
// entering nested repositories or skipped/hidden directories.
func findFiles(repo, file string) []string {
	var dirs []string
	_ = filepath.WalkDir(repo, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if p != repo {
				name := d.Name()
				if skipDirs[name] || strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
					return filepath.SkipDir // nested repository
				}
			}
			return nil
		}
		if d.Name() == file {
			rel, _ := filepath.Rel(repo, filepath.Dir(p))
			dirs = append(dirs, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(dirs)
	return dirs
}

// run executes a command in dir; its combined output goes to log and, on
// failure, into the error.
func run(ctx context.Context, dir string, env []string, log io.Writer, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if log != nil {
		fmt.Fprintf(log, "$ %s %s\n", name, strings.Join(args, " "))
		cmd.Stderr = io.MultiWriter(&stderr, log)
	}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

// Diff compares two dependency sets (path -> version).
func Diff(before, after map[string]Dependency) []Dependency {
	var out []Dependency
	for p, a := range after {
		b, ok := before[p]
		switch {
		case !ok:
			out = append(out, Dependency{Path: p, To: a.From, Indirect: a.Indirect})
		case b.From != a.From:
			out = append(out, Dependency{Path: p, From: b.From, To: a.From, Indirect: a.Indirect})
		}
	}
	for p, b := range before {
		if _, ok := after[p]; !ok {
			out = append(out, Dependency{Path: p, From: b.From, Indirect: b.Indirect})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Indirect != out[j].Indirect {
			return !out[i].Indirect
		}
		return out[i].Path < out[j].Path
	})
	return out
}
