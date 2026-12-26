package settings

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/styles"
)

// TimerType represents the type of timer being configured
type TimerType int

const (
	FocusTimer TimerType = iota
	BreakTimer
	WeeklyGoal
)

// TimerConfig holds configuration for different timer types
type TimerConfig struct {
	Type        TimerType
	Title       string
	Placeholder string
	MinValue    int
	MaxValue    int
	SetFunc     func(int) error
}

type timerDurationScreenModel struct {
	config    TimerConfig
	textInput textinput.Model
	err       error
	width     int
	height    int
}

// NewTimerDurationScreen creates a new timer duration screen with the given configuration
func NewTimerDurationScreen(config TimerConfig) timerDurationScreenModel {
	ti := textinput.New()
	ti.Prompt = config.Title + ": "
	ti.Placeholder = config.Placeholder
	ti.Focus()
	ti.CharLimit = 3
	ti.Width = 20

	return timerDurationScreenModel{
		config:    config,
		textInput: ti,
	}
}

// NewFocusTimerDurationScreen creates a focus timer duration screen
func NewFocusTimerDurationScreen() timerDurationScreenModel {
	return NewTimerDurationScreen(TimerConfig{
		Type:        FocusTimer,
		Title:       "Set focus timer duration",
		Placeholder: "Enter duration in minutes (default: 25)",
		MinValue:    1,
		MaxValue:    120,
		SetFunc:     config.SetFocusTimerDuration,
	})
}

// NewBreakTimerDurationScreen creates a break timer duration screen
func NewBreakTimerDurationScreen() timerDurationScreenModel {
	return NewTimerDurationScreen(TimerConfig{
		Type:        BreakTimer,
		Title:       "Set break timer duration",
		Placeholder: "Enter duration in minutes (default: 5)",
		MinValue:    1,
		MaxValue:    30,
		SetFunc:     config.SetBreakTimerDuration,
	})
}

// NewWeeklyGoalScreen creates a weekly focus goal screen
func NewWeeklyGoalScreen() timerDurationScreenModel {
	return NewTimerDurationScreen(TimerConfig{
		Type:        WeeklyGoal,
		Title:       "Set weekly focus goal",
		Placeholder: "Enter sessions per week (default: 20)",
		MinValue:    1,
		MaxValue:    50,
		SetFunc:     config.SetWeeklyGoal,
	})
}

func (m timerDurationScreenModel) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, tea.WindowSize())
}

func (m timerDurationScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case session.TickMsg:
		// Global session advanced/changed — re-render the header timer.
		return m, nil
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyEnter:
			duration, err := strconv.Atoi(m.textInput.Value())
			if err != nil {
				m.err = fmt.Errorf("invalid duration: %v", err)
				return m, nil
			}

			if duration < m.config.MinValue || duration > m.config.MaxValue {
				unit := "minutes"
				if m.config.Type == WeeklyGoal {
					unit = "sessions"
				}
				m.err = fmt.Errorf("must be between %d and %d %s", m.config.MinValue, m.config.MaxValue, unit)
				return m, nil
			}

			err = m.config.SetFunc(duration)
			if err != nil {
				m.err = err
				return m, nil
			}

			return tui.RootScreen.PopScreen()
		case tea.KeyEsc:
			return tui.RootScreen.PopScreen()
		}
	}

	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m timerDurationScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}

	sb := common.Header("settings", common.HeaderRight(), width) + "\n\n " + m.textInput.View() + "\n"

	if m.err != nil {
		sb += "\n " + styles.ErrorStatusMessageStyle(m.err.Error()) + "\n"
	}

	contentLines := strings.Count(sb, "\n")
	filler := m.height - contentLines - 2 // 2 = thinRule + keyBar
	if filler > 0 {
		sb += strings.Repeat("\n", filler)
	}
	sb += common.ThinRule(width) + "\n"
	sb += common.KeyBar("esc", "cancel", "enter", "save")

	return common.RenderFrame(sb, width, m.height)
}
