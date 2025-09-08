package styles

import "github.com/charmbracelet/lipgloss"

var (
	AppStyle = lipgloss.NewStyle().
			BorderStyle(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("240")).
			Padding(1, 2)

	ErrorStatusMessageStyle = func(msg string) string {
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color("red")).
			Render(msg)
	}

	SuccessStatusMessageStyle = lipgloss.NewStyle().
					Foreground(lipgloss.Color("#00FF00"))

	// Reports screen styles
	LoadingStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("240"))

	ErrorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("red"))

	TitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("205"))

	SubtitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("240"))

	HelpStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("240"))
)
