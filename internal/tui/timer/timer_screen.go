package timer

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/timer"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/focora/internal/config"
	"github.com/kelvinluime/focora/internal/systray"
	"github.com/kelvinluime/focora/internal/tui"
	"github.com/kelvinluime/focora/internal/tui/common"
)

type timerScreenModel struct {
	currentBoardTitle           string
	currentCardId               string
	currentCardTitle            string
	completedFocusSessionsToday int
	help                        help.Model
	keymap                      map[string]key.Binding
	focusProgress               progress.Model
	breakProgress               progress.Model
	timer                       timer.Model
	paused                      bool
	focused                     bool
	focusDuration               time.Duration
	breakDuration               time.Duration
	passed                      time.Duration
	width                       int
	height                      int
}

func NewTimerScreen(currentBoardTitle string, currentCardId, currentCardTitle string) timerScreenModel {
	var (
		fp = progress.New(progress.WithDefaultGradient())
		bp = progress.New(progress.WithGradient("#56E0A3", "#6FF8EE"))
	)

	fp.ShowPercentage = false
	bp.ShowPercentage = false

	focusDurationMinutes, _ := config.GetFocusTimerDuration()
	breakDurationMinutes, _ := config.GetBreakTimerDuration()
	cachedDuration, focused, _ := config.GetCachedTimerState()

	var (
		focusDuration   = time.Duration(focusDurationMinutes) * time.Minute
		breakDuration   = time.Duration(breakDurationMinutes) * time.Minute
		initialDuration time.Duration
		passed          time.Duration
	)

	if cachedDuration > 0 &&
		((focused && cachedDuration <= focusDurationMinutes*60) ||
			(!focused && cachedDuration <= breakDurationMinutes*60)) {
		initialDuration = time.Duration(cachedDuration) * time.Second
		if focused {
			passed = focusDuration - time.Duration(cachedDuration)*time.Second
		} else {
			passed = breakDuration - time.Duration(cachedDuration)*time.Second
		}
	} else {
		initialDuration = focusDuration
		passed = 0
	}

	return timerScreenModel{
		keymap: common.TimerKeymap(),
		help:              help.New(),
		focusProgress:     fp,
		breakProgress:     bp,
		currentBoardTitle: currentBoardTitle,
		currentCardId:     currentCardId,
		currentCardTitle:  currentCardTitle,
		timer:             timer.New(initialDuration),
		paused:            false,
		focused:           focused,
		focusDuration:     focusDuration,
		breakDuration:     breakDuration,
		passed:            passed,
	}
}

func (m timerScreenModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		tea.WindowSize(),
		tea.SetWindowTitle("Focora"),
		getCurrentBoardTitle(),
		getCompletedFocusSessionsToday(),
		m.timer.Start(),
	}

	return tea.Batch(cmds...)
}

func (m timerScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		case systray.PauseTimerMessage:
			// Systray pause/unpause button toggles state like TUI
			m.timer = timer.New(m.timer.Timeout)
			if m.paused {
				m.paused = false
				// Update systray menu text immediately
				var title string
				if m.focused {
					title = m.currentCardTitle
				} else {
					title = "Break"
				}
				tui.RootScreen.PublishMessage(systray.SystrayMsg{
					Data: systray.TickTimerMessage{
						TimeLeft: durationToMMSS(m.timer.Timeout),
						Title:    title,
						Paused:   m.paused,
					},
				})
				return m, m.timer.Start()
			} else {
				m.paused = true
				// Update systray menu text immediately
				var title string
				if m.focused {
					title = m.currentCardTitle
				} else {
					title = "Break"
				}
				tui.RootScreen.PublishMessage(systray.SystrayMsg{
					Data: systray.TickTimerMessage{
						TimeLeft: durationToMMSS(m.timer.Timeout),
						Title:    title,
						Paused:   m.paused,
					},
				})
				return m, m.timer.Stop()
			}
		case systray.ResetTimerMessage:
			return resetTimer(m)
		case systray.SkipTimerMessage:
			return skipToNextCycle(m)
		}
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, m.keymap["back"]):
			// Cache the current duration before leaving
			remainingSeconds := int(m.timer.Timeout.Seconds())
			config.SetCachedTimerState(remainingSeconds, m.focused)

			tui.RootScreen.PublishMessage(systray.SystrayMsg{
				Data: systray.BackPageMessage{},
			})

			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.keymap["quit"]):
			remainingSeconds := int(m.timer.Timeout.Seconds())
			config.SetCachedTimerState(remainingSeconds, m.focused)
			return m, tea.Quit

		case key.Matches(msg, m.keymap["pauseUnpause"]):
			// Avoid two asynchronous timers running at the same time thus causing the timer to run twice as fast.
			m.timer = timer.New(m.timer.Timeout)

			if m.paused {
				m.paused = false
				// Update systray menu text immediately
				var title string
				if m.focused {
					title = m.currentCardTitle
				} else {
					title = "Break"
				}
				tui.RootScreen.PublishMessage(systray.SystrayMsg{
					Data: systray.TickTimerMessage{
						TimeLeft: durationToMMSS(m.timer.Timeout),
						Title:    title,
						Paused:   m.paused,
					},
				})
				return m, tea.Batch(m.timer.Start())
			} else {
				m.paused = true
				// Update systray menu text immediately
				var title string
				if m.focused {
					title = m.currentCardTitle
				} else {
					title = "Break"
				}
				tui.RootScreen.PublishMessage(systray.SystrayMsg{
					Data: systray.TickTimerMessage{
						TimeLeft: durationToMMSS(m.timer.Timeout),
						Title:    title,
						Paused:   m.paused,
					},
				})
				return m, tea.Batch(m.timer.Stop())
			}
		case key.Matches(msg, m.keymap["reset"]):
			return resetTimer(m)
		case key.Matches(msg, m.keymap["skip"]):
			return skipToNextCycle(m)
		}
	case progress.FrameMsg:
		if m.focused {
			progressModel, cmd := m.focusProgress.Update(msg)
			m.focusProgress = progressModel.(progress.Model)
			return m, cmd
		} else {
			progressModel, cmd := m.breakProgress.Update(msg)
			m.breakProgress = progressModel.(progress.Model)
			return m, cmd
		}
	case getCurrentBoardTitleMessage:
		m.currentBoardTitle = msg.title
		return m, nil
	case getCompletedFocusSessionsTodayMessage:
		m.completedFocusSessionsToday = msg.count
		return m, nil
	case timer.StartStopMsg:
		var cmd tea.Cmd
		m.timer, cmd = m.timer.Update(msg)
		return m, cmd
	case timer.TimeoutMsg:
		var cmds []tea.Cmd

		m.passed = 0

		if m.focused {
			m.timer.Timeout = m.breakDuration
			cmds = append(cmds, m.breakProgress.SetPercent(0), saveNewFocusSession(
				m.currentCardId,
				m.currentCardTitle,
				m.currentBoardTitle,
				int(m.focusDuration.Seconds()),
			))
		} else {
			m.timer.Timeout = m.focusDuration
			cmds = append(cmds, m.focusProgress.SetPercent(0))
		}

		m.focused = !m.focused
		return m, tea.Batch(cmds...)
	case saveNewFocusSessionMessage:
		return m, getCompletedFocusSessionsToday()
	case timer.TickMsg:
		if m.paused {
			return m, nil
		}

		var cmds []tea.Cmd
		var cmd tea.Cmd

		m.passed += m.timer.Interval

		if m.focused {
			pct := int((m.passed.Seconds() / m.focusDuration.Seconds()) * 100)
			cmds = append(cmds, m.focusProgress.SetPercent(float64(pct)/100))
		} else {
			pct := int((m.passed.Seconds() / m.breakDuration.Seconds()) * 100)
			cmds = append(cmds, m.breakProgress.SetPercent(float64(pct)/100))
		}

		m.timer, cmd = m.timer.Update(msg)
		cmds = append(cmds, cmd)

		var title string
		if m.focused {
			title = m.currentCardTitle
		} else {
			title = "Break"
		}

		tui.RootScreen.PublishMessage(systray.SystrayMsg{
			Data: systray.TickTimerMessage{
				TimeLeft: durationToMMSS(m.timer.Timeout),
				Title:    title,
				Paused:   m.paused,
			},
		})

		return m, tea.Batch(cmds...)
	}

	return m, nil
}

func resetTimer(m timerScreenModel) (timerScreenModel, tea.Cmd) {
	m.focused = true
	m.passed = 0
	m.paused = false
	m.timer = timer.New(m.focusDuration)
	tui.RootScreen.PublishMessage(systray.SystrayMsg{
		Data: systray.TickTimerMessage{
			TimeLeft: durationToMMSS(m.focusDuration),
			Title:    m.currentCardTitle,
			Paused:   m.paused,
		},
	})
	return m, tea.Batch(
		m.focusProgress.SetPercent(0),
		m.breakProgress.SetPercent(0),
		m.timer.Start(),
	)
}

func skipToNextCycle(m timerScreenModel) (timerScreenModel, tea.Cmd) {
	var cmds []tea.Cmd

	m.passed = 0

	if m.focused {
		// Switching from focus to break - don't save focus session when skipping
		m.timer = timer.New(m.breakDuration)
		cmds = append(cmds, m.breakProgress.SetPercent(0))
	} else {
		// Switching from break to focus
		m.timer = timer.New(m.focusDuration)
		cmds = append(cmds, m.focusProgress.SetPercent(0))
	}

	m.focused = !m.focused
	cmds = append(cmds, m.timer.Start())
	return m, tea.Batch(cmds...)
}

func durationToMMSS(d time.Duration) string {
	totalSeconds := int(d.Seconds())
	minutes := totalSeconds / 60
	seconds := totalSeconds % 60
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

func (m timerScreenModel) View() string {
	var sb strings.Builder

	sb.WriteString("current board: ")
	sb.WriteString(activeForegroundBold.Render(m.currentBoardTitle))
	sb.WriteString("\n\n")
	sb.WriteString("🌱 pomodoros today: ")
	sb.WriteString(activeForegroundBold.Render(fmt.Sprintf("%d", m.completedFocusSessionsToday)))
	sb.WriteString(" / 4")
	sb.WriteString("\n\n")
	sb.WriteString("🚀 card: ")
	sb.WriteString(activeForegroundBold.Render(m.currentCardTitle))
	sb.WriteString("\n\n")

	if m.focused {
		progressPercent := float64(m.passed) / float64(m.focusDuration)
		sb.WriteString(m.focusProgress.ViewAs(progressPercent))
	} else {
		progressPercent := float64(m.passed) / float64(m.breakDuration)
		sb.WriteString(m.breakProgress.ViewAs(progressPercent))
	}
	sb.WriteString(" ")
	sb.WriteString(durationToMMSS(m.timer.Timeout))

	if m.paused {
		sb.WriteString(" (paused)")
	} else if !m.focused {
		sb.WriteString(" (break)")
	}

	mainContent := sb.String()
	help := m.help.ShortHelpView(common.ExtractKeyBindings(m.keymap, []string{
		"pauseUnpause",
		"reset", 
		"skip",
		"back",
		"quit",
	}))

	mainLines := strings.Count(mainContent, "\n") + 1
	helpLines := strings.Count(help, "\n") + 1

	fillerLines := 0
	if m.height > 0 {
		fillerLines = m.height - mainLines - helpLines - 3
		if fillerLines < 0 {
			fillerLines = 0
		}
	}

	filler := strings.Repeat("\n", fillerLines)
	finalContent := mainContent + filler + help

	return lipgloss.NewStyle().
		Padding(1, 4).
		Width(m.width).
		Height(m.height).
		Render(finalContent)
}
