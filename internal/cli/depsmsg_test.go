package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ahmet2mir/wp/internal/deps"
)

var testMods = []moduleChanges{
	{Eco: "Go", Module: ".", Changes: []deps.Dependency{
		{Path: "go", From: "1.22", To: "1.24", Directive: true},
		{Path: "golang.org/x/text", From: "v0.3.8", To: "v0.45.0"},
		{Path: "golang.org/x/sys", From: "v0.1.0", To: "v0.30.0", Indirect: true},
		{Path: "golang.org/x/mod", From: "v0.1.0", To: "v0.20.0", Indirect: true},
	}},
	{Eco: "Go", Module: "tools", Changes: []deps.Dependency{
		{Path: "golang.org/x/tools", From: "v0.20.0", To: "v0.30.0"},
	}},
}

func TestDepsMessage(t *testing.T) {
	got := depsMessage(testMods, true, true)
	want := `chore(deps): update Go dependencies

Keep the dependencies current to pick up bug and security fixes, patch
releases only; builds and tests pass.

- go directive 1.22 -> 1.24;
- golang.org/x/text v0.3.8 -> v0.45.0;
- tools: golang.org/x/tools v0.20.0 -> v0.30.0;
- 2 indirect dependencies updated.
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMergeDepsMessage(t *testing.T) {
	one := []moduleChanges{{Eco: "Go", Module: ".", Changes: []deps.Dependency{{Path: "a", From: "v1", To: "v2"}}}}
	cases := map[string]struct{ existing, want string }{
		"bullets": {
			"feat: add x\n\nWhy.\n\n- add x;\n- document it\n  in the README.\n",
			"feat: add x\n\nWhy.\n\n- add x;\n- document it\n  in the README;\n- a v1 -> v2.\n",
		},
		"no bullets": {
			"fix: y\n\nBecause.\n",
			"fix: y\n\nBecause.\n\n- a v1 -> v2.\n",
		},
		"footer": {
			"feat!: z\n\nWhy.\n\n- rename z.\n\nBREAKING CHANGE: z renamed.\n",
			"feat!: z\n\nWhy.\n\n- rename z;\n- a v1 -> v2.\n\nBREAKING CHANGE: z renamed.\n",
		},
	}
	for name, c := range cases {
		if got := mergeDepsMessage(c.existing, one); got != c.want {
			t.Errorf("%s: got:\n%q\nwant:\n%q", name, got, c.want)
		}
	}
}

func TestWriteDepsMessage(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".commits", "code-x.txt")
	if state, err := writeDepsMessage(file, testMods, false, false); err != nil || state != "created" {
		t.Fatalf("%s %v", state, err)
	}
	if state, err := writeDepsMessage(file, testMods[1:], false, false); err != nil || state != "updated" {
		t.Fatalf("%s %v", state, err)
	}
	data, _ := os.ReadFile(file)
	want := `chore(deps): update Go dependencies

Keep the dependencies current to pick up bug and security fixes.

- go directive 1.22 -> 1.24;
- golang.org/x/text v0.3.8 -> v0.45.0;
- tools: golang.org/x/tools v0.20.0 -> v0.30.0;
- 2 indirect dependencies updated;
- tools: golang.org/x/tools v0.20.0 -> v0.30.0.
`
	if string(data) != want {
		t.Errorf("got:\n%s", data)
	}
}
