package timer

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/timer"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/internal/tui/description"
	"github.com/kelvinluime/fora/styles"
)

var breakActivities = []string{
	"Stand up and stretch for a minute",
	"Look 20 feet away for 20 seconds",
	"Drink a glass of water",
	"Take 5 deep breaths",
	"Do some neck rolls",
	"Walk around for a minute",
	"Close your eyes and rest them",
	"Step outside for fresh air",
}

type timerScreenModel struct {
	currentBoardTitle           string
	currentBoardId              string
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
	lastCheckDate               time.Time
	breakActivity string
	chainLength   int
	weeklyGoal    int
}

func NewTimerScreen(currentBoardTitle string, currentBoardId string, currentCardId, currentCardTitle string) timerScreenModel {
	var (
		fp = progress.New(progress.WithDefaultGradient())
		bp = progress.New(progress.WithGradient("#56E0A3", "#6FF8EE"))
	)

	fp.ShowPercentage = false
	bp.ShowPercentage = false

	focusDurationMinutes, _ := config.GetFocusTimerDuration()
	breakDurationMinutes, _ := config.GetBreakTimerDuration()
	cachedDuration, focused, _ := config.GetCachedTimerState()
	weeklyGoal, _ := config.GetWeeklyGoal()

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
		keymap:            common.TimerKeymap(),
		help:              help.New(),
		focusProgress:     fp,
		breakProgress:     bp,
		currentBoardTitle: currentBoardTitle,
		currentBoardId:    currentBoardId,
		currentCardId:     currentCardId,
		currentCardTitle:  currentCardTitle,
		timer:             timer.New(initialDuration),
		paused:            false,
		focused:           focused,
		focusDuration:     focusDuration,
		breakDuration:     breakDuration,
		passed:            passed,
		lastCheckDate:     time.Now(),
		weeklyGoal:        weeklyGoal,
	}
}

func (m timerScreenModel) Init() tea.Cmd {
	return tea.Batch(
		tea.WindowSize(),
		tea.SetWindowTitle("Fora"),
		getCurrentBoardTitle(),
		getCompletedFocusSessionsToday(),
		reloadCachedTimerState(),
	)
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
			if m.paused {
				return resumeTimer(m)
			}
			return pauseTimer(m)
		case systray.ResetTimerMessage:
			return resetTimer(m)
		case systray.SkipTimerMessage:
			return skipToNextCycle(m)
		}
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, m.keymap["back"]):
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
		case key.Matches(msg, m.keymap["toggle"]):
			if m.paused {
				return resumeTimer(m)
			}
			return pauseTimer(m)
		case key.Matches(msg, m.keymap["reset"]):
			return resetTimer(m)
		case key.Matches(msg, m.keymap["skip"]):
			return skipToNextCycle(m)
		case key.Matches(msg, m.keymap["description"]):
			remainingSeconds := int(m.timer.Timeout.Seconds())
			config.SetCachedTimerState(remainingSeconds, m.focused)
			return tui.RootScreen.PushScreen(m, description.NewDescriptionScreenWithTimer(
				m.currentCardId, m.currentCardTitle,
				remainingSeconds, m.focused,
				int(m.focusDuration.Minutes()), int(m.breakDuration.Minutes()),
				m.currentBoardTitle, m.currentBoardId, m.chainLength,
			))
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
	case reloadCachedTimerStateMessage:
		if msg.duration > 0 {
			m.timer = timer.New(time.Duration(msg.duration) * time.Second)
			m.focused = msg.focused
			if msg.focused {
				m.passed = m.focusDuration - time.Duration(msg.duration)*time.Second
			} else {
				m.passed = m.breakDuration - time.Duration(msg.duration)*time.Second
			}
		}
		return m, m.timer.Start()
	case timer.StartStopMsg:
		var cmd tea.Cmd
		m.timer, cmd = m.timer.Update(msg)
		return m, cmd
	case timer.TimeoutMsg:
		var cmds []tea.Cmd

		m.passed = 0

		if m.focused {
			m.chainLength++
			m.breakActivity = breakActivities[rand.Intn(len(breakActivities))]

			m.timer.Timeout = m.breakDuration
			cmds = append(cmds, m.breakProgress.SetPercent(0), saveNewFocusSession(
				m.currentCardId,
				m.currentCardTitle,
				m.currentBoardTitle,
				m.currentBoardId,
				int(m.focusDuration.Seconds()),
				m.chainLength,
			))
		} else {
			m.timer = timer.New(m.focusDuration)
			cmds = append(cmds, m.focusProgress.SetPercent(0), m.timer.Start())
		}

		m.focused = !m.focused
		return m, tea.Batch(cmds...)
	case saveNewFocusSessionMessage:
		return m, getCompletedFocusSessionsToday()
	case timer.TickMsg:
		var cmds []tea.Cmd

		now := time.Now()
		currentDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		lastDate := time.Date(m.lastCheckDate.Year(), m.lastCheckDate.Month(), m.lastCheckDate.Day(), 0, 0, 0, 0, m.lastCheckDate.Location())

		if !currentDate.Equal(lastDate) {
			m.lastCheckDate = now
			cmds = append(cmds, getCompletedFocusSessionsToday())
		}

		if m.paused {
			return m, tea.Batch(cmds...)
		}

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

func pauseTimer(m timerScreenModel) (timerScreenModel, tea.Cmd) {
	m.timer = timer.New(m.timer.Timeout)
	m.paused = true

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
			Paused:   true,
		},
	})

	return m, m.timer.Stop()
}

func resumeTimer(m timerScreenModel) (timerScreenModel, tea.Cmd) {
	m.timer = timer.New(m.timer.Timeout)
	m.paused = false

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
			Paused:   false,
		},
	})

	return m, m.timer.Start()
}

func resetTimer(m timerScreenModel) (timerScreenModel, tea.Cmd) {
	m.passed = 0
	m.paused = false

	var duration time.Duration
	var title string
	var resetProgressCmd tea.Cmd

	if m.focused {
		duration = m.focusDuration
		title = m.currentCardTitle
		resetProgressCmd = m.focusProgress.SetPercent(0)
	} else {
		duration = m.breakDuration
		title = "Break"
		resetProgressCmd = m.breakProgress.SetPercent(0)
	}

	m.timer = timer.New(duration)
	tui.RootScreen.PublishMessage(systray.SystrayMsg{
		Data: systray.TickTimerMessage{
			TimeLeft: durationToMMSS(duration),
			Title:    title,
			Paused:   m.paused,
		},
	})
	return m, tea.Batch(
		resetProgressCmd,
		m.timer.Start(),
	)
}

func skipToNextCycle(m timerScreenModel) (timerScreenModel, tea.Cmd) {
	var cmds []tea.Cmd

	if m.focused && m.passed > 0 {
		// Save the partial focus session so no work is lost.
		elapsed := int(m.passed.Seconds())
		cmds = append(cmds, saveNewFocusSession(
			m.currentCardId,
			m.currentCardTitle,
			m.currentBoardTitle,
			m.currentBoardId,
			elapsed,
			0, // chain broken — don't count this toward flow
		))
	}

	m.passed = 0

	if m.focused {
		// Skipping a focus session breaks the chain.
		m.chainLength = 0
		m.timer = timer.New(m.breakDuration)
		cmds = append(cmds, m.breakProgress.SetPercent(0))
	} else {
		// Skipping the break to stay in flow — chain persists (deep engagement signal).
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
		sb.WriteString(" ")
		sb.WriteString(styles.WarningStyle.Render("(paused)"))
	} else if !m.focused {
		sb.WriteString(" (break)")
	}

	sb.WriteString("\n")

	if m.focused {
		if m.chainLength >= 3 {
			sb.WriteString("  ")
			sb.WriteString(styles.SuccessStyle.Render(fmt.Sprintf("🔥 %d sessions in a row", m.chainLength)))
			sb.WriteString("\n")
		}
	} else {
		if m.breakActivity != "" {
			sb.WriteString("  ")
			sb.WriteString(styles.SubtleStyle.Render("try: "))
			sb.WriteString(m.breakActivity)
			sb.WriteString("\n")
		}
	}

	// Session count with goal derived from weekly target
	dailyGoal := m.weeklyGoal / 5
	if dailyGoal < 1 {
		dailyGoal = 4
	}
	sb.WriteString("\n")
	sb.WriteString(styles.SubtleStyle.Render(fmt.Sprintf("🌱 %d sessions today  ·  daily goal: %d", m.completedFocusSessionsToday, dailyGoal)))
	sb.WriteString("\n")

	mainContent := sb.String()
	helpKeys := []string{"toggle", "skip", "reset", "description", "back", "quit"}
	help := m.help.ShortHelpView(common.ExtractKeyBindings(m.keymap, helpKeys))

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
