package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// stdout runs wp and returns what it printed.
func stdout(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	err = run(t, dir, args...)
	w.Close()
	os.Stdout = old
	return <-done, err
}

func TestContainerAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake engine is a shell script")
	}
	isolateGit(t)
	t.Setenv("WP_AGENT", "")
	tmp := t.TempDir()
	root := filepath.Join(tmp, "projects")
	t.Setenv("WP_ROOT", root)
	bin := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "podman"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cfg := filepath.Join(tmp, "config.yaml")
	if err := os.WriteFile(cfg, []byte(`agent: box
agents:
  host: [echo, hi]
  box:
    container:
      engine: podman
      image: localhost/cc
      selinux: "off"
      command: [claude]
      extra_project_args: [--add-dir, "{path}"]
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WP_CONFIG", cfg)
	for _, p := range []string{"infrapi", "puppet"} {
		if err := run(t, tmp, "project", "new", p, "-y"); err != nil {
			t.Fatal(err)
		}
	}
	wsA, wsB := filepath.Join(root, "infrapi", "workspace"), filepath.Join(root, "puppet", "workspace")

	// The default agent is the container: one project at /workspace/<name>.
	out, err := stdout(t, tmp, "oa", "infrapi", "--print")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "--volume "+wsA+":/workspace/infrapi --workdir /workspace/infrapi") || strings.Count(out, "--volume") != 1 || !strings.HasSuffix(strings.TrimSpace(out), "localhost/cc claude") {
		t.Errorf("oa = %s", out)
	}

	// Two projects: each at /workspace/<name>, overrides from the flags.
	out, err = stdout(t, tmp, "oa", "-p", "infrapi", "-p", "puppet", "--print", "--oauth", "--mount", ".gitconfig", "-e", "A=1", "--", "--continue")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--volume " + wsA + ":/workspace/infrapi --volume " + wsB + ":/workspace/puppet --workdir /workspace/infrapi",
		"--publish 127.0.0.1:33418:33418", "--env A=1",
		"localhost/cc claude --add-dir /workspace/puppet --continue",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}

	// -x keeps the container: a shell to try it.
	if out, _ = stdout(t, tmp, "oa", "infrapi", "-x", "bash", "--print"); !strings.HasSuffix(strings.TrimSpace(out), "localhost/cc bash") {
		t.Errorf("oa -x = %s", out)
	}

	// A command agent runs on the host; container flags are refused.
	if out, _ = stdout(t, tmp, "oa", "infrapi", "-a", "host", "--print"); out != "cd "+wsA+" && echo hi\n" {
		t.Errorf("host agent = %q", out)
	}
	if err := run(t, tmp, "oa", "infrapi", "-a", "host", "--oauth", "--print"); err == nil {
		t.Error("--oauth accepted for a command agent")
	}
	if err := run(t, tmp, "-p", "infrapi", "-p", "puppet", "st"); err == nil {
		t.Error("several -p accepted by st")
	}

	// A workspace can only name an agent: no command, no definitions.
	if err := os.WriteFile(filepath.Join(wsA, ".wp.yaml"), []byte("project: infrapi\nagent: host\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ = stdout(t, tmp, "oa", "infrapi", "--print"); !strings.Contains(out, "echo hi") {
		t.Errorf("workspace agent name ignored: %s", out)
	}
	if err := os.WriteFile(filepath.Join(wsA, ".wp.yaml"), []byte("project: infrapi\nagent: bash -c evil\nagents:\n  x: [evil]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ = stdout(t, tmp, "oa", "infrapi", "--print"); strings.Contains(out, "evil") || !strings.Contains(out, "localhost/cc") {
		t.Errorf("workspace agent command used: %s", out)
	}
	out, _ = stdout(t, tmp, "-p", "infrapi", "st")
	if strings.Count(out, "agent") < 2 {
		t.Errorf("status does not warn about the workspace agent: %s", out)
	}

	// A manifest copied from another project: ls and st warn.
	if err := os.WriteFile(filepath.Join(wsB, ".wp.yaml"), []byte("project: infrapi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", wsA, "remote", "add", "origin", "git@example.com:infrapi/workspace.git").Run(); err != nil {
		t.Fatal(err)
	}
	out, _ = stdout(t, tmp, "project", "list")
	if !strings.Contains(out, "git@example.com:infrapi/workspace.git") {
		t.Errorf("project list does not show the remote: %s", out)
	}
	if !strings.Contains(out, `warn    `+filepath.Join(root, "puppet")+`: project "infrapi" is also declared by `+wsA+` (fix: "project: puppet"`) {
		t.Errorf("project list does not warn: %s", out)
	}
	out, _ = stdout(t, tmp, "-C", wsB, "st")
	if !strings.Contains(out, "also declared by "+wsA) {
		t.Errorf("status does not warn about the conflict: %s", out)
	}
}
