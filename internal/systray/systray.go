//go:build !headless
// +build !headless

package systray

import (
	"fmt"
	"os/exec"

	"github.com/getlantern/systray"
)

type SystrayMsg struct {
	Type EventType
	Data interface{}
}

var (
	mPauseResume *systray.MenuItem
	mSkip        *systray.MenuItem
	mReset       *systray.MenuItem
	mShowUI      *systray.MenuItem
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

				setTimerTitle(msg.CachedFocused, timeLeft, title, false)
			case BackPageMessage:
				systray.SetTitle("Fora")
			case TickTimerMessage:
				setTimerTitle(msg.Focused, msg.TimeLeft, msg.Title, msg.Paused || msg.Held)
				updatePauseResumeText(msg.Paused)
			case ScreenChangeMessage:
				updateMenuItemsState(msg.OnTimerScreen)
			}
		}
	}()

	systray.Run(func() {
		onReady(tc)
	}, nil)
}

func showUI() {
	exec.Command("osascript",
		"-e", "tell application \"Terminal\" to set index of (first window whose name contains \"Fora\") to 1",
		"-e", "tell application \"Terminal\" to activate").Run()
}

func setTimerTitle(focused bool, timeLeft string, title string, paused bool) {
	if len(title) > titleMaxLength {
		title = title[:titleMaxLength] + "..."
	}
	if title == "" && !focused {
		title = "Break"
	}

	var displayTitle string
	if title == "" {
		if paused {
			displayTitle = fmt.Sprintf("%s (paused)", timeLeft)
		} else {
			displayTitle = timeLeft
		}
	} else {
		if paused {
			displayTitle = fmt.Sprintf("%s %s (paused)", title, timeLeft)
		} else {
			displayTitle = fmt.Sprintf("%s %s", title, timeLeft)
		}
	}

	systray.SetTitle(displayTitle)
}

func updatePauseResumeText(paused bool) {
	if mPauseResume != nil {
		if paused {
			mPauseResume.SetTitle("Resume")
			mPauseResume.SetTooltip("Resume")
		} else {
			mPauseResume.SetTitle("Pause")
			mPauseResume.SetTooltip("Pause")
		}
	}
}

func updateMenuItemsState(onTimerScreen bool) {
	if mPauseResume != nil {
		if onTimerScreen {
			mPauseResume.Enable()
		} else {
			mPauseResume.Disable()
			// Reset to "Pause" text when leaving timer screen
			mPauseResume.SetTitle("Pause")
			mPauseResume.SetTooltip("Pause")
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

		systray.SetTitle("Fora")
		mPauseResume = systray.AddMenuItem("Pause", "Pause")
		mSkip = systray.AddMenuItem("Skip", "Skip")
		mReset = systray.AddMenuItem("Reset", "Reset")
		systray.AddSeparator()
		mShowUI = systray.AddMenuItem("Show UI", "Show UI")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Quit", "Quit")

		// Initially disable timer-related menu items since app doesn't start on timer screen
		updateMenuItemsState(false)

		systray.AddSeparator()

		for {
			select {
			case <-mPauseResume.ClickedCh:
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
			case <-mShowUI.ClickedCh:
				showUI()
			}
		}
	}()
}
