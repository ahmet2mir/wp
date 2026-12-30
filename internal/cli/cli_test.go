package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ahmet2mir/wp/internal/check"
	"github.com/ahmet2mir/wp/internal/scaffold"
	"github.com/ahmet2mir/wp/internal/workspace"
)

// isolateGit makes git ignore the user configuration (signing, hooks...).
func isolateGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// An empty file rather than os.DevNull: NUL is not a file for git on Windows.
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "protocol.file.allow")
	t.Setenv("GIT_CONFIG_VALUE_0", "always")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "wp test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "wp@example.com")
	}
	t.Setenv("WP_TEMPLATES", t.TempDir())
	t.Setenv("WP_AGENT", "")
	userConfig(t, "")
}

// examplesDir is the absolute path of examples/templates: wp ships no
// template, the tests use (and so validate) the examples.
func examplesDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../../examples/templates")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func examplesRegistry(t *testing.T) *scaffold.Registry {
	t.Helper()
	src, ok := scaffold.DirSource("examples", examplesDir(t))
	if !ok {
		t.Fatal("examples/templates not found")
	}
	return &scaffold.Registry{Sources: []scaffold.Source{src}}
}

// yamlQuote single-quotes s for YAML (Windows paths hold backslashes and a
// drive colon).
func yamlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// fileURL is a file:// URL for a local path, file:///D:/x on Windows.
func fileURL(p string) string {
	u := filepath.ToSlash(p)
	if !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	return "file://" + u
}

// userConfig writes the test user configuration: the example templates and
// kinds, plus extra YAML (which may override them).
func userConfig(t *testing.T, extra string) {
	t.Helper()
	content := `template_dirs: [` + yamlQuote(examplesDir(t)) + `]
init:
  dirs: [config, private, tests, trash]
  template: workspace
agent_file: AGENT.md
kinds:
  code: {path: code}
  deploy: {path: deploy/envs, template: deploy}
  package: {path: deploy/packages}
  image: {path: deploy/images, template: image}
  chart: {path: deploy/charts, template: chart}
  puppet: {path: deploy/puppet, template: puppet}
  terraform: {path: deploy/terraform, template: terraform}
  ci: {path: ci, template: ci}
  docs: {path: docs, template: docs}
` + extra
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WP_CONFIG", p)
}

func run(t *testing.T, dir string, args ...string) error {
	t.Helper()
	g = globals{dir: "."}
	cmd := newRoot()
	cmd.SetArgs(append([]string{"-C", dir}, args...))
	return cmd.Execute()
}

func sh(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	c := exec.Command(name, args...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
}

func TestExampleTemplatesRender(t *testing.T) {
	reg := examplesRegistry(t)
	entries, err := reg.List()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if len(names) < 9 {
		t.Fatalf("missing example templates: %v", names)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			tpl, err := reg.Find(name)
			if err != nil {
				t.Fatal(err)
			}
			values := map[string]any{"Name": "my-app", "Project": "demo", "Kind": "x", "Path": "x/my-app", "Remote": "git@gitlab.example.com:demo/my-app.git", "Branch": "main"}
			if err := tpl.Resolve(values, nil); err != nil {
				t.Fatal(err)
			}
			dst := t.TempDir()
			res, err := tpl.Render(dst, values, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Created) == 0 {
				t.Fatal("nothing rendered")
			}
			for _, f := range res.Created {
				data, _ := os.ReadFile(filepath.Join(dst, f))
				if strings.Contains(string(data), "[[ .") || strings.Contains(f, "[[") || strings.Contains(f, "{{") {
					t.Errorf("%s: unrendered placeholder", f)
				}
			}
		})
	}
}

func TestWorkflow(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	remotes := filepath.Join(tmp, "remotes")
	sh(t, tmp, "git", "init", "-q", "--bare", "-b", "main", filepath.Join(remotes, "lib.git"))
	seed := filepath.Join(tmp, "seed")
	sh(t, tmp, "git", "clone", "-q", filepath.Join(remotes, "lib.git"), seed)
	if err := os.WriteFile(filepath.Join(seed, "README"), []byte("lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh(t, seed, "git", "add", ".")
	sh(t, seed, "git", "commit", "-qm", "init")
	sh(t, seed, "git", "push", "-q", "origin", "main")

	userConfig(t, "remote: "+yamlQuote(filepath.ToSlash(remotes)+"/{name}.git")+"\n")
	project := filepath.Join(tmp, "demo")
	if err := run(t, tmp, "project", "new", project, "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(project, "workspace")
	for _, f := range []string{".wp.yaml", "AGENT.md", "CLAUDE.md", ".claude/settings.json", "deploy/charts", "../private", "../config"} {
		if _, err := os.Stat(filepath.Join(ws, f)); err != nil {
			t.Errorf("init: %v", err)
		}
	}

	if err := run(t, ws, "repo", "add", "code", "lib", "--url", filepath.ToSlash(filepath.Join(remotes, "lib.git"))); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "repo", "add", "chart", "gw", "-y"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "deploy/charts/gw/Chart.yaml")); err != nil {
		t.Fatal(err)
	}

	// An orphan clone is an error until adopted.
	sh(t, ws, "git", "clone", "-q", filepath.ToSlash(filepath.Join(remotes, "lib.git")), "deploy/images/orphan")
	w, err := workspace.LoadAt(ws)
	if err != nil {
		t.Fatal(err)
	}
	reports, err := check.Run(w, check.Options{})
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]check.Level{}
	for _, r := range reports {
		for _, f := range r.Findings {
			codes[r.Path+":"+f.Code] = f.Level
		}
	}
	if codes["deploy/images/orphan:orphan"] != check.Error {
		t.Errorf("orphan not reported: %v", codes)
	}
	if codes["deploy/charts/gw:no-upstream"] != check.Warn {
		t.Errorf("unpushed chart not reported: %v", codes)
	}
	if _, bad := codes["code/lib:missing"]; bad {
		t.Errorf("cloned submodule reported missing")
	}
	if err := run(t, ws, "repo", "adopt"); err != nil {
		t.Fatal(err)
	}

	agent, _ := os.ReadFile(filepath.Join(ws, "AGENT.md"))
	for _, p := range []string{"code/lib", "deploy/charts/gw", "deploy/images/orphan"} {
		if !strings.Contains(string(agent), "`"+p+"`") {
			t.Errorf("AGENT.md does not list %s", p)
		}
	}

	// A missing submodule is cloned back by sync.
	if err := os.RemoveAll(filepath.Join(ws, "code/lib")); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "sync", "--no-pull"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "code/lib/README")); err != nil {
		t.Errorf("sync did not clone the missing submodule: %v", err)
	}
}

func TestDeployTemplateRepeats(t *testing.T) {
	reg := examplesRegistry(t)
	tpl, err := reg.Find("deploy")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"Name": "gw", "Project": "demo", "environments": "qa, prod"}
	if err := tpl.Resolve(values, nil); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if _, err := tpl.Render(dst, values, false); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"envs/qa/env.mk", "envs/qa/values.yaml", "envs/prod/env.mk", "Makefile"} {
		if _, err := os.Stat(filepath.Join(dst, f)); err != nil {
			t.Error(err)
		}
	}
	mk, _ := os.ReadFile(filepath.Join(dst, "envs/qa/env.mk"))
	if !strings.Contains(string(mk), "NAMESPACE    ?= demo-qa") {
		t.Errorf("env.mk: %s", mk)
	}
	if _, err := os.Stat(filepath.Join(dst, "envs/dev")); err == nil {
		t.Error("default environment rendered although overridden")
	}
}

func TestResolveAgent(t *testing.T) {
	t.Setenv("WP_AGENT", "")
	box := &workspace.ContainerConfig{Image: "img", Command: workspace.Command{"/bin/claude"}}
	ucfg := workspace.UserConfig{Agents: map[string]workspace.Agent{
		"codex": {Command: workspace.Command{"codex"}},
		"box":   {Container: box},
	}}
	ucfg.Agent = workspace.Command{"claude-code", "-s"}
	ws := &workspace.Workspace{}
	cases := []struct {
		opts      openOptions
		ws        workspace.Command
		env       string
		want      string
		container bool
	}{
		{openOptions{}, nil, "", "claude-code -s", false},
		{openOptions{}, workspace.Command{"box"}, "", "/bin/claude", true},
		{openOptions{agent: "codex"}, workspace.Command{"box"}, "", "codex", false},
		{openOptions{exec: "bash -l", agent: "box"}, nil, "", "bash -l", true},
		{openOptions{}, nil, "aider --yes", "aider --yes", false},
		{openOptions{}, nil, "box", "/bin/claude", true},
	}
	for _, c := range cases {
		t.Setenv("WP_AGENT", c.env)
		ws.Config.Agent = c.ws
		got, err := resolveAgent(&c.opts, ucfg, ws)
		if err != nil || strings.Join(got.Command, " ") != c.want || (got.Container != nil) != c.container {
			t.Errorf("%+v %v: got %+v %v, want %s", c.opts, c.ws, got, err, c.want)
		}
	}
	t.Setenv("WP_AGENT", "")
	if got, _ := resolveAgent(&openOptions{}, workspace.UserConfig{}, nil); strings.Join(got.Command, " ") != "claude" {
		t.Errorf("default agent = %v", got)
	}
	if _, err := resolveAgent(&openOptions{agent: "nope"}, ucfg, nil); err == nil {
		t.Error("unknown agent accepted")
	}
}

func TestInitRefusesRoot(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	t.Setenv("WP_ROOT", root)
	if err := run(t, root, "project", "new"); err == nil {
		t.Error("wp init without name in the projects root must fail")
	}
	if err := run(t, root, "project", "new", root); err == nil {
		t.Error("wp init <root> must fail")
	}
	if _, err := os.Stat(filepath.Join(root, "workspace")); err == nil {
		t.Error("the root was turned into a project")
	}
}

func TestCommit(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	project := filepath.Join(tmp, "demo")
	if err := run(t, tmp, "project", "new", project, "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(project, "workspace")
	if err := run(t, ws, "repo", "add", "chart", "gw", "-y", "--remote", filepath.ToSlash(filepath.Join(tmp, "gw.git"))); err != nil {
		t.Fatal(err)
	}
	gw := filepath.Join(ws, "deploy/charts/gw")
	if err := os.WriteFile(filepath.Join(gw, "NOTES.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs := filepath.Join(ws, ".commits")
	if err := os.MkdirAll(msgs, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, msg string) {
		if err := os.WriteFile(filepath.Join(msgs, name), []byte(msg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("deploy-charts-gw.txt", "docs: add notes\n")
	write("workspace.txt", "chore: add gw chart\n")

	// From inside the chart, only the chart is committed.
	if err := run(t, gw, "c"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(msgs, "deploy-charts-gw.txt")); !os.IsNotExist(err) {
		t.Error("chart message not removed")
	}
	if _, err := os.Stat(filepath.Join(msgs, "workspace.txt")); err != nil {
		t.Error("workspace message consumed from a submodule")
	}
	if out, _ := exec.Command("git", "-C", gw, "log", "-1", "--format=%s").Output(); strings.TrimSpace(string(out)) != "docs: add notes" {
		t.Errorf("chart commit = %q", out)
	}

	// From the root, the rest: the workspace, with .commits/ ignored.
	if err := run(t, ws, "project", "commit"); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("git", "-C", ws, "show", "--stat", "--format=%s", "HEAD").Output()
	if !strings.HasPrefix(string(out), "chore: add gw chart") || strings.Contains(string(out), ".commits") || !strings.Contains(string(out), "deploy/charts/gw") {
		t.Errorf("workspace commit:\n%s", out)
	}
}

func TestOpenPathAndShellFunction(t *testing.T) {
	isolateGit(t)
	root := t.TempDir()
	t.Setenv("WP_ROOT", root)
	if err := run(t, root, "project", "new", "demo", "-y"); err != nil {
		t.Fatal(err)
	}
	dir, ws, err := resolveProject("demo")
	if err != nil || ws == nil || dir != filepath.Join(root, "demo", "workspace") {
		t.Fatalf("resolveProject = %s %v %v", dir, ws, err)
	}
	if _, _, err := resolveProject("missing"); err == nil {
		t.Error("missing project resolved")
	}
	if _, _, err := resolveProject("../etc"); err == nil {
		t.Error("path traversal accepted")
	}

	// The shell function must cd with `wp o` and pass other commands through.
	if runtime.GOOS == "windows" {
		t.Skip("the bash function is for bash/zsh (Git Bash paths differ)")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	bin := filepath.Join(t.TempDir(), "wp")
	if out, err := exec.Command("go", "build", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	script := `eval "$(wp shell)"; wp o demo --no-check && pwd; wp o missing 2>/dev/null || echo failed; pwd; cd /; wp p open demo --no-check && wp repo path`
	c := exec.Command(bash, "-c", script)
	c.Dir = root
	c.Env = append(os.Environ(), "PATH="+filepath.Dir(bin)+":"+os.Getenv("PATH"))
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ws1 := filepath.Join(root, "demo", "workspace")
	want := ws1 + "\nfailed\n" + ws1 + "\n" + ws1 + "\n"
	if string(out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestMv(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	remote := filepath.Join(tmp, "ci.git")
	sh(t, tmp, "git", "init", "-q", "--bare", "-b", "main", remote)
	seed := filepath.Join(tmp, "seed")
	sh(t, tmp, "git", "clone", "-q", remote, seed)
	if err := os.WriteFile(filepath.Join(seed, "README"), []byte("ci\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh(t, seed, "git", "add", ".")
	sh(t, seed, "git", "commit", "-qm", "init")
	sh(t, seed, "git", "push", "-q", "origin", "main")

	if err := run(t, tmp, "project", "new", filepath.Join(tmp, "demo"), "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(tmp, "demo", "workspace")
	// A repository at the kind path itself, as in old projects.
	if err := os.RemoveAll(filepath.Join(ws, "ci")); err != nil {
		t.Fatal(err)
	}
	sh(t, ws, "git", "submodule", "add", "-q", filepath.ToSlash(remote), "ci")
	sh(t, ws, "git", "add", "-A")
	sh(t, ws, "git", "commit", "-qm", "init")

	if err := run(t, ws, "repo", "mv", "ci", "ci/pipelines"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "ci/pipelines/README")); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "repo", "mv", "pipelines", "code/tools"); err != nil {
		t.Fatal(err)
	}
	w, err := workspace.LoadAt(ws)
	if err != nil {
		t.Fatal(err)
	}
	repos, _ := w.Repos()
	if len(repos) != 1 || repos[0].Path != "code/tools" || repos[0].Kind != "code" || repos[0].Name != "code/tools" {
		t.Fatalf("repos after mv (name follows the path): %+v", repos)
	}
	if got := gitOut(t, filepath.Join(ws, "code/tools"), "log", "-1", "--format=%s"); got != "init" {
		t.Errorf("moved repository broken: %s", got)
	}
	if _, err := os.Stat(filepath.Join(ws, "ci/.gitkeep")); err != nil {
		t.Error("emptied kind directory not kept")
	}
	if err := run(t, ws, "repo", "mv", "tools", "nope"); err == nil {
		t.Error("unknown kind accepted")
	}
	if err := run(t, ws, "repo", "mv", "missing", "code"); err == nil {
		t.Error("unknown repository accepted")
	}
}

func TestAddRefusesRemoteWithoutName(t *testing.T) {
	isolateGit(t)
	userConfig(t, "remote: git@github.com:infrapi/workspace.git\n")
	tmp := t.TempDir()
	if err := run(t, tmp, "project", "new", filepath.Join(tmp, "demo"), "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(tmp, "demo", "workspace")
	err := run(t, ws, "repo", "add", "code", "x", "--empty")
	if err == nil || !strings.Contains(err.Error(), "{name}") {
		t.Fatalf("expected a {name} error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "code/x")); err == nil {
		t.Error("repository created despite the error")
	}
	if err := run(t, ws, "repo", "add", "code", "x", "--empty", "--no-remote"); err != nil {
		t.Errorf("--no-remote must bypass the pattern: %v", err)
	}
}

func TestNoStructureWithoutConfig(t *testing.T) {
	isolateGit(t)
	t.Setenv("WP_CONFIG", filepath.Join(t.TempDir(), "none.yaml"))
	tmp := t.TempDir()
	if err := run(t, tmp, "project", "new", filepath.Join(tmp, "bare"), "-y"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(tmp, "bare"))
	if len(entries) != 1 || entries[0].Name() != "workspace" {
		t.Errorf("project holds more than workspace/: %v", entries)
	}
	ws := filepath.Join(tmp, "bare", "workspace")
	files, _ := os.ReadDir(ws)
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	if strings.Join(names, " ") != ".git .wp.yaml" {
		t.Errorf("workspace holds %v, want only .git and .wp.yaml", names)
	}
	if err := run(t, ws, "repo", "add", "code", "x"); err == nil || !strings.Contains(err.Error(), "no kind defined") {
		t.Errorf("wp add without kinds: %v", err)
	}
	if err := run(t, ws, "project", "check"); err != nil {
		t.Errorf("wp check of an empty workspace: %v", err)
	}
}

func TestRemoteTemplate(t *testing.T) {
	isolateGit(t)
	t.Setenv("WP_CACHE", t.TempDir())
	tmp := t.TempDir()

	// A templates repository with a sub-directory, tagged v1.
	repo := filepath.Join(tmp, "templates")
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("svc/template.yaml", "description: remote svc\nquestions:\n  - {name: port, type: int, default: \"80\"}\n")
	write("svc/README.md.tmpl", "# {{ .Name }} on {{ .port }} v1\n")
	write("README.md", "templates\n")
	sh(t, tmp, "git", "init", "-q", "-b", "main", repo)
	sh(t, repo, "git", "add", ".")
	sh(t, repo, "git", "commit", "-qm", "v1")
	sh(t, repo, "git", "tag", "v1")

	src := "git::" + fileURL(repo) + "//svc?ref=v1"
	main := "git::" + fileURL(repo) + "//svc"
	userConfig(t, "  svc: {path: services, template: \""+src+"\"}\n  latest: {path: latest, template: \""+main+"\"}\n")
	if err := run(t, tmp, "project", "new", filepath.Join(tmp, "demo"), "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(tmp, "demo", "workspace")
	if err := run(t, ws, "repo", "add", "svc", "api", "-y", "--set", "port=8080", "--no-remote"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(ws, "services/api/README.md"))
	if err != nil || string(data) != "# api on 8080 v1\n" {
		t.Fatalf("rendered %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(ws, "services/api/template.yaml")); err == nil {
		t.Error("template.yaml copied")
	}

	// A new commit on main: the cache is kept until --update.
	write("svc/README.md.tmpl", "# {{ .Name }} v2\n")
	sh(t, repo, "git", "commit", "-qam", "v2")
	if err := run(t, ws, "repo", "add", "latest", "a", "-y", "--no-remote"); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "repo", "add", "latest", "b", "-y", "--no-remote"); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "template", "update"); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "repo", "add", "latest", "c", "-y", "--no-remote"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a": "# a v2\n", "c": "# c v2\n"} {
		if data, _ := os.ReadFile(filepath.Join(ws, "latest", name, "README.md")); string(data) != want {
			t.Errorf("latest/%s: %q, want %q", name, data, want)
		}
	}
	// The v1 tag stays v1 after the update.
	if err := run(t, ws, "repo", "add", "svc", "web", "-y", "--no-remote"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(ws, "services/web/README.md")); string(data) != "# web on 80 v1\n" {
		t.Errorf("tagged template changed: %q", data)
	}

	// The whole repository as a template: its .git is never copied.
	whole := "git::" + fileURL(repo)
	if err := run(t, ws, "repo", "add", "svc", "full", "-t", whole, "--no-remote"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"README.md", "svc/README.md", "svc/template.yaml"} {
		if _, err := os.Stat(filepath.Join(ws, "services/full", f)); err != nil {
			t.Error(err)
		}
	}
	// services/full/.git is the new repository, not the template's.
	if out, err := exec.Command("git", "-C", filepath.Join(ws, "services/full"), "log", "--format=%s").Output(); err != nil || strings.TrimSpace(string(out)) != "chore: initial scaffold" {
		t.Errorf("services/full history = %q %v, want only the initial scaffold", out, err)
	}
}

func TestDel(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	remote := filepath.ToSlash(filepath.Join(tmp, "old.git"))
	sh(t, tmp, "git", "init", "-q", "--bare", "-b", "main", remote)
	seed := filepath.Join(tmp, "seed")
	sh(t, tmp, "git", "clone", "-q", remote, seed)
	if err := os.WriteFile(filepath.Join(seed, "README"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh(t, seed, "git", "add", ".")
	sh(t, seed, "git", "commit", "-qm", "init")
	sh(t, seed, "git", "push", "-q", "origin", "main")

	if err := run(t, tmp, "project", "new", filepath.Join(tmp, "demo"), "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(tmp, "demo", "workspace")
	add := func() {
		t.Helper()
		if err := run(t, ws, "repo", "add", "chart", "old", "--url", remote); err != nil {
			t.Fatal(err)
		}
		sh(t, ws, "git", "add", "-A")
		sh(t, ws, "git", "commit", "-qm", "add old")
	}
	add()
	repo := filepath.Join(ws, "deploy/charts/old")

	// Uncommitted work, then an unpushed commit: refused.
	if err := os.WriteFile(filepath.Join(repo, "NEW"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "repo", "del", "old", "-y"); err == nil || !strings.Contains(err.Error(), "untracked") {
		t.Fatalf("untracked work: %v", err)
	}
	sh(t, repo, "git", "add", ".")
	sh(t, repo, "git", "commit", "-qm", "local")
	if err := run(t, ws, "repo", "del", "old", "-y"); err == nil || !strings.Contains(err.Error(), "on no remote") {
		t.Fatalf("unpushed commit: %v", err)
	}
	// -n changes nothing.
	if err := run(t, ws, "repo", "del", "old", "-n", "--force"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatal("dry run deleted the repository")
	}

	// --force deletes everything; the path can be added again.
	if err := os.MkdirAll(filepath.Join(ws, ".commits"), 0o755); err != nil {
		t.Fatal(err)
	}
	msg := filepath.Join(ws, ".commits", "deploy-charts-old.txt")
	if err := os.WriteFile(msg, []byte("feat: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(t, ws, "repo", "del", "deploy/charts/old", "-y", "--force"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{repo, msg, filepath.Join(ws, ".git/modules/deploy/charts/old")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s still exists", p)
		}
	}
	if _, err := os.Stat(filepath.Join(ws, "deploy/charts/.gitkeep")); err != nil {
		t.Error("kind directory not kept")
	}
	if data, _ := os.ReadFile(filepath.Join(ws, ".gitmodules")); strings.Contains(string(data), "old") {
		t.Errorf(".gitmodules still lists it:\n%s", data)
	}
	if agent, _ := os.ReadFile(filepath.Join(ws, "AGENT.md")); strings.Contains(string(agent), "deploy/charts/old") {
		t.Error("AGENT.md still lists it")
	}
	sh(t, ws, "git", "commit", "-qm", "del old")
	add()

	// --keep: unregistered, files kept, reported as an orphan.
	if err := run(t, ws, "repo", "del", "old", "--keep", "-y"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "README")); err != nil {
		t.Error("--keep removed the files")
	}
	w, _ := workspace.LoadAt(ws)
	if repos, _ := w.Repos(); len(repos) != 0 {
		t.Errorf("still registered: %+v", repos)
	}
	reports, _ := check.Run(w, check.Options{})
	orphan := false
	for _, r := range reports {
		for _, f := range r.Findings {
			orphan = orphan || (r.Path == "deploy/charts/old" && f.Code == "orphan")
		}
	}
	if !orphan {
		t.Error("kept repository not reported as an orphan")
	}

	// Without a terminal, -y is required.
	if err := run(t, ws, "repo", "del", "nope"); err == nil {
		t.Error("unknown repository accepted")
	}
}

// seedRemote creates a bare repository with one commit on main.
func seedRemote(t *testing.T, dir, name string) string {
	t.Helper()
	remote := filepath.ToSlash(filepath.Join(dir, name+".git"))
	sh(t, dir, "git", "init", "-q", "--bare", "-b", "main", remote)
	seed := filepath.Join(t.TempDir(), name)
	sh(t, dir, "git", "clone", "-q", remote, seed)
	if err := os.WriteFile(filepath.Join(seed, "README"), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh(t, seed, "git", "add", ".")
	sh(t, seed, "git", "commit", "-qm", "init")
	sh(t, seed, "git", "push", "-q", "origin", "main")
	return remote
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestRename(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	remote := seedRemote(t, tmp, "old")
	if err := run(t, tmp, "project", "new", filepath.Join(tmp, "demo"), "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(tmp, "demo", "workspace")
	if err := run(t, ws, "repo", "add", "code", "old", "--url", remote); err != nil {
		t.Fatal(err)
	}
	sh(t, ws, "git", "add", "-A")
	sh(t, ws, "git", "commit", "-qm", "add old")
	if err := os.MkdirAll(filepath.Join(ws, ".commits"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".commits", "code-old.txt"), []byte("fix: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	newURL := filepath.ToSlash(filepath.Join(tmp, "new.git"))
	if err := run(t, ws, "repo", "rename", "old", "new", "--url", newURL); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(ws, "code/new")
	if got := gitOut(t, ws, "config", "--file", ".gitmodules", "submodule.code/new.path"); got != "code/new" {
		t.Errorf(".gitmodules path = %s", got)
	}
	if got := gitOut(t, ws, "config", "--file", ".gitmodules", "submodule.code/new.url"); got != newURL {
		t.Errorf(".gitmodules url = %s", got)
	}
	if got := gitOut(t, repo, "remote", "get-url", "origin"); got != newURL {
		t.Errorf("origin = %s", got)
	}
	if _, err := os.Stat(filepath.Join(ws, ".git/modules/code/new")); err != nil {
		t.Errorf("modules directory not renamed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, ".git/modules/code/old")); err == nil {
		t.Error("old modules directory left")
	}
	// The repository still works and git sees one clean submodule.
	if got := gitOut(t, repo, "log", "-1", "--format=%s"); got != "init" {
		t.Errorf("log = %s", got)
	}
	if got := gitOut(t, ws, "submodule", "status"); !strings.Contains(got, "code/new") || strings.HasPrefix(got, "-") {
		t.Errorf("submodule status = %s", got)
	}
	if _, err := os.Stat(filepath.Join(ws, ".commits", "code-new.txt")); err != nil {
		t.Error("pending message not renamed")
	}
	if err := run(t, ws, "repo", "rename", "new", "a/b"); err == nil {
		t.Error("a path accepted as a name")
	}
}

func TestGet(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	lib := seedRemote(t, tmp, "lib")

	// Publish a workspace: <tmp>/infrapi/workspace.git with a submodule on main.
	if err := os.MkdirAll(filepath.Join(tmp, "infrapi"), 0o755); err != nil {
		t.Fatal(err)
	}
	wsRemote := filepath.ToSlash(filepath.Join(tmp, "infrapi", "workspace.git"))
	sh(t, tmp, "git", "init", "-q", "--bare", "-b", "main", wsRemote)
	if err := run(t, tmp, "project", "new", filepath.Join(tmp, "src"), "-y", "--origin", wsRemote); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(tmp, "src", "workspace")
	if err := run(t, src, "repo", "add", "code", "lib", "--url", lib); err != nil {
		t.Fatal(err)
	}
	sh(t, src, "git", "config", "--file", ".gitmodules", "submodule.code/lib.branch", "main")
	sh(t, src, "git", "add", "-A")
	sh(t, src, "git", "commit", "-qm", "workspace")
	sh(t, src, "git", "push", "-q", "origin", "main")

	root := filepath.Join(tmp, "projects")
	t.Setenv("WP_ROOT", root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	// .wp.yaml says "src": it wins over the name guessed from the URL.
	if err := run(t, tmp, "project", "get", wsRemote); err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(root, "src", "workspace")
	if got := gitOut(t, filepath.Join(got, "code/lib"), "branch", "--show-current"); got != "main" {
		t.Errorf("submodule branch = %q, want main", got)
	}
	for _, d := range []string{"config", "private", "tests", "trash"} {
		if _, err := os.Stat(filepath.Join(root, "src", d)); err != nil {
			t.Errorf("init dir: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "infrapi")); err == nil {
		t.Error("guessed project directory left behind")
	}
	// An explicit name wins; an existing project is refused.
	if err := run(t, tmp, "project", "get", wsRemote, "mine", "--no-submodules"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "mine", "workspace", ".wp.yaml")); err != nil {
		t.Error(err)
	}
	if err := run(t, tmp, "project", "get", wsRemote, "mine"); err == nil {
		t.Error("existing project overwritten")
	}
}

func TestProjectFromURL(t *testing.T) {
	for url, want := range map[string]string{
		"git@github.com:infrapi/workspace.git":            "infrapi",
		"https://gitlab.example.com/team/ops-workspace":   "ops",
		"ssh://git@host:22/group/sub/platform.git":        "platform",
		"git@gitlab.example.com:a/b/infra_workspace.git/": "infra",
		"/srv/git/demo/workspace.git":                     "demo",
		`D:\git\demo\workspace.git`:                       "demo",
	} {
		if got := projectFromURL(url); got != want {
			t.Errorf("projectFromURL(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestGetWritesManifest(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	// A plain repository, never initialised with wp.
	remote := seedRemote(t, tmp, "legacy-workspace")
	root := filepath.Join(tmp, "projects")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(t, tmp, "--root", root, "project", "get", remote); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(root, "legacy", "workspace")
	data, err := os.ReadFile(filepath.Join(ws, ".wp.yaml"))
	if err != nil || string(data) != "project: legacy\n" {
		t.Fatalf(".wp.yaml = %q %v", data, err)
	}
	if _, err := workspace.Load(filepath.Join(ws, "README")); err != nil {
		t.Errorf("not recognised as a wp workspace: %v", err)
	}
}

func TestProjectFlagStatusCheckAndDel(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	root := filepath.Join(tmp, "projects")
	t.Setenv("WP_ROOT", root)
	lib := seedRemote(t, tmp, "lib")
	if err := run(t, tmp, "project", "new", "demo", "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(root, "demo", "workspace")

	// -p acts on a project from anywhere.
	if err := run(t, tmp, "-p", "demo", "repo", "add", "code", "lib", "--url", lib); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "code/lib/README")); err != nil {
		t.Fatal(err)
	}
	if err := run(t, tmp, "-p", "nope", "st"); err == nil {
		t.Error("unknown project accepted")
	}

	// A missing submodule: status reports and exits 0, check fails.
	sh(t, ws, "git", "add", "-A")
	sh(t, ws, "git", "commit", "-qm", "lib")
	if err := os.RemoveAll(filepath.Join(ws, "code/lib")); err != nil {
		t.Fatal(err)
	}
	if err := run(t, tmp, "-p", "demo", "st"); err != nil {
		t.Errorf("status must exit 0: %v", err)
	}
	if err := run(t, tmp, "-p", "demo", "project", "check", "--no-fetch"); exitCode(err) != 1 {
		t.Errorf("check must exit 1 on errors: %v", err)
	}
	if err := run(t, tmp, "-p", "demo", "sync", "--no-pull"); err != nil {
		t.Fatal(err)
	}

	// project del: refused with pending work, then the workspace only.
	if err := os.WriteFile(filepath.Join(ws, "code/lib/NEW"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(t, tmp, "project", "del", "demo", "-y"); err == nil || !strings.Contains(err.Error(), "code/lib") {
		t.Fatalf("del with untracked work in code/lib: %v", err)
	}
	if err := run(t, tmp, "project", "del", "demo", "-y", "--force"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ws); err == nil {
		t.Error("workspace not deleted")
	}
	if _, err := os.Stat(filepath.Join(root, "demo", "private")); err != nil {
		t.Error("init.dirs must be kept without --all")
	}
	if err := run(t, tmp, "project", "new", "demo", "-y"); err != nil {
		t.Fatal(err)
	}
	if err := run(t, tmp, "-p", "demo", "project", "del", "--all", "-y", "--force"); err != nil { // never committed: --force
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "demo")); err == nil {
		t.Error("project directory left after --all")
	}
}

func TestOpenAgentArgs(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	root := filepath.Join(tmp, "projects")
	t.Setenv("WP_ROOT", root)
	t.Setenv("WP_AGENT", "myagent")
	if err := run(t, tmp, "project", "new", "demo", "-y"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"oa", "demo", "--print", "--", "--continue"},
		{"-p", "demo", "oa", "--print", "--", "--continue"},
		{"project", "agent", "demo", "--print", "--", "--continue"},
	} {
		if err := run(t, tmp, args...); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := run(t, tmp, "oa", "a", "b"); err == nil {
		t.Error("two projects accepted")
	}
}

func TestRootFlag(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	t.Setenv("WP_ROOT", filepath.Join(tmp, "from-env"))
	other := filepath.Join(tmp, "other")
	if err := run(t, tmp, "--root", other, "project", "new", "demo", "-y"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(other, "demo", "workspace", ".wp.yaml")); err != nil {
		t.Fatalf("--root ignored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "from-env", "demo")); err == nil {
		t.Error("$WP_ROOT used despite --root")
	}
	if err := run(t, tmp, "--root", other, "-p", "demo", "st"); err != nil {
		t.Errorf("-p with --root: %v", err)
	}
	if err := run(t, tmp, "-p", "demo", "st"); err == nil {
		t.Error("project found outside --root/$WP_ROOT")
	}
}

func TestProjectNameRequired(t *testing.T) {
	isolateGit(t)
	tmp := t.TempDir()
	root := filepath.Join(tmp, "projects")
	t.Setenv("WP_ROOT", root)
	if err := run(t, tmp, "project", "new", "demo", "-y"); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(root, "demo", "workspace")
	if names := projectNames(); len(names) != 1 || names[0] != "demo" {
		t.Fatalf("projectNames = %v", names)
	}
	// Without the name, the project disappears from the CLI.
	if err := os.WriteFile(filepath.Join(ws, ".wp.yaml"), []byte("branch: main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if names := projectNames(); len(names) != 0 {
		t.Errorf("unnamed project listed: %v", names)
	}
	if err := run(t, tmp, "-p", "demo", "st"); err == nil || !strings.Contains(err.Error(), "project: demo") {
		t.Errorf("-p on an unnamed project: %v", err)
	}
	w, err := workspace.LoadAt(ws)
	if err != nil {
		t.Fatal(err)
	}
	reports, _ := check.Run(w, check.Options{})
	found := false
	for _, f := range reports[0].Findings {
		found = found || f.Code == "project"
	}
	if !found {
		t.Error("check does not report the missing project name")
	}
}
