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
		"deploy/chart/infrapi": "wp mv deploy/chart/infrapi chart (-> deploy/charts/infrapi)",
		"ci":                   "wp mv ci ci/<name>",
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
