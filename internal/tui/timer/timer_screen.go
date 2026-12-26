package timer

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/internal/tui/description"
	"github.com/kelvinluime/fora/styles"
)

// timerScreenModel is a pure view over the global session controller
// (internal/session). The countdown itself lives there; this screen is one of
// the surfaces it counts on (see HoldsTimer).
type timerScreenModel struct {
	help                        help.Model
	keymap                      map[string]key.Binding
	completedFocusSessionsToday int
	weeklyGoal                  int
	width                       int
	height                      int
	lastCheckDate               time.Time
}

func NewTimerScreen() timerScreenModel {
	weeklyGoal, _ := config.GetWeeklyGoal()
	m := timerScreenModel{
		keymap:        common.TimerKeymap(),
		help:          help.New(),
		weeklyGoal:    weeklyGoal,
		lastCheckDate: time.Now(),
	}
	// Read size and today's count synchronously so the first frame is already
	// the real layout — no flash of an 80-col fallback or "session 1 of N".
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		m.width, m.height = w, h
	}
	if n, err := completedFocusSessionsToday(); err == nil {
		m.completedFocusSessionsToday = n
	}
	return m
}

// HoldsTimer marks the timer screen as a counting surface: this is the screen
// the session is for, so the clock runs whenever it's showing.
func (m timerScreenModel) HoldsTimer() bool { return true }

// IsTimerScreen marks this as the literal timer screen, gating the tray's
// Pause/Skip/Reset menu items so they're only clickable while this screen is
// actually showing.
func (m timerScreenModel) IsTimerScreen() bool { return true }

func (m timerScreenModel) Init() tea.Cmd {
	return tea.Batch(
		tea.WindowSize(),
		tea.SetWindowTitle("Fora"),
		getCompletedFocusSessionsToday(),
	)
}

func (m timerScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case session.RolloverMsg:
		return m, getCompletedFocusSessionsToday()
	case session.TickMsg:
		now := time.Now()
		currentDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		lastDate := time.Date(m.lastCheckDate.Year(), m.lastCheckDate.Month(), m.lastCheckDate.Day(), 0, 0, 0, 0, m.lastCheckDate.Location())
		if !currentDate.Equal(lastDate) {
			m.lastCheckDate = now
			return m, getCompletedFocusSessionsToday()
		}
		return m, nil
	case tea.KeyMsg:
		snap := session.Default.Snapshot()
		switch {
		case key.Matches(msg, m.keymap["back"]):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.keymap["quit"]):
			return m, tea.Quit
		case key.Matches(msg, m.keymap["toggle"]):
			session.Default.Toggle()
			return m, nil
		case key.Matches(msg, m.keymap["reset"]):
			session.Default.Reset()
			return m, nil
		case key.Matches(msg, m.keymap["skip"]):
			session.Default.Skip()
			return m, nil
		case key.Matches(msg, m.keymap["description"]):
			return tui.RootScreen.PushScreen(m, description.NewDescriptionScreen(snap.CardID, snap.CardTitle))
		case key.Matches(msg, m.keymap["anonymous"]):
			session.Default.SetAnonymous(!snap.Anonymous)
			return m, nil
		}
	case getCompletedFocusSessionsTodayMessage:
		m.completedFocusSessionsToday = msg.count
		return m, nil
	}

	return m, nil
}

// bigDigitRows is a 3-line LCD-style font for 0–9.
var bigDigitRows = [10][3]string{
	{" _ ", "| |", "|_|"}, // 0
	{"   ", "  |", "  |"}, // 1
	{" _ ", " _|", "|_ "}, // 2
	{" _ ", " _|", " _|"}, // 3
	{"   ", "|_|", "  |"}, // 4
	{" _ ", "|_ ", " _|"}, // 5
	{" _ ", "|_ ", "|_|"}, // 6
	{" _ ", "  |", "  |"}, // 7
	{" _ ", "|_|", "|_|"}, // 8
	{" _ ", "|_|", " _|"}, // 9
}

var bigColonRows = [3]string{" ", "·", "·"}

// renderBigClock renders mmss (e.g. "04:56") as 3 stacked rows of LCD-style digits.
func renderBigClock(mmss string, color lipgloss.TerminalColor) string {
	style := lipgloss.NewStyle().Foreground(color).Bold(true)
	var lines [3]strings.Builder
	for _, ch := range mmss {
		if ch == ':' {
			for i, r := range bigColonRows {
				lines[i].WriteString(style.Render(r))
				lines[i].WriteString("  ")
			}
		} else if ch >= '0' && ch <= '9' {
			rows := bigDigitRows[ch-'0']
			for i, r := range rows {
				lines[i].WriteString(style.Render(r))
				lines[i].WriteString(" ")
			}
		}
	}
	return " " + lines[0].String() + "\n" +
		" " + lines[1].String() + "\n" +
		" " + lines[2].String()
}

func durationToMMSS(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSeconds := int(d.Seconds())
	minutes := totalSeconds / 60
	seconds := totalSeconds % 60
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

func (m timerScreenModel) View() string {
	snap := session.Default.Snapshot()

	width := m.width
	if width <= 0 {
		width = 80
	}

	// Hide mode: leave the "working on" line blank rather than a redaction bar.
	cardTitle := snap.CardTitle
	if snap.Anonymous {
		cardTitle = ""
	}

	var sessionLabel string
	if snap.Focused {
		perWeek := m.weeklyGoal / 5
		sessionLabel = fmt.Sprintf("session %d of %d", m.completedFocusSessionsToday+1, perWeek)
	} else {
		sessionLabel = "break"
	}
	if snap.Paused {
		sessionLabel += " · paused"
	}

	var sb strings.Builder
	sb.WriteString(common.Header("timer", common.HeaderRight(), width))
	sb.WriteString("\n")

	// Working on
	sb.WriteString("\n")
	sb.WriteString(" " + styles.DMutedStyle.Render("WORKING ON"))
	sb.WriteString("\n")
	sb.WriteString(" " + styles.DTextBold.Render(cardTitle))
	sb.WriteString("\n")

	// Colour palette: brand red for focus, green for break, muted when paused
	var clockColor lipgloss.TerminalColor = styles.DsignBrand
	if !snap.Focused {
		clockColor = styles.DsignGreen
	}
	if snap.Paused {
		clockColor = styles.DsignMuted
	}

	// Large 3-line clock
	clock := durationToMMSS(snap.Remaining)
	sb.WriteString("\n")
	sb.WriteString(renderBigClock(clock, clockColor))
	sb.WriteString("\n\n")

	// Segmented progress bar
	totalDuration := snap.FocusDur
	if !snap.Focused {
		totalDuration = snap.BreakDur
	}

	barWidth := width - 30
	if barWidth < 10 {
		barWidth = 10
	}
	if barWidth > 60 {
		barWidth = 60
	}
	filled := 0
	if totalDuration > 0 {
		filled = int(float64(snap.Elapsed) / float64(totalDuration) * float64(barWidth))
	}
	if filled > barWidth {
		filled = barWidth
	}
	if filled < 0 {
		filled = 0
	}

	filledBar := lipgloss.NewStyle().Foreground(clockColor).Render(strings.Repeat("▬", filled))
	emptyBar := lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("▬", barWidth-filled))

	sb.WriteString(" " + filledBar + emptyBar)
	sb.WriteString("\n")

	// Session / break label (moved off the header so it matches the other
	// screens' "timer" label + shared HeaderRight).
	sb.WriteString(" " + styles.DMutedStyle.Render(sessionLabel))
	sb.WriteString("\n")

	// Filler + key bar
	content := sb.String()
	contentLines := strings.Count(content, "\n")
	filler := m.height - contentLines - 2 // 2 = thinRule + keyBar
	if filler < 0 {
		filler = 0
	}
	sb.WriteString(strings.Repeat("\n", filler))
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	sb.WriteString(common.KeyBar("space", "pause", "s", "skip", "r", "reset", "enter", "notes", "i", common.HideLabel(), "b", "back"))

	return common.RenderFrame(sb.String(), width, m.height)
}
