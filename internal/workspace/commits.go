package workspace

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CommitDir holds the prepared commit messages, one file per repository,
// named after its path: deploy/charts/gw -> .commits/deploy-charts-gw.txt,
// the workspace itself -> .commits/workspace.txt. It is git-ignored.
const CommitDir = ".commits"

// WorkspaceMessage is the message file name of the superproject.
const WorkspaceMessage = "workspace"

// CommitFile returns the message file of the repository at rel ("." for
// the workspace).
func (w *Workspace) CommitFile(rel string) string {
	name := WorkspaceMessage
	if rel != "." && rel != "" {
		name = strings.ReplaceAll(strings.Trim(filepath.ToSlash(rel), "/"), "/", "-")
	}
	return filepath.Join(w.Root, CommitDir, name+".txt")
}

// PendingMessage is a prepared message waiting for `wp commit`.
type PendingMessage struct {
	Path string // repository path, "." for the workspace; "" when unknown
	File string // absolute path of the message
}

// PendingMessages lists the message files and the repository each belongs
// to. The workspace message comes last: it must be committed after the
// submodules so that it records their new commits.
func (w *Workspace) PendingMessages() ([]PendingMessage, error) {
	entries, err := os.ReadDir(filepath.Join(w.Root, CommitDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	repos, err := w.Repos()
	if err != nil {
		return nil, err
	}
	byFile := map[string]string{w.CommitFile("."): "."}
	for _, r := range repos {
		byFile[w.CommitFile(r.Path)] = r.Path
	}
	var out []PendingMessage
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		file := filepath.Join(w.Root, CommitDir, e.Name())
		out = append(out, PendingMessage{Path: byFile[file], File: file})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Path == ".") != (out[j].Path == ".") {
			return out[j].Path == "."
		}
		return out[i].File < out[j].File
	})
	return out, nil
}
