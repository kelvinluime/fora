package styles

import "github.com/charmbracelet/lipgloss"

var (
	AppStyle = lipgloss.NewStyle().Padding(3, 2)

	StatusMessageStyle = lipgloss.NewStyle().
				Foreground(lipgloss.AdaptiveColor{Light: "#04B575", Dark: "#04B575"}).
				Render

	ErrorStatusMessageStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Render
	BoldStyle               = lipgloss.NewStyle().Bold(true)
	ItalicStyle             = lipgloss.NewStyle().Italic(true)
)
