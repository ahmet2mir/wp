package cli

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/ahmet2mir/wp/internal/ui"
)

// Colour helpers, rendered by lipgloss (plain text outside a terminal).
func red(s string) string    { return ui.Red(s) }
func green(s string) string  { return ui.Green(s) }
func yellow(s string) string { return ui.Yellow(s) }
func blue(s string) string   { return ui.Blue(s) }
func dim(s string) string    { return ui.Dim(s) }
func bold(s string) string   { return ui.Bold(s) }

// badge is a fixed-width coloured action label ("create", "warn"...).
func badge(verb string) string { return ui.Badge(verb) }

// table collects rows; the first row added is the header. It prints a
// rounded lipgloss table in a terminal, aligned columns otherwise.
type table struct {
	headers []string
	rows    [][]string
}

func (t *table) add(cells ...string) {
	if t.headers == nil {
		for _, c := range cells {
			t.headers = append(t.headers, ansi.Strip(c))
		}
		return
	}
	t.rows = append(t.rows, cells)
}

func (t *table) print() { ui.PrintTable(t.headers, t.rows) }
