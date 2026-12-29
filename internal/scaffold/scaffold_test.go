package scaffold

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

type fakeAsker map[string]string

func (f fakeAsker) Ask(q Question, def string) (string, error) { return f[q.Name], nil }

func TestRenderAndResolve(t *testing.T) {
	fsys := fstest.MapFS{
		"template.yaml": {Data: []byte(`
description: test
delims: ["[[", "]]"]
questions:
  - name: port
    type: int
    default: "80"
  - name: tls
    type: bool
  - name: host
    default: "[[ .Name ]].example.com"
    when: "[[ .tls ]]"
  - name: flavour
    type: choice
    choices: [small, large]
    default: small
`)},
		"[[ .Name ]].conf.tmpl":                 {Data: []byte("listen [[ .port ]]\nhost [[ .host ]]\nhelm {{ .Values.x }}\n")},
		"[[ if .tls ]]tls.conf[[ end ]].tmpl":   {Data: []byte("tls on\n")},
		"raw/keep.yaml":                         {Data: []byte("raw [[ .Name ]] {{ x }}\n")},
		"bin/run":                               {Data: []byte("#!/bin/sh\n")},
		"[[ snake .Name ]]/[[ .flavour ]].tmpl": {Data: []byte("[[ upper .flavour ]]")},
	}
	tpl, err := Load("t", "test", fsys)
	if err != nil {
		t.Fatal(err)
	}

	values := map[string]any{"Name": "my-app", "tls": "yes"}
	if err := tpl.Resolve(values, fakeAsker{"port": "8443", "flavour": "2"}); err != nil {
		t.Fatal(err)
	}
	if values["port"] != 8443 || values["tls"] != true || values["host"] != "my-app.example.com" || values["flavour"] != "large" {
		t.Fatalf("unexpected values: %#v", values)
	}

	dst := t.TempDir()
	res, err := tpl.Render(dst, values, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Created) != 5 {
		t.Fatalf("created %v", res.Created)
	}
	assertFile(t, filepath.Join(dst, "my-app.conf"), "listen 8443\nhost my-app.example.com\nhelm {{ .Values.x }}\n")
	assertFile(t, filepath.Join(dst, "tls.conf"), "tls on\n")
	assertFile(t, filepath.Join(dst, "raw/keep.yaml"), "raw [[ .Name ]] {{ x }}\n")
	assertFile(t, filepath.Join(dst, "my_app/large"), "LARGE")
	if info, _ := os.Stat(filepath.Join(dst, "bin/run")); runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		t.Error("bin/run should be executable")
	}

	// Second render keeps existing files; tls disabled skips tls.conf.
	values["tls"] = false
	res, err = tpl.Render(t.TempDir(), values, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Created {
		if strings.Contains(f, "tls") {
			t.Errorf("conditional file rendered: %s", f)
		}
	}
	res, err = tpl.Render(dst, values, false)
	if err != nil || len(res.Created) != 0 || len(res.Skipped) == 0 {
		t.Fatalf("existing files must be kept: %+v %v", res, err)
	}
}

func TestResolveValidation(t *testing.T) {
	tpl, err := Load("t", "test", fstest.MapFS{"template.yaml": {Data: []byte(`
questions:
  - {name: n, type: int}
  - {name: r, required: true}
`)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := tpl.Resolve(map[string]any{"n": "abc"}, nil); err == nil {
		t.Error("invalid preset int accepted")
	}
	if err := tpl.Resolve(map[string]any{"n": "1"}, nil); err == nil {
		t.Error("missing required answer accepted")
	}
	if err := tpl.Resolve(map[string]any{"n": "1", "r": "x"}, nil); err != nil {
		t.Error(err)
	}
}

func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		"myApp-name_v2":  "my_app_name_v2",
		"Gateway":        "gateway",
		"infrapi puppet": "infrapi_puppet",
	} {
		if got := strings.Join(words(in), "_"); got != want {
			t.Errorf("words(%q) = %q, want %q", in, got, want)
		}
	}
	if got := camel("my-app-name"); got != "myAppName" {
		t.Errorf("camel = %q", got)
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
}
