// Package termbg sets the terminal background (dark or light) before any
// charmbracelet package queries it.
//
// bubbletea's init calls lipgloss.HasDarkBackground, which sends an OSC 11
// query and waits up to 5 seconds for terminals that never answer. Go
// initialises packages in import path order (Go 1.21+), so this package
// (github.com/ahmet2mir/...) runs before github.com/charmbracelet/bubbletea
// and makes the value explicit: no query, no delay.
package termbg

import (
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func init() {
	lipgloss.SetHasDarkBackground(Dark())
}

// Dark reports whether the background is dark: from COLORFGBG ("15;0")
// when set, dark otherwise (the common case).
func Dark() bool {
	fgbg := os.Getenv("COLORFGBG")
	if i := strings.LastIndex(fgbg, ";"); i >= 0 {
		if bg, err := strconv.Atoi(fgbg[i+1:]); err == nil {
			return bg < 7 || bg == 8
		}
	}
	return true
}
