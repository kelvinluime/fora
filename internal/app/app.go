//go:build !headless
// +build !headless

package app

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/session"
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
		teaProgram := tea.NewProgram(tui.RootScreen, tea.WithAltScreen(), tea.WithMouseCellMotion())

		session.Default.Wire(teaProgram, tuiToSystrayChan)
		session.Default.Hydrate()
		go session.Default.RunTicker()

		go func() {
			for msg := range systrayToTuiChan {
				// Tray pause/skip/reset act on the global session
				// directly, but only while the timer screen is actually
				// showing — the tray disables these items off-screen,
				// but a click already in flight when the item disables
				// isn't guaranteed to be dropped, so re-check here too.
				switch msg.Data.(type) {
				case systray.PauseTimerMessage:
					if session.Default.Snapshot().OnTimerScreen {
						session.Default.Toggle()
					}
				case systray.ResetTimerMessage:
					if session.Default.Snapshot().OnTimerScreen {
						session.Default.Reset()
					}
				case systray.SkipTimerMessage:
					if session.Default.Snapshot().OnTimerScreen {
						session.Default.Skip()
					}
				default:
					teaProgram.Send(msg)
				}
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
