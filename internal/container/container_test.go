package container

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/ahmet2mir/wp/internal/workspace"
)

func host(selinux bool, existing ...string) Host {
	return Host{
		OS: "linux", User: "ana", UID: 1000, GID: 1001, Home: "/home/ana", TZ: "Europe/Paris", SELinux: selinux,
		Getenv: func(k string) (string, bool) {
			v, ok := map[string]string{"TERM": "xterm", "HTTPS_PROXY": "http://p:3128"}[k]
			return v, ok
		},
		Exists: func(p string) bool {
			for _, e := range existing {
				if e == p {
					return true
				}
			}
			return false
		},
	}
}

func TestRunMinimal(t *testing.T) {
	posix(t)
	cfg := workspace.ContainerConfig{Image: "localhost/cc:latest"}
	p, err := Run(cfg, "podman", host(false), Options{Projects: []Project{{"infrapi", "/p/infrapi/workspace"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"podman", "run", "--rm", "-i", "--userns=keep-id",
		"--volume", "/p/infrapi/workspace:/workspace/infrapi", "--workdir", "/workspace",
		"--env", "TERM=xterm", "--env", "WP_PROJECT=infrapi", "--env", "WP_PROJECTS=infrapi",
		"--env", "WP_WORKSPACE=/workspace/infrapi", "--env", "WP_WORKSPACES=/workspace/infrapi",
		"localhost/cc:latest"}
	if !reflect.DeepEqual(p.Argv, want) {
		t.Errorf("argv =\n%q\nwant\n%q", p.Argv, want)
	}
	if len(p.Mounted) != 0 {
		t.Errorf("mounted by default: %v", p.Mounted)
	}
}

func TestRunFull(t *testing.T) {
	posix(t)
	cfg := workspace.ContainerConfig{
		Image:            "img",
		Hostname:         "claude-dev",
		Mounts:           []string{".gitconfig", ".bashrc:.bashrc.host", "~/.claude-containers:.claude:rw", "/etc/hosts", "missing"},
		Env:              map[string]string{"CLAUDE_CONFIG_DIR": "{home}/.claude"},
		PassEnv:          []string{"HTTPS_PROXY", "NO_PROXY"},
		Wrapper:          workspace.Command{"/bin/bash", "-c", `exec "$@"`, "bash"},
		ExtraProjectArgs: []string{"--add-dir", "{path}"},
		Args:             []string{"--network=host"},
	}
	h := host(true, "/home/ana/.gitconfig", "/home/ana/.bashrc", "/etc/hosts")
	p, err := Run(cfg, "docker", h, Options{
		Projects:  []Project{{"a", "/p/a/workspace"}, {"b", "/p/b/workspace"}},
		Agent:     []string{"{home}/.local/bin/claude", "--continue"},
		OAuthPort: 33418, Interactive: true, Name: "wp-a-b-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(p.Argv, " ")
	for _, want := range []string{
		"docker run --rm -i -t --name wp-a-b-1 --hostname claude-dev --user 1000:1001 --env HOME=/home/ana",
		"--volume /p/a/workspace:/workspace/a:z --volume /p/b/workspace:/workspace/b:z --workdir /workspace --volume",
		"--volume /home/ana/.gitconfig:/home/ana/.gitconfig:ro,z",
		"--volume /home/ana/.bashrc:/home/ana/.bashrc.host:ro,z",
		"--volume /home/ana/.claude-containers:/home/ana/.claude:z",
		"--volume /etc/hosts:/etc/hosts:ro,z",
		"--publish 127.0.0.1:33418:33418",
		"--env CLAUDE_CONFIG_DIR=/home/ana/.claude --env HTTPS_PROXY=http://p:3128 --env OAUTH_CALLBACK_PORT=33418 --env TERM=xterm",
		"--env WP_WORKSPACES=/workspace/a /workspace/b",
		`--network=host img /bin/bash -c exec "$@" bash /home/ana/.local/bin/claude --add-dir /workspace/b --continue`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if !reflect.DeepEqual(p.Skipped, []string{"/home/ana/missing"}) || !reflect.DeepEqual(p.Mkdirs, []string{"/home/ana/.claude-containers"}) {
		t.Errorf("skipped %v, mkdirs %v", p.Skipped, p.Mkdirs)
	}
	if strings.Contains(got, "NO_PROXY") {
		t.Error("unset host variable passed")
	}
}

func TestRunShellAndErrors(t *testing.T) {
	posix(t)
	cfg := workspace.ContainerConfig{Image: "img", User: "image", Workdir: "/src"}
	p, err := Run(cfg, "podman", host(false), Options{Projects: []Project{{"a", "/p/a/workspace"}}, Agent: []string{"/bin/bash"}})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(p.Argv, " ")
	if strings.Contains(got, "keep-id") || !strings.Contains(got, "--volume /p/a/workspace:/src/a --workdir /src --env") || !strings.HasSuffix(got, "img /bin/bash") {
		t.Errorf("argv = %s", got)
	}
	if _, err := Run(workspace.ContainerConfig{}, "podman", host(false), Options{Projects: []Project{{"a", "/x"}}}); err == nil {
		t.Error("no image accepted")
	}
	cfg = workspace.ContainerConfig{Image: "img", Mounts: []string{"/etc:/workspace/a/etc"}}
	if _, err := Run(cfg, "podman", host(false, "/etc"), Options{Projects: []Project{{"a", "/x"}}}); err == nil {
		t.Error("mount over the workspace accepted")
	}
	if _, err := Run(workspace.ContainerConfig{Image: "i"}, "podman", host(false), Options{Projects: []Project{{"a", "/x"}, {"a", "/x"}}}); err == nil {
		t.Error("duplicate project accepted")
	}
}

func TestParseMount(t *testing.T) {
	posix(t)
	for spec, want := range map[string]Mount{
		".gitconfig":           {"/h/.gitconfig", "/c/.gitconfig", false},
		"~/.config/git":        {"/h/.config/git", "/c/.config/git", false},
		".bashrc:.bashrc.host": {"/h/.bashrc", "/c/.bashrc.host", false},
		"/opt/x:rw":            {"/opt/x", "/opt/x", true},
		"/h/a:~/b:ro":          {"/h/a", "/c/b", false},
		"/h/a":                 {"/h/a", "/c/a", false},
		"xy:/abs:rw":           {"/h/xy", "/abs", true},
	} {
		got, err := ParseMount(spec, "/h", "/c")
		if err != nil || got != want {
			t.Errorf("%s: %+v %v, want %+v", spec, got, err, want)
		}
	}
	for _, bad := range []string{"", "a:b:c:d", ":ro"} {
		if _, err := ParseMount(bad, "/h", "/c"); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// posix skips the tests written with POSIX host paths on Windows.
func posix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX host paths")
	}
}
