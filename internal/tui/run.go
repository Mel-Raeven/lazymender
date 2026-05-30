package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/scarydemon/lazymender/internal/config"
	"github.com/scarydemon/lazymender/internal/mender"
)

// Run starts the lazymender TUI and blocks until the user quits.
func Run(cfg *config.Config) error {
	client := mender.New(cfg.ServerURL, cfg.PAT)
	model := New(cfg, client)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
