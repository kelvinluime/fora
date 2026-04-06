package activity

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/styles"
)

type activityScreenModel struct {
	stats   *ActivityStats // nil while loading
	loading bool
	width   int
	height  int
	keymap  map[string]key.Binding
	help    help.Model
}

func NewActivityScreen() activityScreenModel {
	km := map[string]key.Binding{
		"back": key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "back")),
		"quit": key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
	}
	return activityScreenModel{
		loading: true,
		keymap:  km,
		help:    help.New(),
	}
}

func (m activityScreenModel) Init() tea.Cmd {
	return tea.Batch(tea.WindowSize(), fetchActivityData())
}

func (m activityScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case activityDataMessage:
		m.loading = false
		if msg.err == nil {
			m.stats = msg.stats
		}
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, m.keymap["back"]):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.keymap["quit"]):
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m activityScreenModel) View() string {
	if m.loading || m.stats == nil {
		return styles.AppStyle.Render("Loading activity data...")
	}

	s := m.stats
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%d pomodoros · %s in the last year\n\n",
		s.TotalLastYear, formatDuration(s.TotalSecsLastYear)))
	dailyTarget := (s.WeeklyGoal + 4) / 5 // ceil(goal/5)
	sb.WriteString(renderHeatmap(s.Counts, m.width, dailyTarget))
	sb.WriteString("\n")
	sb.WriteString(renderStats(s.CurrentStreak, s.BestStreak, s.BestWeekSessions, s.IntentionCompletionRate))
	sb.WriteString("\n")
	digest := m.renderWeeklyDigest()
	if digest != "" {
		sb.WriteString(digest)
		sb.WriteString("\n")
	}
	sb.WriteString(renderLegend(dailyTarget))
	sb.WriteString("\n\n")
	sb.WriteString(styles.SubtleStyle.Render("b: back • q: quit"))

	return styles.AppStyle.Render(sb.String())
}

func (m activityScreenModel) renderWeeklyDigest() string {
	if m.stats == nil {
		return ""
	}
	if m.stats.LastWeekSessions == 0 && m.stats.PrevWeekSessions == 0 {
		return "\n" + styles.SubtleStyle.Render("complete your first session to start tracking patterns") + "\n"
	}

	s := m.stats
	var sb strings.Builder
	// Blank line + bold header for visual separation from stats row
	sb.WriteString("\n")
	sb.WriteString(styles.BoldStyle.Render("Last 7 days"))
	sb.WriteString("\n")

	// Sessions with delta — use neutral copy, not red for declines
	delta := s.LastWeekSessions - s.PrevWeekSessions
	deltaStr := ""
	if delta > 0 {
		deltaStr = " " + styles.SuccessStyle.Render(fmt.Sprintf("+%d ↑", delta))
	} else if delta < 0 {
		deltaStr = " " + styles.SubtleStyle.Render(fmt.Sprintf("%d fewer than prior week", delta))
	}

	pace := float64(s.LastWeekSessions) / 7.0

	sb.WriteString(statsLabelStyle.Render("  sessions: "))
	sb.WriteString(fmt.Sprintf("%d", s.LastWeekSessions))
	sb.WriteString(deltaStr)
	sb.WriteString(statsLabelStyle.Render("    time: "))
	sb.WriteString(formatDuration(s.LastWeekSeconds))
	sb.WriteString(statsLabelStyle.Render("    avg: "))
	sb.WriteString(fmt.Sprintf("%.1f/day", pace))
	sb.WriteString("\n")

	if s.LastWeekBestDay != "" {
		sb.WriteString(statsLabelStyle.Render("  best day: "))
		sb.WriteString(fmt.Sprintf("%s — %d sessions", s.LastWeekBestDay, s.LastWeekBestDayCount))
		sb.WriteString("\n")
	}

	if s.LastWeekTopTask != "" {
		task := s.LastWeekTopTask
		if len(task) > 45 {
			task = task[:42] + "..."
		}
		sb.WriteString(statsLabelStyle.Render("  top task: "))
		sb.WriteString(fmt.Sprintf("%s (%d sessions)", task, s.LastWeekTopTaskCount))
		sb.WriteString("\n")
	}

	return sb.String()
}

// daysToMonday returns how many days ago Monday was (0 = today is Monday, 6 = today is Sunday).
func daysToMondayFrom(t time.Time) int {
	wd := int(t.Weekday()) // Sunday=0, Monday=1, ..., Saturday=6
	if wd == 0 {
		wd = 7 // treat Sunday as 7 so Monday=1
	}
	return wd - 1
}

// colsFromWidth computes how many week columns fit in the terminal width.
// AppStyle uses Padding(1,4) → 8 horizontal chars. Day label margin = 4 chars. Each col = 3 chars.
func colsFromWidth(width int) int {
	if width <= 0 {
		return 12
	}
	cols := (width - 8 - 4) / 3
	if cols < 12 {
		return 12
	}
	if cols > 52 {
		return 52
	}
	return cols
}

func renderHeatmap(counts map[string]int, width int, dailyTarget int) string {
	now := time.Now()
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	// Find the Monday that starts the current week
	thisMonday := today.AddDate(0, 0, -daysToMondayFrom(today))

	cols := colsFromWidth(width)
	startDate := thisMonday.AddDate(0, 0, -(cols-1)*7)

	const rows = 7

	// Day labels: Mon, blank, Wed, blank, Fri, blank, blank
	dayLabels := [rows]string{"Mon", "   ", "Wed", "   ", "Fri", "   ", "   "}

	var sb strings.Builder

	// Month labels row (3 chars per column to align with "Mon " margin)
	sb.WriteString("    ") // 4-char margin: matches "Mon " below
	prevMonth := time.Month(0)
	lastLabelCol := -4
	for col := 0; col < cols; col++ {
		weekStart := startDate.AddDate(0, 0, col*7)
		if weekStart.Month() != prevMonth && col-lastLabelCol >= 3 {
			sb.WriteString(weekStart.Format("Jan")) // 3 chars
			prevMonth = weekStart.Month()
			lastLabelCol = col
		} else {
			sb.WriteString("   ") // 3 spaces
		}
	}
	sb.WriteString("\n")

	// Grid: row = day of week (0=Mon, 6=Sun), col = week (0=oldest, 11=newest)
	for row := 0; row < rows; row++ {
		sb.WriteString(dayLabels[row]) // 3 chars
		sb.WriteString(" ")            // 1 space → 4 chars margin total
		for col := 0; col < cols; col++ {
			date := startDate.AddDate(0, 0, col*7+row)
			dateStr := date.Format("2006-01-02")
			sb.WriteString(cellChar(counts[dateStr], dailyTarget))
			sb.WriteString("  ") // 2 spaces → 3 chars per column (aligns with month row)
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

// Pre-rendered so cellChar() doesn't allocate on every heatmap cell.
// 5 levels (like GitHub): empty, L1, L2, L3, L4 — light→dark green.
var (
	heatmapEmpty = styles.SubtleStyle.Render("░")
	heatmapL1    = lipgloss.NewStyle().Foreground(lipgloss.Color("#0e4429")).Render("▓")
	heatmapL2    = lipgloss.NewStyle().Foreground(lipgloss.Color("#006d32")).Render("▓")
	heatmapL3    = lipgloss.NewStyle().Foreground(lipgloss.Color("#26a641")).Render("█")
	heatmapL4    = lipgloss.NewStyle().Foreground(lipgloss.Color("#39d353")).Render("█")
)

// heatmapThresholds returns the 3 cut-points that divide 1..dailyTarget into
// three even bands, with everything above dailyTarget in the 4th band.
//
//	L1: 1 .. t1       (below pace)
//	L2: t1+1 .. t2    (approaching)
//	L3: t2+1 .. target (on target)
//	L4: target+1 ..   (exceeded)
func heatmapThresholds(dailyTarget int) (t1, t2 int) {
	if dailyTarget <= 1 {
		return 0, 0
	}
	if dailyTarget == 2 {
		return 1, 1
	}
	third := dailyTarget / 3
	if third < 1 {
		third = 1
	}
	return third, third * 2
}

func cellChar(count, dailyTarget int) string {
	if count == 0 {
		return heatmapEmpty
	}
	t1, t2 := heatmapThresholds(dailyTarget)
	switch {
	case count <= t1:
		return heatmapL1
	case count <= t2:
		return heatmapL2
	case count <= dailyTarget:
		return heatmapL3
	default:
		return heatmapL4
	}
}

var statsLabelStyle = styles.SubtleStyle

func renderStats(currentStreak, bestStreak, bestWeekSessions int, intentionCompletionRate float64) string {
	sep := statsLabelStyle.Render("  ·  ")
	streak := fmt.Sprintf("🔥 %d days", currentStreak)
	best := fmt.Sprintf("%d days", bestStreak)

	result := statsLabelStyle.Render("streak: ") + streak +
		sep + statsLabelStyle.Render("best: ") + best +
		sep + statsLabelStyle.Render("best week (90d): ") + fmt.Sprintf("%d sessions", bestWeekSessions)

	if intentionCompletionRate > 0 {
		result += sep + statsLabelStyle.Render("intention hit: ") + fmt.Sprintf("%d%%", int(intentionCompletionRate*100))
	}

	return result
}

// formatDuration converts seconds into a human-readable "Xh Ym" string.
func formatDuration(secs int) string {
	h := secs / 3600
	m := (secs % 3600) / 60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

func renderLegend(dailyTarget int) string {
	t1, t2 := heatmapThresholds(dailyTarget)
	rangeLabel := func(lo, hi int) string {
		if lo == hi {
			return fmt.Sprintf("%d", lo)
		}
		return fmt.Sprintf("%d\u2013%d", lo, hi)
	}
	return styles.SubtleStyle.Render("sessions/day:") +
		fmt.Sprintf("  %s 0  %s %s  %s %s  %s %s  %s %d+",
			heatmapEmpty,
			heatmapL1, rangeLabel(1, t1),
			heatmapL2, rangeLabel(t1+1, t2),
			heatmapL3, rangeLabel(t2+1, dailyTarget),
			heatmapL4, dailyTarget+1)
}
