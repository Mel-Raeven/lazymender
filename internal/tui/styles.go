package tui

import (
	"github.com/charmbracelet/lipgloss"
)

// Theme-aware palette: ANSI 16-color codes so the colors follow the user's
// terminal color scheme, wrapped in AdaptiveColor so they also stay readable
// on light vs. dark backgrounds (auto-detected by lipgloss at runtime).
//
// ANSI codes: 1 red, 2 green, 3 yellow, 4 blue, 7 white, 8 bright black (grey),
// and 9-15 are the "bright" variants. The terminal theme decides the actual hue.
var (
	colorAccent = lipgloss.AdaptiveColor{Light: "4", Dark: "12"} // blue
	colorOK     = lipgloss.AdaptiveColor{Light: "2", Dark: "10"} // green
	colorWarn   = lipgloss.AdaptiveColor{Light: "3", Dark: "11"} // yellow/amber
	colorErr    = lipgloss.AdaptiveColor{Light: "1", Dark: "9"}  // red
	colorMuted  = lipgloss.AdaptiveColor{Light: "8", Dark: "8"}  // grey
	colorBorder = lipgloss.AdaptiveColor{Light: "7", Dark: "8"}  // dim border
	colorText   = lipgloss.AdaptiveColor{Light: "0", Dark: "7"}  // primary text
	colorInk    = lipgloss.AdaptiveColor{Light: "0", Dark: "0"}  // text on colored bg
)

var (
	// Inline text styles.
	errStyle  = lipgloss.NewStyle().Foreground(colorErr).Bold(true)
	okStyle   = lipgloss.NewStyle().Foreground(colorOK).Bold(true)
	warnStyle = lipgloss.NewStyle().Foreground(colorWarn)
	muted     = lipgloss.NewStyle().Foreground(colorMuted)
	text      = lipgloss.NewStyle().Foreground(colorText)
	accent    = lipgloss.NewStyle().Foreground(colorAccent)
	bold      = lipgloss.NewStyle().Bold(true).Foreground(colorText)

	// Brand badge in the header.
	brandStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorInk).
			Background(colorAccent).
			Padding(0, 1)

	// Header tabs.
	tabActiveStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAccent)

	tabInactiveStyle = lipgloss.NewStyle().
				Foreground(colorMuted)

	statusBarStyle = lipgloss.NewStyle().Foreground(colorMuted)

	sectionStyle = lipgloss.NewStyle().Bold(true).Foreground(colorAccent)

	helpBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorAccent).
			Padding(1, 3)
)

// statusColor returns a style appropriate for a Mender status string.
func statusColor(status string) lipgloss.Style {
	switch status {
	case "accepted", "success", "finished", "already-installed":
		return okStyle
	case "pending", "inprogress", "downloading", "installing", "rebooting", "noartifact":
		return warnStyle
	case "rejected", "failure", "aborted", "decommissioned":
		return errStyle
	default:
		return muted
	}
}

// statusDot returns a colored bullet for a status string.
func statusDot(status string) string {
	return statusColor(status).Render("●")
}

// statusBadge renders a small colored label for a status string.
func statusBadge(status string) string {
	if status == "" {
		return ""
	}
	st := statusColor(status)
	return st.Render("[" + status + "]")
}
