package description

import (
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/lipgloss"
)

var (
	defaultStyles        = list.NewDefaultItemStyles()
	activeColor          = defaultStyles.SelectedTitle.GetForeground()
	activeForegroundBold = lipgloss.NewStyle().Bold(true).Foreground(activeColor)
	titleStyle           = lipgloss.NewStyle().
				Background(lipgloss.Color("62")).
				Foreground(lipgloss.Color("230")).
				Padding(0, 1)
)
