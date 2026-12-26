package styles

import "github.com/charmbracelet/lipgloss"

// Design system token colors.
// AdaptiveColor provides Dark variants for terminals that don't support true color
// (e.g. Mac Terminal) where near-black hex values would be invisible on dark backgrounds.
var (
	DsignBg      = lipgloss.AdaptiveColor{Light: "#f3f2f2", Dark: "#201e1d"}
	DsignText    = lipgloss.AdaptiveColor{Light: "#201e1d", Dark: "#f3f2f2"}
	DsignBrand   = lipgloss.Color("#ec3013")
	DsignMuted   = lipgloss.AdaptiveColor{Light: "#6f6b68", Dark: "#9b9794"}
	DsignDivider = lipgloss.AdaptiveColor{Light: "#c9c6c4", Dark: "#555250"}
	DsignGreen   = lipgloss.AdaptiveColor{Light: "#0a7d2e", Dark: "#2db54a"}
	// Desaturated green, roughly the brightness of DsignMuted — a quiet "on
	// break" hue cue for the header, not the alert-strength DsignGreen.
	DsignGreenMuted = lipgloss.AdaptiveColor{Light: "#547d61", Dark: "#82a98f"}
)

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

	// Design token styles (D prefix = Design system)
	DTextStyle       = lipgloss.NewStyle().Foreground(DsignText)
	DBrandStyle      = lipgloss.NewStyle().Foreground(DsignBrand)
	DMutedStyle      = lipgloss.NewStyle().Foreground(DsignMuted)
	DTextBold        = lipgloss.NewStyle().Foreground(DsignText).Bold(true)
	DBrandBold       = lipgloss.NewStyle().Foreground(DsignBrand).Bold(true)
	DGreenStyle      = lipgloss.NewStyle().Foreground(DsignGreen)
	DGreenMutedStyle = lipgloss.NewStyle().Foreground(DsignGreenMuted)
	DKeyStyle        = lipgloss.NewStyle().Background(DsignText).Foreground(DsignBg)
	DBrandKeyStyle   = lipgloss.NewStyle().Background(DsignBrand).Foreground(DsignBg)
)
