package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ahmet2mir/wp/assets"
	"github.com/ahmet2mir/wp/internal/workspace"
)

// The examples/ directory is documentation: keep it loadable.

func TestExampleConfigs(t *testing.T) {
	t.Setenv("WP_CONFIG", "../../examples/config.yaml")
	user, err := workspace.LoadUser()
	if err != nil {
		t.Fatal(err)
	}
	if len(user.Agents) == 0 || user.Remote == "" || len(user.Kinds) < 9 {
		t.Errorf("examples/config.yaml looks incomplete: %+v", user)
	}
	if a, ok := user.Agents[user.Agent[0]]; !ok || a.Container == nil || len(a.Container.Mounts) == 0 || len(a.Container.ExtraProjectArgs) != 0 {
		t.Errorf("examples/config.yaml: the default agent %v must be a container with mounts and no extra_project_args", user.Agent)
	}

	ws := t.TempDir()
	data, err := os.ReadFile("../../examples/workspace/.wp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, workspace.ManifestName), data, 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := workspace.LoadAt(ws)
	if err != nil {
		t.Fatal(err)
	}
	c := w.Config
	if c.Project != "infrapi" || c.Branch != "develop" || c.Agent[0] != "opus" || w.IgnoredAgent != "" {
		t.Errorf("overrides not applied: %+v", c.Settings)
	}
	if c.Kinds["chart"].Template != "infrapi-chart" || c.Kinds["gateway"].Path != "code/gateways" || c.Kinds["terraform"].Path == "" {
		t.Errorf("kinds not merged: %+v", c.Kinds)
	}
	if got := w.RemoteFor("image", "base"); got != "git@gitlab.example.com:images/base.git" {
		t.Errorf("kind remote of the user config = %s", got)
	}
	if got := w.RemoteFor("code", "api"); got != "git@gitlab.example.com:infra/infrapi/api.git" {
		t.Errorf("workspace remote = %s", got)
	}
	if !w.Ignored("extras/foo") || !w.Ignored("code/vendor-fork") {
		t.Error("ignores not merged")
	}

	// The default user config written by `wp config init` must load too.
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, assets.UserConfig, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WP_CONFIG", p)
	// The default user config written by `wp config init` is comments only.
	def, err := workspace.LoadUser()
	if err != nil {
		t.Errorf("assets/config.yaml: %v", err)
	}
	if len(def.Kinds) != 0 || def.Init.Template != "" || len(def.Init.Dirs) != 0 || def.Remote != "" {
		t.Errorf("assets/config.yaml must define no structure: %+v", def)
	}
	if user.Init.Template != "workspace" || len(user.Init.Dirs) != 4 || user.AgentFile != "AGENT.md" || user.CommitsDir != ".commits" {
		t.Errorf("examples/config.yaml init/agent_file/commits_dir: %+v", user)
	}
}

func TestExampleTemplate(t *testing.T) {
	reg := examplesRegistry(t)
	tpl, err := reg.Find("terraform")
	if err != nil {
		t.Fatal(err)
	}
	render := func(sets map[string]any) string {
		t.Helper()
		values := map[string]any{"Name": "network", "Project": "infrapi"}
		for k, v := range sets {
			values[k] = v
		}
		if err := tpl.Resolve(values, nil); err != nil {
			t.Fatal(err)
		}
		dst := t.TempDir()
		if _, err := tpl.Render(dst, values, false); err != nil {
			t.Fatal(err)
		}
		return dst
	}
	read := func(dir, f string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	dst := render(nil)
	for _, f := range []string{"backend.tf", "envs/dev/backend.hcl", "envs/prod/terraform.tfvars", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(dst, f)); err != nil {
			t.Error(err)
		}
	}
	if s := read(dst, "versions.tf"); !strings.Contains(s, `"hashicorp/vsphere"`) || !strings.Contains(s, `"~> 2.10"`) {
		t.Errorf("versions.tf:\n%s", s)
	}
	if s := read(dst, "envs/prod/terraform.tfvars"); !strings.Contains(s, "replicas    = 2") {
		t.Errorf("prod tfvars:\n%s", s)
	}
	if s := read(dst, "variables.tf"); !strings.Contains(s, `["dev", "staging", "prod"]`) {
		t.Errorf("variables.tf:\n%s", s)
	}

	dst = render(map[string]any{"provider": "2", "remote_state": "no", "environments": "qa"})
	if _, err := os.Stat(filepath.Join(dst, "backend.tf")); err == nil {
		t.Error("backend.tf rendered without remote state")
	}
	if _, err := os.Stat(filepath.Join(dst, "envs/qa/backend.hcl")); err == nil {
		t.Error("backend.hcl rendered without remote state")
	}
	if s := read(dst, "versions.tf"); !strings.Contains(s, `"hashicorp/aws"`) || !strings.Contains(s, `"~> 5.0"`) {
		t.Errorf("aws versions.tf:\n%s", s)
	}
}
