// Package check verifies that a workspace is in sync: every repository is a
// declared submodule, every submodule is checked out, and each repository is
// clean and level with its upstream.
package check

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/workspace"
)

// Level of a finding.
type Level int

const (
	OK Level = iota
	Info
	Warn
	Error
)

func (l Level) String() string {
	return [...]string{"ok", "info", "warn", "error"}[l]
}

// MarshalText makes levels readable in JSON.
func (l Level) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// Finding is one problem on a repository.
type Finding struct {
	Level   Level  `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Report is the state of one repository.
type Report struct {
	Path      string    `json:"path"`
	Kind      string    `json:"kind,omitempty"`
	URL       string    `json:"url,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	Upstream  string    `json:"upstream,omitempty"`
	Ahead     int       `json:"ahead"`
	Behind    int       `json:"behind"`
	Changed   int       `json:"changed"`
	Untracked int       `json:"untracked"`
	Findings  []Finding `json:"findings,omitempty"`
}

// Level is the worst level of the report findings.
func (r *Report) Level() Level {
	lvl := OK
	for _, f := range r.Findings {
		if f.Level > lvl {
			lvl = f.Level
		}
	}
	return lvl
}

func (r *Report) add(l Level, code, format string, args ...any) {
	r.Findings = append(r.Findings, Finding{Level: l, Code: code, Message: fmt.Sprintf(format, args...)})
}

// Options tune Run.
type Options struct {
	Fetch    bool // git fetch every repository first
	Jobs     int  // parallel git processes
	Recorded bool // report submodules whose HEAD differs from the gitlink
}

// Run checks the workspace. The first report is the superproject itself
// (path ".").
func Run(ws *workspace.Workspace, opts Options) ([]*Report, error) {
	repos, err := ws.Repos()
	if err != nil {
		return nil, err
	}
	nested, err := ws.NestedRepos()
	if err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	for _, r := range repos {
		declared[r.Path] = true
	}

	reports := []*Report{{Path: "."}}
	for _, r := range repos {
		reports = append(reports, &Report{Path: r.Path, Kind: r.Kind, URL: r.URL})
	}
	for _, p := range nested {
		if !declared[p] && !ws.Ignored(p) {
			rep := &Report{Path: p, Kind: ws.KindOf(p)}
			rep.add(Error, "orphan", "git repository not declared in .gitmodules (fix: wp repo adopt %s)", p)
			reports = append(reports, rep)
		}
	}
	byPath := map[string]workspace.Repo{}
	for _, r := range repos {
		byPath[r.Path] = r
	}

	jobs := opts.Jobs
	if jobs <= 0 {
		jobs = 8
	}
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	for _, rep := range reports {
		wg.Add(1)
		sem <- struct{}{}
		go func(rep *Report) {
			defer wg.Done()
			defer func() { <-sem }()
			repo, isSub := byPath[rep.Path]
			inspect(ws, rep, repo, isSub, opts)
		}(rep)
	}
	wg.Wait()

	sort.SliceStable(reports[1:], func(i, j int) bool { return reports[i+1].Path < reports[j+1].Path })
	return reports, nil
}

func inspect(ws *workspace.Workspace, rep *Report, repo workspace.Repo, isSub bool, opts Options) {
	if _, err := os.Stat(ws.CommitFile(rep.Path)); err == nil {
		rep.add(Info, "message", "prepared commit message in %s/ (wp c)", ws.Config.CommitsDir)
	}
	dir := filepath.Join(ws.Root, filepath.FromSlash(rep.Path))
	if rep.Path == "." {
		if workspace.DeclaredProject(ws.Root) == "" {
			rep.add(Warn, "project", "%s has no project name: the project is not known to wp (add \"project: %s\")", workspace.ManifestName, ws.Config.Project)
		}
		root := filepath.Dir(ws.ProjectDir())
		projects, _ := workspace.ListProjects(root)
		if msg, ok := workspace.Conflicts(root, projects)[ws.Root]; ok {
			rep.add(Warn, "project", "%s", msg)
		}
		for _, k := range workspace.IgnoredKeys(ws.Root) {
			rep.add(Warn, "agent", "%s: %s ignored, only the user config defines agents", workspace.ManifestName, k)
		}
		if ws.IgnoredAgent != "" {
			rep.add(Warn, "agent", "%s: agent %q ignored, it must name an agent of the user config (agents:)", workspace.ManifestName, ws.IgnoredAgent)
		}
		for _, p := range ws.RemoteProblems() {
			rep.add(Warn, "remote", "%s", p)
		}
		dir = ws.Root
		if !git.IsRepo(dir) {
			rep.add(Error, "no-git", "the workspace is not a git repository (run: git init)")
			return
		}
	}

	if isSub {
		if !git.IsRepo(dir) {
			rep.add(Error, "missing", "submodule not checked out (fix: wp sync)")
			return
		}
		if rep.Kind == "" && len(ws.Config.Kinds) > 0 {
			rep.add(Warn, "layout", "outside the kinds: %s", ws.LayoutHint(rep.Path))
		}
		origin := git.RemoteURL(dir, "origin")
		switch {
		case origin == "":
			rep.add(Warn, "no-origin", "no origin remote")
		case git.NormalizeURL(origin) != git.NormalizeURL(repo.URL):
			rep.add(Error, "url", "origin %s differs from .gitmodules %s (fix: git submodule sync)", origin, repo.URL)
		}
	} else if rep.Path != "." {
		rep.URL = git.RemoteURL(dir, "origin")
	}

	st, err := git.GetStatus(dir)
	if err != nil {
		rep.add(Error, "status", "%s", firstLine(err.Error()))
		return
	}
	// Only fetch branches tracking a remote: a repository not pushed yet has
	// nothing to compare with.
	if opts.Fetch && st.Upstream != "" {
		if _, err := git.Run(dir, "fetch", "--quiet", "--prune"); err != nil {
			rep.add(Warn, "fetch", "%s", firstLine(err.Error()))
		} else if st, err = git.GetStatus(dir); err != nil {
			rep.add(Error, "status", "%s", firstLine(err.Error()))
			return
		}
	}
	rep.Branch, rep.Upstream = st.Branch, st.Upstream
	rep.Ahead, rep.Behind = st.Ahead, st.Behind
	rep.Changed, rep.Untracked = st.Changed, st.Untracked

	switch {
	case st.Commit == "(initial)":
		rep.add(Warn, "no-commit", "no commit yet")
	case st.Detached():
		lvl := Info
		if isSub && repo.Branch != "" {
			lvl = Warn
		}
		rep.add(lvl, "detached", "detached HEAD at %s", short(st.Commit))
	case st.Upstream == "":
		rep.add(Warn, "no-upstream", "branch %s has no upstream (fix: git push -u origin %s)", st.Branch, st.Branch)
	}
	if st.Ahead > 0 && st.Behind > 0 {
		rep.add(Warn, "diverged", "diverged from %s (%d ahead, %d behind)", st.Upstream, st.Ahead, st.Behind)
	} else if st.Ahead > 0 {
		rep.add(Warn, "ahead", "%d commit(s) not pushed", st.Ahead)
	} else if st.Behind > 0 {
		rep.add(Warn, "behind", "%d commit(s) to pull", st.Behind)
	}
	if st.Changed > 0 {
		rep.add(Warn, "dirty", "%d uncommitted change(s)", st.Changed)
	}
	if st.Untracked > 0 {
		rep.add(Info, "untracked", "%d untracked file(s)", st.Untracked)
	}
	if git.HasStash(dir) {
		rep.add(Info, "stash", "stashed changes")
	}
	if isSub && opts.Recorded && st.Commit != "(initial)" {
		if link := git.Gitlink(ws.Root, rep.Path); link != "" && link != st.Commit {
			rep.add(Info, "pointer", "HEAD %s differs from the commit recorded by the workspace %s", short(st.Commit), short(link))
		}
	}
}

func short(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// FirstLine returns the first line of s.
func FirstLine(s string) string { return firstLine(s) }
