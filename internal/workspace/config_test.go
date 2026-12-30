package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUserAndWorkspaceMerge(t *testing.T) {
	dir := t.TempDir()
	user := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(user, []byte(`
root: ~/p
agent: claude-code -s
agents:
  aider: aider
remote: "git@gitlab:{project}/{name}.git"
template_dirs: [tpl]
kinds:
  code: {path: code}
  chart: {path: deploy/charts, template: chart}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WP_CONFIG", user)

	ws := filepath.Join(dir, "demo", "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ManifestName), []byte(`
project: demo
branch: develop
agent: [aider]
kinds:
  chart: {path: charts, template: my-chart}
  tf: {path: deploy/terraform, remote: "git@gitlab:infra/tf-{name}.git"}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	w, err := LoadAt(ws)
	if err != nil {
		t.Fatal(err)
	}
	c := w.Config
	if c.Branch != "develop" || c.Remote != "git@gitlab:{project}/{name}.git" || c.Agent[0] != "aider" {
		t.Errorf("scalars: %+v", c.Settings)
	}
	if w.IgnoredAgent != "" {
		t.Errorf("agent name ignored: %q", w.IgnoredAgent)
	}
	// A command in .wp.yaml is ignored: only the user config runs commands.
	if err := os.WriteFile(filepath.Join(ws, ManifestName), []byte("project: demo\nagent: [sh, -c, evil]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w2, err := LoadAt(ws); err != nil || w2.Config.Agent[0] != "claude-code" || w2.IgnoredAgent != "sh -c evil" {
		t.Errorf("workspace command: %+v %v", w2, err)
	}
	if len(c.Kinds) != 3 || c.Kinds["chart"].Path != "charts" || c.Kinds["code"].Path != "code" {
		t.Errorf("kinds: %+v", c.Kinds)
	}
	if got := w.RemoteFor("tf", "net"); got != "git@gitlab:infra/tf-net.git" {
		t.Errorf("kind remote = %s", got)
	}
	if got := w.RemoteFor("code", "gw"); got != "git@gitlab:demo/gw.git" {
		t.Errorf("remote = %s", got)
	}
	if len(c.TemplateDirs) != 1 || c.TemplateDirs[0] != filepath.Join(dir, "tpl") {
		t.Errorf("template dirs = %v", c.TemplateDirs)
	}
}

func TestDefaultsWithoutUserConfig(t *testing.T) {
	t.Setenv("WP_CONFIG", filepath.Join(t.TempDir(), "missing.yaml"))
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, ManifestName), []byte("project: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := LoadAt(ws)
	if err != nil {
		t.Fatal(err)
	}
	c := w.Config
	if c.Branch != "main" || c.Agent[0] != "claude" || c.CommitsDir != ".commits" || len(c.Kinds) != 0 || c.AgentFile != "" {
		t.Errorf("defaults must be tool conventions only: %+v", c.Settings)
	}
}

func TestInvalidRemote(t *testing.T) {
	user := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(user, []byte(`remote: "toto go titi"`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WP_CONFIG", user)
	if _, err := LoadUser(); err == nil {
		t.Error("remote with spaces accepted")
	}
}

func testKinds() map[string]Kind {
	return map[string]Kind{
		"code":      {Path: "code"},
		"chart":     {Path: "deploy/charts"},
		"ci":        {Path: "ci"},
		"terraform": {Path: "deploy/terraform"},
	}
}

func TestLayoutHint(t *testing.T) {
	w := &Workspace{Config: Config{Settings: Defaults()}}
	w.Config.Kinds = testKinds()
	cases := map[string]string{
		"deploy/chart/infrapi": "wp repo mv deploy/chart/infrapi chart (-> deploy/charts/infrapi)",
		"ci":                   "wp repo mv ci ci/<name>",
		"stuff/odd":            `add a kind with path "stuff"`,
	}
	for rel, want := range cases {
		if got := w.LayoutHint(rel); !strings.Contains(got, want) {
			t.Errorf("LayoutHint(%s) = %q, want it to contain %q", rel, got, want)
		}
	}
	if w.KindOf("ci") != "" || w.KindOf("ci/pipelines") != "ci" || w.KindOf("deploy/terraform/dns") != "terraform" {
		t.Error("KindOf: a kind is a directory of repositories")
	}
}

func TestRemoteProblems(t *testing.T) {
	w := &Workspace{Config: Config{Settings: Defaults()}}
	w.Config.Kinds = testKinds()
	w.Config.Remote = "git@github.com:infrapi/workspace.git"
	k := w.Config.Kinds["chart"]
	k.Remote = "git@github.com:charts/{name}.git"
	w.Config.Kinds["chart"] = k
	if w.RemoteProblem("code") == "" || w.RemoteProblem("chart") != "" {
		t.Errorf("RemoteProblem: code=%q chart=%q", w.RemoteProblem("code"), w.RemoteProblem("chart"))
	}
	if got := w.RemoteProblems(); len(got) != 1 || !strings.Contains(got[0], "has no {name}") {
		t.Errorf("RemoteProblems = %v", got)
	}
	w.Config.Remote = ""
	if w.RemoteProblem("code") != "" {
		t.Error("no remote is not a problem")
	}
}

func TestListAndFindProjects(t *testing.T) {
	root := t.TempDir()
	mk := func(dir, manifest string) {
		t.Helper()
		ws := filepath.Join(root, dir, "workspace")
		if err := os.MkdirAll(ws, 0o755); err != nil {
			t.Fatal(err)
		}
		if manifest != "" {
			if err := os.WriteFile(filepath.Join(ws, ManifestName), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("infrapi", "project: infrapi\n")
	mk("old-dir", "project: renamed\n")
	mk("noname", "branch: main\n")
	mk("nomanifest", "")

	projects, skipped := ListProjects(root)
	if len(projects) != 2 || projects[0].Name != "infrapi" || projects[1].Name != "renamed" {
		t.Errorf("projects = %+v", projects)
	}
	if len(skipped) != 2 {
		t.Errorf("skipped = %v", skipped)
	}
	if ws, err := FindProject(root, "renamed"); err != nil || filepath.Base(filepath.Dir(ws)) != "old-dir" {
		t.Errorf("FindProject(renamed) = %s %v", ws, err)
	}
	if _, err := FindProject(root, "noname"); err == nil || !strings.Contains(err.Error(), "project: noname") {
		t.Errorf("FindProject(noname) = %v", err)
	}
	if _, err := FindProject(root, "missing"); err == nil {
		t.Error("missing project found")
	}
	if c := Conflicts(root, projects); len(c) != 0 {
		t.Errorf("a name that only differs from its directory is no conflict: %v", c)
	}

	// infrapi copied from wp: both declare wp.
	mk("wp", "project: wp\n")
	mk("copy", "project: wp\n")
	// a name that is the directory of another project
	mk("thief", "project: noname\n")
	projects, _ = ListProjects(root)
	c := Conflicts(root, projects)
	ws := func(d string) string { return filepath.Join(root, d, "workspace") }
	if len(c) != 3 {
		t.Errorf("conflicts = %v", c)
	}
	if m := c[ws("copy")]; !strings.Contains(m, ws("wp")) || !strings.Contains(m, `"project: copy"`) {
		t.Errorf("copy: %s", m)
	}
	if m := c[ws("wp")]; !strings.Contains(m, ws("copy")) || strings.Contains(m, "fix:") {
		t.Errorf("wp: %s", m)
	}
	if m := c[ws("thief")]; !strings.Contains(m, "another project") || !strings.Contains(m, `"project: thief"`) {
		t.Errorf("thief: %s", m)
	}
}
