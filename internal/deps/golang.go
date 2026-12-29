package deps

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Go updates Go modules with go get and go mod tidy.
//
// Each module is updated on its own (GOWORK=off). Major versions (a new
// /vN import path) are never picked up by go get -u: Outdated does not list
// them either.
type Go struct{}

// Name implements Ecosystem.
func (Go) Name() string { return "go" }

// Title implements Ecosystem.
func (Go) Title() string { return "Go" }

// Files implements Ecosystem.
func (Go) Files() []string { return []string{"go.mod", "go.sum"} }

// Manifests implements Ecosystem.
func (Go) Manifests(repo string) []string { return findFiles(repo, "go.mod") }

var goEnv = []string{"GOWORK=off", "GOFLAGS=-mod=mod"}

type goModule struct {
	Path     string
	Version  string
	Main     bool
	Indirect bool
	Update   *struct{ Version string }
}

// Outdated implements Ecosystem.
func (Go) Outdated(ctx context.Context, dir string) ([]Dependency, error) {
	out, err := run(ctx, dir, goEnv, nil, "go", "list", "-m", "-u", "-json", "all")
	if err != nil {
		return nil, err
	}
	var deps []Dependency
	dec := json.NewDecoder(strings.NewReader(out))
	for {
		var m goModule
		if err := dec.Decode(&m); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		if m.Main || m.Indirect || m.Update == nil {
			continue
		}
		deps = append(deps, Dependency{Path: m.Path, From: m.Version, To: m.Update.Version})
	}
	return deps, nil
}

// requires reads the go directive and the require block of go.mod.
func requires(ctx context.Context, dir string) (string, map[string]Dependency, error) {
	out, err := run(ctx, dir, goEnv, nil, "go", "mod", "edit", "-json")
	if err != nil {
		return "", nil, err
	}
	var mod struct {
		Go      string
		Require []struct {
			Path     string
			Version  string
			Indirect bool
		}
	}
	if err := json.Unmarshal([]byte(out), &mod); err != nil {
		return "", nil, err
	}
	reqs := make(map[string]Dependency, len(mod.Require))
	for _, r := range mod.Require {
		reqs[r.Path] = Dependency{Path: r.Path, From: r.Version, Indirect: r.Indirect}
	}
	return mod.Go, reqs, nil
}

// Update implements Ecosystem.
func (Go) Update(ctx context.Context, dir string, opts Options) ([]Dependency, error) {
	goBefore, before, err := requires(ctx, dir)
	if err != nil {
		return nil, err
	}
	upgrade := "-u"
	if opts.Patch {
		upgrade = "-u=patch"
	}
	steps := [][]string{
		{"get", upgrade, "-t", "./..."},
		{"mod", "tidy"},
	}
	if _, err := os.Stat(filepath.Join(dir, "vendor", "modules.txt")); err == nil {
		steps = append(steps, []string{"mod", "vendor"})
	}
	if opts.Test {
		steps = append(steps, []string{"build", "./..."}, []string{"test", "./..."})
	}
	for _, s := range steps {
		if _, err := run(ctx, dir, goEnv, opts.Log, "go", s...); err != nil {
			return nil, err
		}
	}
	goAfter, after, err := requires(ctx, dir)
	if err != nil {
		return nil, err
	}
	changes := Diff(before, after)
	if goBefore != goAfter {
		changes = append([]Dependency{{Path: "go", From: goBefore, To: goAfter, Directive: true}}, changes...)
	}
	return changes, nil
}
