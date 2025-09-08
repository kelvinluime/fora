package shared

import (
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/lipgloss"
)

var (
	defaultStyles        = list.NewDefaultItemStyles()
	activeColor          = defaultStyles.SelectedTitle.GetForeground()
	ActiveForegroundBold = lipgloss.NewStyle().Bold(true).Foreground(activeColor)
)