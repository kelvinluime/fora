//go:build headless
// +build headless

package app

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/main_menu"
	"github.com/kelvinluime/fora/internal/tui/root"
)

// Run starts the application in headless mode (without systray).
func Run() {
	tui.RootScreen = root.NewRootScreen(main_menu.NewMainMenuScreen(), nil)
	teaProgram := tea.NewProgram(tui.RootScreen, tea.WithAltScreen(), tea.WithMouseCellMotion())

	session.Default.Wire(teaProgram, nil)
	session.Default.Hydrate()
	go session.Default.RunTicker()

	if _, err := teaProgram.Run(); err != nil {
		fmt.Println("Error running program:", err)
		os.Exit(1)
	}
}
