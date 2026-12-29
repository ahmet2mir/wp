// Package scaffold renders project templates with text/template.
//
// A template is a directory:
//
//	<name>/
//	  template.yaml        description, delimiters and questions
//	  any/file             copied verbatim
//	  any/file.tmpl        rendered, written without the .tmpl suffix
//
// Every path is rendered too, so "{{ .Name }}.go.tmpl" becomes "foo.go", and
// a path rendering to an empty segment is skipped (conditional files:
// "{{ if .ingress }}ingress.yaml{{ end }}"). Only .tmpl files have their
// content rendered, which keeps Helm, GitLab CI or Jinja files intact; pick
// other delimiters in template.yaml when a .tmpl file must also contain
// "{{ }}" (Helm templates use delims: ["[[", "]]"]).
//
// A "repeat" rule renders a sub-directory once per item of a list question:
//
//	repeat:
//	  - dir: "envs/{{ .env }}"   # source directory, named with the variable
//	    over: environments       # list question
//	    as: env                  # variable holding the current item
package scaffold

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

// ManifestFile is the template descriptor.
const ManifestFile = "template.yaml"

// Question is asked before rendering; its answer is available as .<name>.
type Question struct {
	Name   string `yaml:"name"`
	Prompt string `yaml:"prompt"`
	Help   string `yaml:"help,omitempty"`
	// Type is string (default), bool, int, choice or list (comma separated).
	Type string `yaml:"type,omitempty"`
	// Default is rendered as a template with the values known so far.
	Default  string   `yaml:"default,omitempty"`
	Choices  []string `yaml:"choices,omitempty"`
	Required bool     `yaml:"required,omitempty"`
	// When is a template; the question is skipped unless it renders "true".
	When string `yaml:"when,omitempty"`
}

// Repeat renders the files below Dir once per item of the list Over.
type Repeat struct {
	Dir  string `yaml:"dir"`
	Over string `yaml:"over"`
	As   string `yaml:"as"`
}

// Manifest is the content of template.yaml.
type Manifest struct {
	Description string     `yaml:"description"`
	Delims      []string   `yaml:"delims,omitempty"`
	Questions   []Question `yaml:"questions,omitempty"`
	Repeat      []Repeat   `yaml:"repeat,omitempty"`
}

// Template is a loaded template.
type Template struct {
	Name     string
	Origin   string // where it was found: workspace, user, builtin, or a path
	FS       fs.FS  // rooted at the template directory
	Manifest Manifest
}

// Load reads the template rooted at fsys.
func Load(name, origin string, fsys fs.FS) (*Template, error) {
	t := &Template{Name: name, Origin: origin, FS: fsys}
	data, err := fs.ReadFile(fsys, ManifestFile)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(data, &t.Manifest); err != nil {
			return nil, fmt.Errorf("template %s: %s: %w", name, ManifestFile, err)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	if d := t.Manifest.Delims; len(d) != 0 && (len(d) != 2 || d[0] == "" || d[1] == "") {
		return nil, fmt.Errorf("template %s: delims must be two non-empty strings", name)
	}
	for i, q := range t.Manifest.Questions {
		if q.Name == "" {
			return nil, fmt.Errorf("template %s: question %d has no name", name, i+1)
		}
		if q.Type == "choice" && len(q.Choices) == 0 {
			return nil, fmt.Errorf("template %s: question %s is a choice without choices", name, q.Name)
		}
	}
	for i, r := range t.Manifest.Repeat {
		if r.Dir == "" || r.Over == "" || r.As == "" {
			return nil, fmt.Errorf("template %s: repeat %d needs dir, over and as", name, i+1)
		}
		t.Manifest.Repeat[i].Dir = strings.TrimSuffix(path.Clean(r.Dir), "/")
	}
	return t, nil
}

func (t *Template) newTemplate(name string) *template.Template {
	tpl := template.New(name).Funcs(Funcs()).Option("missingkey=zero")
	if d := t.Manifest.Delims; len(d) == 2 {
		tpl = tpl.Delims(d[0], d[1])
	}
	return tpl
}

func (t *Template) execute(name, text string, values map[string]any) (string, error) {
	tpl, err := t.newTemplate(name).Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, values); err != nil {
		return "", err
	}
	return strings.ReplaceAll(buf.String(), "<no value>", ""), nil
}

// Asker asks one question and returns the raw answer ("" keeps the default).
type Asker interface {
	Ask(q Question, def string) (string, error)
}

// Resolve fills values with the answer of every question. Answers already in
// values (from --set) are validated and not asked again.
func (t *Template) Resolve(values map[string]any, asker Asker) error {
	for _, q := range t.Manifest.Questions {
		if q.When != "" {
			ok, err := t.execute(q.Name+".when", q.When, values)
			if err != nil {
				return fmt.Errorf("question %s: when: %w", q.Name, err)
			}
			if strings.TrimSpace(ok) != "true" {
				continue
			}
		}
		def, err := t.execute(q.Name+".default", q.Default, values)
		if err != nil {
			return fmt.Errorf("question %s: default: %w", q.Name, err)
		}
		raw, preset := values[q.Name].(string)
		if !preset {
			switch v := values[q.Name].(type) {
			case nil:
			case []string:
				raw, preset = strings.Join(v, ","), true
			default:
				raw, preset = fmt.Sprint(v), true
			}
		}
		for {
			if !preset && asker != nil {
				if raw, err = asker.Ask(q, def); err != nil {
					return err
				}
			}
			if raw == "" {
				raw = def
			}
			v, verr := convert(q, raw)
			if verr == nil {
				values[q.Name] = v
				break
			}
			if preset || asker == nil {
				return fmt.Errorf("question %s: %w", q.Name, verr)
			}
			fmt.Fprintf(os.Stderr, "  %v\n", verr)
			raw = ""
		}
	}
	return nil
}

func convert(q Question, raw string) (any, error) {
	raw = strings.TrimSpace(raw)
	switch q.Type {
	case "bool":
		switch strings.ToLower(raw) {
		case "y", "yes", "true", "1", "o", "oui":
			return true, nil
		case "n", "no", "false", "0", "non", "":
			return false, nil
		}
		return nil, fmt.Errorf("%q is not a yes/no answer", raw)
	case "int":
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("%q is not an integer", raw)
		}
		return n, nil
	case "choice":
		for i, c := range q.Choices {
			if raw == c || raw == strconv.Itoa(i+1) {
				return c, nil
			}
		}
		return nil, fmt.Errorf("%q is not one of %s", raw, strings.Join(q.Choices, ", "))
	case "list":
		var items []string
		for _, it := range strings.Split(raw, ",") {
			if it = strings.TrimSpace(it); it != "" {
				items = append(items, it)
			}
		}
		if len(items) == 0 && q.Required {
			return nil, fmt.Errorf("at least one item is required")
		}
		return items, nil
	case "", "string":
		if raw == "" && q.Required {
			return nil, fmt.Errorf("an answer is required")
		}
		return raw, nil
	}
	return nil, fmt.Errorf("unknown question type %q", q.Type)
}

// Result lists what Render did, with paths relative to the destination.
type Result struct {
	Created []string
	Skipped []string // already existing, kept
}

// Render writes the template into dst. Existing files are kept unless
// overwrite is set.
func (t *Template) Render(dst string, values map[string]any, overwrite bool) (*Result, error) {
	res := &Result{}
	var files []string
	err := fs.WalkDir(t.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir // a template fetched as a git repository
		}
		if !d.IsDir() && p != ManifestFile {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	for _, src := range files {
		if r := t.repeatOf(src); r != nil {
			items, ok := values[r.Over].([]string)
			if !ok {
				return nil, fmt.Errorf("%s: repeat over %q: not a list question", src, r.Over)
			}
			for _, item := range items {
				scoped := make(map[string]any, len(values)+1)
				for k, v := range values {
					scoped[k] = v
				}
				scoped[r.As] = item
				if err := t.renderFile(src, dst, scoped, overwrite, res); err != nil {
					return nil, err
				}
			}
			continue
		}
		if err := t.renderFile(src, dst, values, overwrite, res); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// repeatOf returns the repeat rule whose directory holds src.
func (t *Template) repeatOf(src string) *Repeat {
	for i, r := range t.Manifest.Repeat {
		if strings.HasPrefix(src, r.Dir+"/") {
			return &t.Manifest.Repeat[i]
		}
	}
	return nil
}

func (t *Template) renderFile(src, dst string, values map[string]any, overwrite bool, res *Result) error {
	rel, err := t.execute(src+".path", src, values)
	if err != nil {
		return fmt.Errorf("%s: path: %w", src, err)
	}
	if skipPath(rel) {
		return nil
	}
	render := strings.HasSuffix(rel, ".tmpl")
	rel = strings.TrimSuffix(rel, ".tmpl")
	target := filepath.Join(dst, filepath.FromSlash(rel))
	if _, err := os.Lstat(target); err == nil && !overwrite {
		res.Skipped = append(res.Skipped, rel)
		return nil
	}
	content, err := fs.ReadFile(t.FS, src)
	if err != nil {
		return err
	}
	if render {
		out, err := t.execute(src, string(content), values)
		if err != nil {
			return fmt.Errorf("%s: %w", src, err)
		}
		content = []byte(out)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, content, t.mode(src)); err != nil {
		return err
	}
	res.Created = append(res.Created, rel)
	return nil
}

// skipPath reports whether a rendered path has an empty segment.
func skipPath(rel string) bool {
	if strings.TrimSpace(rel) == "" {
		return true
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.TrimSpace(seg) == "" || seg == ".tmpl" {
			return true
		}
	}
	return false
}

// mode keeps the executable bit of files on disk; embedded files have no
// mode, so scripts are recognised by location or extension.
func (t *Template) mode(src string) os.FileMode {
	if info, err := fs.Stat(t.FS, src); err == nil && info.Mode()&0o111 != 0 {
		return 0o755
	}
	if strings.HasPrefix(src, "bin/") || path.Ext(strings.TrimSuffix(src, ".tmpl")) == ".sh" {
		return 0o755
	}
	return 0o644
}
