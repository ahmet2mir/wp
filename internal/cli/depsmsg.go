package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ahmet2mir/wp/internal/deps"
)

// moduleChanges are the dependency changes of one project of a repository.
type moduleChanges struct {
	Eco     string // ecosystem title (Go)
	Module  string // directory relative to the repository, "." for the root
	Changes []deps.Dependency
}

// depsBullets renders the "- " lines of a dependency update, without the
// final punctuation: direct changes (prefixed by their module when it is
// not the root), then one line counting indirect changes.
func depsBullets(mods []moduleChanges) []string {
	var lines []string
	indirect := 0
	for _, m := range mods {
		prefix := ""
		if m.Module != "." {
			prefix = m.Module + ": "
		}
		for _, c := range m.Changes {
			if c.Indirect {
				indirect++
				continue
			}
			lines = append(lines, prefix+c.String())
		}
	}
	switch {
	case indirect == 1:
		lines = append(lines, "1 indirect dependency updated")
	case indirect > 1:
		lines = append(lines, fmt.Sprintf("%d indirect dependencies updated", indirect))
	}
	return lines
}

// depsMessage renders a complete commit message (AGENT.md format).
func depsMessage(mods []moduleChanges, patch, tested bool) string {
	ecos := map[string]bool{}
	for _, m := range mods {
		ecos[m.Eco] = true
	}
	subject := "chore(deps): update dependencies"
	if len(ecos) == 1 {
		for e := range ecos {
			subject = "chore(deps): update " + e + " dependencies"
		}
	}
	why := "Keep the dependencies current to pick up bug and security fixes"
	if patch {
		why += ", patch releases only"
	}
	if tested {
		why += "; builds and tests pass"
	}
	var b strings.Builder
	b.WriteString(subject + "\n\n")
	b.WriteString(wrap(why+".", 72, "") + "\n\n")
	b.WriteString(bulletList(depsBullets(mods)))
	return b.String()
}

// bulletList renders lines as "- " bullets ending with ";", the last with ".".
func bulletList(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		end := ";"
		if i == len(lines)-1 {
			end = "."
		}
		b.WriteString(wrap("- "+l+end, 72, "  ") + "\n")
	}
	return b.String()
}

// mergeDepsMessage appends the dependency bullets to a pending message:
// before a BREAKING CHANGE footer when there is one, turning the "." of the
// previous last bullet into ";".
func mergeDepsMessage(existing string, mods []moduleChanges) string {
	lines := strings.Split(strings.TrimRight(existing, "\n"), "\n")
	footer := len(lines)
	for i, l := range lines {
		if strings.HasPrefix(l, "BREAKING CHANGE:") || strings.HasPrefix(l, "BREAKING-CHANGE:") {
			footer = i
			break
		}
	}
	body, tail := lines[:footer], lines[footer:]
	for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
		body = body[:len(body)-1]
	}

	// Is the last paragraph a bullet list?
	inBullets := false
	for i := len(body) - 1; i >= 0 && strings.TrimSpace(body[i]) != ""; i-- {
		if strings.HasPrefix(body[i], "- ") {
			inBullets = true
			break
		}
	}
	if inBullets {
		last := len(body) - 1
		body[last] = strings.TrimSuffix(strings.TrimSuffix(body[last], "."), ";") + ";"
	}

	var b strings.Builder
	b.WriteString(strings.Join(body, "\n") + "\n")
	if !inBullets {
		b.WriteString("\n")
	}
	b.WriteString(bulletList(depsBullets(mods)))
	if len(tail) > 0 {
		b.WriteString("\n" + strings.Join(tail, "\n") + "\n")
	}
	return b.String()
}

// writeDepsMessage creates or extends the pending message of a repository.
// It returns "created" or "updated".
func writeDepsMessage(file string, mods []moduleChanges, patch, tested bool) (string, error) {
	sort.SliceStable(mods, func(i, j int) bool { return mods[i].Module == "." && mods[j].Module != "." })
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	existing, err := os.ReadFile(file)
	switch {
	case os.IsNotExist(err):
		return "created", os.WriteFile(file, []byte(depsMessage(mods, patch, tested)), 0o644)
	case err != nil:
		return "", err
	case strings.TrimSpace(string(existing)) == "":
		return "created", os.WriteFile(file, []byte(depsMessage(mods, patch, tested)), 0o644)
	}
	return "updated", os.WriteFile(file, []byte(mergeDepsMessage(string(existing), mods)), 0o644)
}

// wrap breaks s at spaces so that lines fit in width; continuation lines
// start with indent.
func wrap(s string, width int, indent string) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if len(cur)+1+len(w) > width {
			lines = append(lines, cur)
			cur = indent + w
			continue
		}
		cur += " " + w
	}
	return strings.Join(append(lines, cur), "\n")
}
