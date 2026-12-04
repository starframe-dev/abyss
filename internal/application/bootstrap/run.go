// Package bootstrap composes the terminal browser into the running application.
package bootstrap

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/starframe-dev/abyss/internal/features/browser"
)

func RunTUI() error {
	model := browser.New()
	program := tea.NewProgram(&model, tea.WithAltScreen())
	_, err := program.Run()
	return err
}
