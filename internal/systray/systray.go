package systray

import (
	"fmt"
	"strconv"

	"github.com/getlantern/systray"
)

type SystrayMsg struct {
	Type EventType
	Data interface{}
}

var (
	mPauseUnpause *systray.MenuItem
	mSkip         *systray.MenuItem
	mReset        *systray.MenuItem
)

const titleMaxLength = 37

func Run(fc <-chan SystrayMsg, tc chan<- SystrayMsg) {
	go func() {
		for msg := range fc {
			switch msg := msg.Data.(type) {
			case SelectTaskMessage:
				title := msg.Title
				if len(title) > titleMaxLength {
					title = msg.Title[:titleMaxLength] + "..."
				}

				var timeLeft string
				if msg.CachedDuration > 0 {
					minutes := msg.CachedDuration / 60
					seconds := msg.CachedDuration % 60
					timeLeft = fmt.Sprintf("%02d:%02d", minutes, seconds)
				} else {
					timeLeft = "25:00"
				}

				setTimerTitle(msg.CachedFocused, timeLeft, title)
			case BackPageMessage:
				systray.SetTitle("Focora")
			case TickTimerMessage:
				focused, err := strconv.ParseBool(msg.Title)
				if err != nil {
					focused = true
				}
				setTimerTitle(focused, msg.TimeLeft, msg.Title)
				updatePauseUnpauseText(msg.Paused)
			case ScreenChangeMessage:
				updateMenuItemsState(msg.OnTimerScreen)
			}
		}
	}()

	systray.Run(func() {
		onReady(tc)
	}, nil)
}

func setTimerTitle(focused bool, timeLeft string, title string) {
	if len(title) > titleMaxLength {
		title = title[:titleMaxLength] + "..."
	}

	if focused {
		systray.SetTitle(fmt.Sprintf("%s %s", title, timeLeft))
	}
	systray.SetTitle(fmt.Sprintf("%s %s", title, timeLeft))
}

func updatePauseUnpauseText(paused bool) {
	if mPauseUnpause != nil {
		if paused {
			mPauseUnpause.SetTitle("Unpause")
			mPauseUnpause.SetTooltip("Unpause")
		} else {
			mPauseUnpause.SetTitle("Pause")
			mPauseUnpause.SetTooltip("Pause")
		}
	}
}

func updateMenuItemsState(onTimerScreen bool) {
	if mPauseUnpause != nil {
		if onTimerScreen {
			mPauseUnpause.Enable()
		} else {
			mPauseUnpause.Disable()
			// Reset to "Pause" text when leaving timer screen
			mPauseUnpause.SetTitle("Pause")
			mPauseUnpause.SetTooltip("Pause")
		}
	}
	if mSkip != nil {
		if onTimerScreen {
			mSkip.Enable()
		} else {
			mSkip.Disable()
		}
	}
	if mReset != nil {
		if onTimerScreen {
			mReset.Enable()
		} else {
			mReset.Disable()
		}
	}
}

func Quit() {
	systray.Quit()
}

func onReady(tc chan<- SystrayMsg) {
	// systray.SetTemplateIcon(icon.Data, icon.Data)
	go func() {
		systray.SetTitle("Focora")

		mPauseUnpause = systray.AddMenuItem("Pause", "Pause")
		mSkip = systray.AddMenuItem("Skip", "Skip")
		mReset = systray.AddMenuItem("Reset", "Reset")
		mQuit := systray.AddMenuItem("Quit", "Quit")

		// Initially disable timer-related menu items since app doesn't start on timer screen
		updateMenuItemsState(false)

		systray.AddSeparator()

		for {
			select {
			case <-mPauseUnpause.ClickedCh:
				tc <- SystrayMsg{
					Data: PauseTimerMessage{},
				}
			case <-mSkip.ClickedCh:
				tc <- SystrayMsg{
					Data: SkipTimerMessage{},
				}
			case <-mReset.ClickedCh:
				tc <- SystrayMsg{
					Data: ResetTimerMessage{},
				}
			case <-mQuit.ClickedCh:
				tc <- SystrayMsg{
					Data: QuitMessage{},
				}
			}
		}
	}()
}
