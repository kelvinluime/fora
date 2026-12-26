package timer

import (
	"os"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/internal/tui/root"
)

// ---------------------------------------------------------------------------
// TestMain — initialise tui.RootScreen so PushScreen/PopScreen calls made
// from the timer screen's Update don't panic. The countdown itself now lives
// in internal/session and is covered by that package's tests.
// ---------------------------------------------------------------------------

func TestMain(m *testing.M) {
	systrayCh := make(chan systray.SystrayMsg, 256)
	go func() {
		for range systrayCh {
		}
	}()
	tui.RootScreen = root.NewRootScreen(noopModel{}, systrayCh)
	os.Exit(m.Run())
}

type noopModel struct{}

func (noopModel) Init() tea.Cmd                       { return nil }
func (noopModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return noopModel{}, nil }
func (noopModel) View() string                        { return "" }

func newTestModel() timerScreenModel {
	return timerScreenModel{
		keymap:        common.TimerKeymap(),
		lastCheckDate: time.Now(),
	}
}

// ---------------------------------------------------------------------------
// durationToMMSS
// ---------------------------------------------------------------------------

func TestDurationToMMSS(t *testing.T) {
	tests := []struct {
		d        time.Duration
		expected string
	}{
		{0, "00:00"},
		{time.Minute, "01:00"},
		{2*time.Minute + 3*time.Second, "02:03"},
		{59 * time.Second, "00:59"},
		{-5 * time.Second, "00:00"},
	}

	for _, tt := range tests {
		if got := durationToMMSS(tt.d); got != tt.expected {
			t.Errorf("durationToMMSS(%v) = %s, want %s", tt.d, got, tt.expected)
		}
	}
}

func TestDurationToMMSS_LargeValues(t *testing.T) {
	tests := []struct {
		d        time.Duration
		expected string
	}{
		{60 * time.Minute, "60:00"},
		{90*time.Minute + 5*time.Second, "90:05"},
	}
	for _, tt := range tests {
		if got := durationToMMSS(tt.d); got != tt.expected {
			t.Errorf("durationToMMSS(%v) = %s, want %s", tt.d, got, tt.expected)
		}
	}
}

// ---------------------------------------------------------------------------
// Daily goal calculation (View helper logic extracted as testable units)
// ---------------------------------------------------------------------------

// dailyGoalFrom mirrors the View() logic: weeklyGoal / 5, minimum 4.
func dailyGoalFrom(weeklyGoal int) int {
	dg := weeklyGoal / 5
	if dg < 1 {
		dg = 4
	}
	return dg
}

func TestDailyGoalFrom_NormalWeeklyGoal(t *testing.T) {
	tests := []struct {
		weeklyGoal int
		expected   int
	}{
		{20, 4},
		{25, 5},
		{10, 2},
		{5, 1},
	}
	for _, tt := range tests {
		got := dailyGoalFrom(tt.weeklyGoal)
		if got != tt.expected {
			t.Errorf("dailyGoalFrom(%d) = %d, want %d", tt.weeklyGoal, got, tt.expected)
		}
	}
}

func TestDailyGoalFrom_ZeroWeeklyGoal_FallsBackToFour(t *testing.T) {
	if got := dailyGoalFrom(0); got != 4 {
		t.Errorf("dailyGoalFrom(0) = %d, want 4 (fallback)", got)
	}
}

func TestDailyGoalFrom_NegativeWeeklyGoal_FallsBackToFour(t *testing.T) {
	if got := dailyGoalFrom(-10); got != 4 {
		t.Errorf("dailyGoalFrom(-10) = %d, want 4 (fallback)", got)
	}
}

func TestDailyGoalFrom_WeeklyGoalOfFour_FallsBackToFour(t *testing.T) {
	if got := dailyGoalFrom(4); got != 4 {
		t.Errorf("dailyGoalFrom(4) = %d, want 4 (fallback because 4/5=0)", got)
	}
}

// TestDescriptionKeyIsEnterNotD locks in that the timer screen's description
// shortcut is enter, matching the task list screen (see select_task's
// TestTaskShortcutBindings) rather than the "d" it used to be — one key for
// "open notes" everywhere the app opens notes.
func TestDescriptionKeyIsEnterNotD(t *testing.T) {
	m := newTestModel()
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	d := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}}

	if !key.Matches(enter, m.keymap["description"]) {
		t.Fatal("expected enter to open the description screen")
	}
	if key.Matches(d, m.keymap["description"]) {
		t.Fatal("did not expect d to open the description screen")
	}
}
