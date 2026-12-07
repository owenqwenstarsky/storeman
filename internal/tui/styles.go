// Package tui implements Storeman's interactive terminal interface.
package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/owenqwenstarsky/storeman/internal/safety"
)

// ANSI palette colors follow the user's terminal theme, so the UI reads
// well on both light and dark backgrounds.
var (
	cAccent  = lipgloss.Color("6")
	cGreen   = lipgloss.Color("2")
	cYellow  = lipgloss.Color("3")
	cBlue    = lipgloss.Color("4")
	cRed     = lipgloss.Color("1")
	cMagenta = lipgloss.Color("5")

	sTitle   = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sBold    = lipgloss.NewStyle().Bold(true)
	sDim     = lipgloss.NewStyle().Faint(true)
	sAccent  = lipgloss.NewStyle().Foreground(cAccent)
	sErr     = lipgloss.NewStyle().Foreground(cRed)
	sOK      = lipgloss.NewStyle().Foreground(cGreen)
	sWarn    = lipgloss.NewStyle().Foreground(cYellow)
	sHeader  = lipgloss.NewStyle().Bold(true).Foreground(cMagenta)
	sKey     = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	sBox     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(0, 1)
	sWarnBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cYellow).Padding(0, 1)
)

func riskStyle(r safety.Risk) lipgloss.Style {
	switch r {
	case safety.Safe:
		return lipgloss.NewStyle().Foreground(cGreen)
	case safety.Caution:
		return lipgloss.NewStyle().Foreground(cYellow)
	default:
		return lipgloss.NewStyle().Foreground(cBlue)
	}
}

func riskLabel(r safety.Risk) string {
	return riskStyle(r).Render(pad(r.String(), 7))
}

// pad right-pads s with spaces to n cells (truncating if longer).
func pad(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

// padLeft left-pads s to n cells.
func padLeft(s string, n int) string {
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return strings.Repeat(" ", n-w) + s
}

// helpLine renders "key desc" pairs.
func helpLine(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, sKey.Render(pairs[i])+" "+sDim.Render(pairs[i+1]))
	}
	return strings.Join(parts, sDim.Render("  ·  "))
}

// bar renders a proportional bar of width w.
func bar(frac float64, w int) string {
	if w <= 0 {
		return ""
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	full := int(frac*float64(w) + 0.5)
	return sAccent.Render(strings.Repeat("█", full)) + sDim.Render(strings.Repeat("░", w-full))
}

func checkbox(on bool) string {
	if on {
		return sAccent.Render("[x]")
	}
	return sDim.Render("[ ]")
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
