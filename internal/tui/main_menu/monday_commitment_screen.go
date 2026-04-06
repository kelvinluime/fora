package main_menu

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/styles"
)

type mondayCommitmentScreenModel struct {
	textInput   textinput.Model
	header      string
	currentWeek string
	inputErr    string
	width       int
	height      int
}

// NewMondayCommitmentScreen builds the screen. It selects the copy variant
// based on last week's performance vs the weekly goal, and pre-fills the
// input according to the spec.
func NewMondayCommitmentScreen(lastWeekSessions, weeklyGoal int, currentWeek string) mondayCommitmentScreenModel {
	ti := textinput.New()
	ti.CharLimit = 4
	ti.Width = 10
	ti.Focus()

	var header string
	var prefill int

	if weeklyGoal > 0 && lastWeekSessions >= weeklyGoal {
		// Met or exceeded goal (>= 100%)
		header = fmt.Sprintf("last week: %d sessions  goal: %d   nice work.\nwhat's your focus goal for this week?",
			lastWeekSessions, weeklyGoal)
		prefill = lastWeekSessions
	} else if weeklyGoal > 0 && float64(lastWeekSessions)/float64(weeklyGoal) >= 0.70 {
		// Near miss (70–99%)
		header = fmt.Sprintf("last week: %d sessions  goal: %d\nthis week is a fresh start.\nwhat's your focus goal?",
			lastWeekSessions, weeklyGoal)
		prefill = weeklyGoal
	} else {
		// Below 70%
		header = "new week, new start.\nwhat's your focus goal for this week?"
		prefill = weeklyGoal * 8 / 10 // 80% rounded down
		if prefill < 1 {
			prefill = 1
		}
	}

	ti.SetValue(strconv.Itoa(prefill))

	return mondayCommitmentScreenModel{
		textInput:   ti,
		header:      header,
		currentWeek: currentWeek,
	}
}

func (m mondayCommitmentScreenModel) Init() tea.Cmd {
	return tea.Batch(tea.WindowSize(), textinput.Blink)
}

func (m mondayCommitmentScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyEnter:
			val := strings.TrimSpace(m.textInput.Value())
			n, err := strconv.Atoi(val)
			if err != nil || n <= 0 || n > 200 {
				m.inputErr = "enter a number between 1 and 200"
				return m, nil
			}
			config.SetWeeklyGoal(n)
			config.SetMondayCommitmentWeek(m.currentWeek)
			return tui.RootScreen.PopScreen()
		case tea.KeyEsc:
			// Skip without saving — just mark the week so we don't ask again.
			config.SetMondayCommitmentWeek(m.currentWeek)
			return tui.RootScreen.PopScreen()
		}
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m mondayCommitmentScreenModel) View() string {
	var sb strings.Builder
	sb.WriteString(styles.BoldStyle.Render(m.header))
	sb.WriteString("\n")
	sb.WriteString(m.textInput.View())
	sb.WriteString("\n")
	if m.inputErr != "" {
		sb.WriteString(styles.ErrorStyle.Render(m.inputErr))
	}
	sb.WriteString("\n")
	sb.WriteString(styles.SubtleStyle.Render("enter to confirm  ·  esc to skip"))

	return lipgloss.NewStyle().
		Padding(1, 4).
		Width(m.width).
		Height(m.height).
		Render(sb.String())
}
