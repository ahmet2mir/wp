// Package git wraps the git command line. wp shells out to git on purpose:
// it behaves exactly like the git the user runs by hand (config, hooks,
// credentials, ssh agent) and adds no dependency.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Run executes git in dir and returns its trimmed stdout.
func Run(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// RunStream executes git in dir with stdout/stderr attached to the terminal.
func RunStream(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// IsRepo reports whether dir is the top level of a git repository
// (a .git directory, or a .git file for absorbed submodules and worktrees).
func IsRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// HasCommit reports whether the repository has at least one commit.
func HasCommit(dir string) bool {
	_, err := Run(dir, "rev-parse", "--verify", "-q", "HEAD")
	return err == nil
}

// RemoteURL returns the URL of the given remote, or "" when it is not set.
func RemoteURL(dir, remote string) string {
	url, err := Run(dir, "remote", "get-url", remote)
	if err != nil {
		return ""
	}
	return url
}

// Status is the parsed output of `git status --porcelain=v2 --branch`.
type Status struct {
	Branch    string // empty when HEAD is detached
	Commit    string
	Upstream  string
	Ahead     int
	Behind    int
	Changed   int // staged or unstaged modifications, renames, conflicts
	Untracked int
}

// Detached reports whether HEAD is detached.
func (s Status) Detached() bool { return s.Branch == "" }

// GetStatus reads the branch and working tree state of the repository.
func GetStatus(dir string) (Status, error) {
	out, err := Run(dir, "status", "--porcelain=v2", "--branch", "--ignore-submodules=dirty")
	if err != nil {
		return Status{}, err
	}
	return ParseStatus(out), nil
}

// ParseStatus parses porcelain v2 output.
func ParseStatus(out string) Status {
	var s Status
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "# branch.oid "):
			s.Commit = strings.TrimPrefix(line, "# branch.oid ")
		case strings.HasPrefix(line, "# branch.head "):
			if head := strings.TrimPrefix(line, "# branch.head "); head != "(detached)" {
				s.Branch = head
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			s.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
		case strings.HasPrefix(line, "# branch.ab "):
			fields := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			if len(fields) == 2 {
				s.Ahead, _ = strconv.Atoi(strings.TrimPrefix(fields[0], "+"))
				s.Behind, _ = strconv.Atoi(strings.TrimPrefix(fields[1], "-"))
			}
		case strings.HasPrefix(line, "? "):
			s.Untracked++
		case strings.HasPrefix(line, "1 "), strings.HasPrefix(line, "2 "), strings.HasPrefix(line, "u "):
			s.Changed++
		}
	}
	return s
}

// HasStash reports whether the repository has stashed changes.
func HasStash(dir string) bool {
	_, err := Run(dir, "rev-parse", "-q", "--verify", "refs/stash")
	return err == nil
}

// Submodule is an entry of .gitmodules.
type Submodule struct {
	Name   string
	Path   string
	URL    string
	Branch string
}

// Submodules reads .gitmodules in the superproject at root.
func Submodules(root string) ([]Submodule, error) {
	if _, err := os.Stat(filepath.Join(root, ".gitmodules")); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	out, err := Run(root, "config", "--file", ".gitmodules", "--get-regexp", `^submodule\..*\.(path|url|branch)$`)
	if err != nil {
		// An empty .gitmodules makes git config exit 1 without output.
		if strings.Contains(err.Error(), "exit status 1") {
			return nil, nil
		}
		return nil, err
	}
	byName := map[string]*Submodule{}
	var order []string
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		key = strings.TrimPrefix(key, "submodule.")
		dot := strings.LastIndex(key, ".")
		if dot < 0 {
			continue
		}
		name, field := key[:dot], key[dot+1:]
		sm, found := byName[name]
		if !found {
			sm = &Submodule{Name: name}
			byName[name] = sm
			order = append(order, name)
		}
		switch field {
		case "path":
			sm.Path = filepath.ToSlash(value)
		case "url":
			sm.URL = value
		case "branch":
			sm.Branch = value
		}
	}
	subs := make([]Submodule, 0, len(order))
	for _, name := range order {
		subs = append(subs, *byName[name])
	}
	return subs, nil
}

// Gitlink returns the commit recorded by the superproject for path, or ""
// when the path is not registered in the index.
func Gitlink(root, path string) string {
	out, err := Run(root, "ls-files", "--stage", "--", path)
	if err != nil || out == "" {
		return ""
	}
	fields := strings.Fields(out)
	if len(fields) < 2 || fields[0] != "160000" {
		return ""
	}
	return fields[1]
}

// NormalizeURL makes two remote URLs comparable: scp-like and ssh:// forms,
// trailing ".git" and "/" are folded together.
func NormalizeURL(url string) string {
	u := strings.TrimSpace(url)
	u = strings.TrimSuffix(u, "/")
	u = strings.TrimSuffix(u, ".git")
	for _, prefix := range []string{"ssh://", "https://", "http://", "git://"} {
		u = strings.TrimPrefix(u, prefix)
	}
	u = strings.TrimPrefix(u, "git@")
	if host, path, ok := strings.Cut(u, ":"); ok && !strings.Contains(host, "/") {
		// host:port/path or scp-like host:path
		if i := strings.Index(path, "/"); i > 0 {
			if _, err := strconv.Atoi(path[:i]); err == nil {
				path = path[i+1:]
			}
		}
		u = host + "/" + path
	}
	return strings.ToLower(u)
}
