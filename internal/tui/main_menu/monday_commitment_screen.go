package main_menu

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/styles"
)

type mondayCommitmentScreenModel struct {
	textInput        textinput.Model
	header           string
	currentWeek      string
	inputErr         string
	width            int
	height           int
	lastWeekSessions int
	weeklyGoal       int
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
		textInput:        ti,
		header:           header,
		currentWeek:      currentWeek,
		lastWeekSessions: lastWeekSessions,
		weeklyGoal:       weeklyGoal,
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
	width := m.width
	if width <= 0 {
		width = 80
	}

	var sb strings.Builder
	sb.WriteString(common.Header("new week", "", width))
	sb.WriteString("\n\n")

	// Last week stat line
	if m.weeklyGoal > 0 {
		pct := 0
		if m.weeklyGoal > 0 {
			pct = m.lastWeekSessions * 100 / m.weeklyGoal
		}
		tag := "a fresh start"
		statLine := fmt.Sprintf(" %s  %d / %d sessions  %s",
			styles.DMutedStyle.Render("LAST WEEK"),
			m.lastWeekSessions,
			m.weeklyGoal,
			styles.DMutedStyle.Render(fmt.Sprintf("%d%% · %s", pct, tag)),
		)
		sb.WriteString(statLine + "\n\n")
	}

	// Prompt
	sb.WriteString(" " + styles.DTextBold.Render("This week's focus goal") + "\n")
	sb.WriteString(" " + styles.DKeyStyle.Render(" "+m.textInput.Value()+" ") + " " + styles.DMutedStyle.Render("sessions") + "\n")

	if m.inputErr != "" {
		sb.WriteString("\n " + styles.ErrorStyle.Render(m.inputErr) + "\n")
	}

	content := sb.String()
	contentLines := strings.Count(content, "\n")
	keyBarLines := 2
	filler := m.height - contentLines - keyBarLines
	if filler > 0 {
		sb.WriteString(strings.Repeat("\n", filler))
	}
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	sb.WriteString(common.KeyBar("enter", "confirm", "esc", "skip"))

	return common.RenderFrame(sb.String(), width, m.height)
}
