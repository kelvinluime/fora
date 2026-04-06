package styles

import "github.com/charmbracelet/lipgloss"

var (
	AppStyle = lipgloss.NewStyle().Padding(1, 4)

	StatusMessageStyle = lipgloss.NewStyle().
				Foreground(lipgloss.AdaptiveColor{Light: "#04B575", Dark: "#04B575"}).
				Render

	ErrorStatusMessageStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Render
	BoldStyle               = lipgloss.NewStyle().Bold(true)
	ItalicStyle             = lipgloss.NewStyle().Italic(true)

	// Due date styling
	SuccessStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	ErrorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	WarningStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	SubtleStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)
