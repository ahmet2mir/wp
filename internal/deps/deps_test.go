package deps

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestGoManifests(t *testing.T) {
	repo := t.TempDir()
	for _, d := range []string{".", "tools", "vendor/x", "testdata/m", ".hidden", "nested"} {
		if err := os.MkdirAll(filepath.Join(repo, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, d, "go.mod"), []byte("module x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(repo, "nested", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := (Go{}).Manifests(repo), []string{".", "tools"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Manifests = %v, want %v", got, want)
	}
}

func TestDiff(t *testing.T) {
	before := map[string]Dependency{"a": {Path: "a", From: "v1.0.0"}, "b": {Path: "b", From: "v1.0.0", Indirect: true}, "c": {Path: "c", From: "v0.1.0"}}
	after := map[string]Dependency{"a": {Path: "a", From: "v1.1.0"}, "b": {Path: "b", From: "v1.0.0", Indirect: true}, "d": {Path: "d", From: "v2.0.0", Indirect: true}}
	got := Diff(before, after)
	want := []Dependency{
		{Path: "a", From: "v1.0.0", To: "v1.1.0"},
		{Path: "c", From: "v0.1.0"},
		{Path: "d", To: "v2.0.0", Indirect: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Diff = %+v", got)
	}
}
