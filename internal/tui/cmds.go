package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// apiTimeout bounds a single API call made from the UI.
const apiTimeout = 20 * time.Second

// apiCtx returns a context with the standard UI timeout.
func apiCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), apiTimeout)
}

// uploadCtx returns a longer-lived context for artifact uploads.
func uploadCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Minute)
}

// errText renders an error for the status line, unwrapping API errors nicely.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// tick returns a command that emits msg after d.
func tickCmd(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}
