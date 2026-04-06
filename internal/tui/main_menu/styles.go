package main_menu

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/lipgloss"
)

var (
	defaultStyles = list.NewDefaultItemStyles()

	activeColor    = defaultStyles.SelectedTitle.GetForeground()
	secondaryColor = defaultStyles.NormalTitle.GetForeground()

	errorColor = lipgloss.AdaptiveColor{
		Light: "#e94560",
		Dark:  "#f05945",
	}

	secondaryForeground   = lipgloss.NewStyle().Foreground(secondaryColor)
	boldStyle             = lipgloss.NewStyle().Bold(true)
	activeForegroundBold  = lipgloss.NewStyle().Bold(true).Foreground(activeColor)
	errorFaintForeground  = lipgloss.NewStyle().Foreground(errorColor).Faint(true)
	errorForegroundPadded = lipgloss.NewStyle().Padding(4).Foreground(errorColor)
	separator             = secondaryForeground.Render(" • ")
	listStyle             = lipgloss.NewStyle().Margin(6, 2, 0, 2)
)

func renderWeeklyProgress(completed, goal int) string {
	if goal <= 0 {
		goal = 20
	}
	const barWidth = 20
	filled := completed * barWidth / goal
	if filled > barWidth {
		filled = barWidth
	}

	pct := completed * 100 / goal

	var filledStyle lipgloss.Style
	switch {
	case completed >= goal:
		filledStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true)
	case pct < 50:
		filledStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	default:
		filledStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	}

	filledStr := filledStyle.Render(strings.Repeat("█", filled))
	emptyStr := lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Render(strings.Repeat("░", barWidth-filled))

	return fmt.Sprintf("weekly goal: [%s%s] %d/%d (%d%%)", filledStr, emptyStr, completed, goal, pct)
}
