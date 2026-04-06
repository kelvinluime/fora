//go:build !headless
// +build !headless

package app

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/main_menu"
	"github.com/kelvinluime/fora/internal/tui/root"
)

// Run starts the application.
func Run() {
	systrayToTuiChan := make(chan systray.SystrayMsg)
	// Buffered channel to prevent blocking on slow connections (e.g. emulators)
	tuiToSystrayChan := make(chan systray.SystrayMsg, 10)

	go func() {
		tui.RootScreen = root.NewRootScreen(main_menu.NewMainMenuScreen(), tuiToSystrayChan)
		teaProgram := tea.NewProgram(tui.RootScreen, tea.WithAltScreen())

		go func() {
			for msg := range systrayToTuiChan {
				teaProgram.Send(msg)
			}
		}()

		if _, err := teaProgram.Run(); err != nil {
			fmt.Println("Error running program:", err)
			os.Exit(1)
		}

		systray.Quit()
	}()

	systray.Run(tuiToSystrayChan, systrayToTuiChan)
}
