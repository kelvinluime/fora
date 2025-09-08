package select_task

import (
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/lipgloss"
)

var (
	defaultStyles        = list.NewDefaultItemStyles()
	activeColor          = defaultStyles.SelectedTitle.GetForeground()
	activeForegroundBold = lipgloss.NewStyle().Bold(true).Foreground(activeColor)
)
