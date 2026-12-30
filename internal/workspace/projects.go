package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// DeclaredProject reads the project field of <wsDir>/.wp.yaml ("" when the
// file or the field is missing).
func DeclaredProject(wsDir string) string {
	data, err := os.ReadFile(filepath.Join(wsDir, ManifestName))
	if err != nil {
		return ""
	}
	var m struct {
		Project string `yaml:"project"`
	}
	if yaml.Unmarshal(data, &m) != nil {
		return ""
	}
	return m.Project
}

// Project is a project of the root directory.
type Project struct {
	Name      string // declared in .wp.yaml
	Workspace string // absolute path of its workspace/
}

// ListProjects returns the projects of root: the <dir>/workspace whose
// .wp.yaml declares a project name. A name is required for a project to be
// known to the CLI; the directories without one are returned in skipped.
func ListProjects(root string) (projects []Project, skipped []string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		ws := filepath.Join(root, e.Name(), "workspace")
		if info, err := os.Stat(ws); err != nil || !info.IsDir() {
			continue
		}
		if name := DeclaredProject(ws); name != "" {
			projects = append(projects, Project{Name: name, Workspace: ws})
		} else {
			skipped = append(skipped, filepath.Join(root, e.Name()))
		}
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	return projects, skipped
}

// FindProject returns the workspace of the project declared as name in
// root: <root>/<name>/workspace first, else any workspace declaring it.
func FindProject(root, name string) (string, error) {
	direct := filepath.Join(root, name, "workspace")
	if DeclaredProject(direct) == name {
		return direct, nil
	}
	projects, _ := ListProjects(root)
	var matches []string
	for _, p := range projects {
		if p.Name == name {
			matches = append(matches, p.Workspace)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		if _, err := os.Stat(direct); err == nil {
			if declared := DeclaredProject(direct); declared != "" {
				return "", fmt.Errorf("%s declares project %q, not %q", filepath.Join(direct, ManifestName), declared, name)
			}
			return "", fmt.Errorf("%s has no project name: add \"project: %s\" to %s", filepath.Dir(direct), name, filepath.Join(direct, ManifestName))
		}
		return "", fmt.Errorf("no project %q in %s", name, root)
	}
	return "", fmt.Errorf("project %q is declared by several workspaces: %v", name, matches)
}

// Conflicts returns, by workspace, why the project name it declares
// collides with another project: several workspaces declare the name, or
// it is the directory name of another project. A name that only differs
// from its own directory is not a conflict.
func Conflicts(root string, projects []Project) map[string]string {
	byName := map[string][]string{}
	for _, p := range projects {
		byName[p.Name] = append(byName[p.Name], p.Workspace)
	}
	out := map[string]string{}
	for _, p := range projects {
		dir := filepath.Base(filepath.Dir(p.Workspace))
		fix := ""
		if p.Name != dir {
			fix = fmt.Sprintf(" (fix: \"project: %s\" in %s?)", dir, filepath.Join(p.Workspace, ManifestName))
		}
		if all := byName[p.Name]; len(all) > 1 {
			var others []string
			for _, w := range all {
				if w != p.Workspace {
					others = append(others, w)
				}
			}
			out[p.Workspace] = fmt.Sprintf("project %q is also declared by %s%s", p.Name, strings.Join(others, ", "), fix)
			continue
		}
		if p.Name == dir {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, p.Name, "workspace")); err == nil && info.IsDir() {
			out[p.Workspace] = fmt.Sprintf("declares project %q, the directory of another project%s", p.Name, fix)
		}
	}
	return out
}
