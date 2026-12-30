// Package ui renders wp's terminal output with charmbracelet: lipgloss
// styles, rounded tables and action badges, huh forms and spinners. Outside
// a terminal (pipes, CI) or with NO_COLOR / --no-color everything degrades
// to plain text: no colours, no borders, no animation, no prompt.
package ui

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/muesli/termenv"

	// Must be initialised before bubbletea, see its doc.
	"github.com/ahmet2mir/wp/internal/termbg"
)

var (
	// Interactive is true when stdout is a terminal: tables get borders and
	// spinners run.
	Interactive = isTerminal(os.Stdout)
	color       = Interactive && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
)

func init() { apply() }

// DisableColor turns colours off (--no-color).
func DisableColor() {
	color = false
	apply()
}

func apply() {
	if !color {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
	lipgloss.SetHasDarkBackground(termbg.Dark())
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Palette, adapted to light and dark terminals.
var (
	cRed    = lipgloss.AdaptiveColor{Light: "#C0392B", Dark: "#FF6B6B"}
	cGreen  = lipgloss.AdaptiveColor{Light: "#1E8449", Dark: "#5FD787"}
	cYellow = lipgloss.AdaptiveColor{Light: "#B7950B", Dark: "#F4D03F"}
	cBlue   = lipgloss.AdaptiveColor{Light: "#2471A3", Dark: "#5DADE2"}
	cPurple = lipgloss.AdaptiveColor{Light: "#7D3C98", Dark: "#BB8FCE"}
	cDim    = lipgloss.AdaptiveColor{Light: "#7F8C8D", Dark: "#808080"}
)

func render(st lipgloss.Style, s string) string {
	if !color {
		return s
	}
	return st.Render(s)
}

// Text styles.
func Red(s string) string    { return render(lipgloss.NewStyle().Foreground(cRed), s) }
func Green(s string) string  { return render(lipgloss.NewStyle().Foreground(cGreen), s) }
func Yellow(s string) string { return render(lipgloss.NewStyle().Foreground(cYellow), s) }
func Blue(s string) string   { return render(lipgloss.NewStyle().Foreground(cBlue), s) }
func Dim(s string) string    { return render(lipgloss.NewStyle().Foreground(cDim), s) }
func Bold(s string) string   { return render(lipgloss.NewStyle().Bold(true), s) }

// badgeColors maps an action verb to its colour; unknown verbs are blue.
var badgeColors = map[string]lipgloss.AdaptiveColor{
	"create": cGreen, "add": cGreen, "adopt": cGreen, "init": cGreen,
	"update": cGreen, "updated": cGreen, "remote": cGreen, "message": cGreen,
	"name": cGreen, "ok": cGreen, "cached": cGreen, "pull": cBlue,
	"clone": cBlue, "move": cBlue, "rename": cBlue, "new": cBlue,
	"get": cBlue, "delete": cRed, "error": cRed, "fail": cRed,
	"warn": cYellow, "skip": cYellow, "todo": cYellow, "note": cDim,
	"next": cPurple, "exists": cDim, "would": cDim,
}

// badgeWidth fits the longest usual verb ("message", "updated").
const badgeWidth = 7

// Badge renders an action verb as a fixed-width coloured label, so that
// the lines of every command align: "create  path".
func Badge(verb string) string {
	label := fmt.Sprintf("%-*s", badgeWidth, verb)
	c, ok := badgeColors[strings.Fields(verb + " x")[0]]
	if !ok {
		c = cBlue
	}
	return render(lipgloss.NewStyle().Foreground(c).Bold(true), label)
}

// Action prints an indented action line: "  create  deploy/charts/gw".
func Action(verb, format string, args ...any) {
	fmt.Printf("  %s %s\n", Badge(verb), fmt.Sprintf(format, args...))
}

// Table renders rows under headers: a rounded table in a terminal, aligned
// plain columns otherwise. Cells may hold styled text.
func Table(headers []string, rows [][]string) string {
	if !Interactive || !color {
		return plainTable(headers, rows)
	}
	border := lipgloss.NewStyle().Foreground(cDim)
	header := lipgloss.NewStyle().Bold(true).Foreground(cPurple).Padding(0, 1)
	cell := lipgloss.NewStyle().Padding(0, 1)
	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(border).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			if row == table.HeaderRow {
				return header
			}
			return cell
		})
	return t.Render()
}

// PrintTable prints Table followed by a newline.
func PrintTable(headers []string, rows [][]string) {
	fmt.Println(Table(headers, rows))
}

func plainTable(headers []string, rows [][]string) string {
	all := append([][]string{headers}, rows...)
	var widths []int
	for _, row := range all {
		for i, c := range row {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			if l := lipgloss.Width(c); l > widths[i] {
				widths[i] = l
			}
		}
	}
	var b strings.Builder
	for _, row := range all {
		var line strings.Builder
		for i, c := range row {
			line.WriteString(c)
			if i < len(row)-1 {
				line.WriteString(strings.Repeat(" ", widths[i]-lipgloss.Width(c)+2))
			}
		}
		b.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
