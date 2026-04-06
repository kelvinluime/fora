package main_menu

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/root"
)

// ---------------------------------------------------------------------------
// TestMain — initialise tui.RootScreen so PopScreen calls don't panic.
// ---------------------------------------------------------------------------

func TestMain(m *testing.M) {
	systrayCh := make(chan systray.SystrayMsg, 256)
	go func() {
		for range systrayCh {
		}
	}()
	tui.RootScreen = root.NewRootScreen(noopMenuModel{}, systrayCh)
	os.Exit(m.Run())
}

type noopMenuModel struct{}

func (noopMenuModel) Init() tea.Cmd                       { return nil }
func (noopMenuModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return noopMenuModel{}, nil }
func (noopMenuModel) View() string                        { return "" }

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// newCommitmentScreen is a shorthand builder used throughout the tests.
func newCommitmentScreen(last, goal int) mondayCommitmentScreenModel {
	return NewMondayCommitmentScreen(last, goal, "2024-W03")
}

// ---------------------------------------------------------------------------
// Copy variant: >= 100% (met or exceeded goal)
// ---------------------------------------------------------------------------

func TestNewMondayCommitmentScreen_MetGoal_HeaderContainsNiceWork(t *testing.T) {
	m := newCommitmentScreen(20, 20)
	if !strings.Contains(m.header, "nice work") {
		t.Errorf("expected 'nice work' in header for met-goal variant, got: %q", m.header)
	}
}

func TestNewMondayCommitmentScreen_ExceededGoal_HeaderContainsNiceWork(t *testing.T) {
	m := newCommitmentScreen(25, 20)
	if !strings.Contains(m.header, "nice work") {
		t.Errorf("expected 'nice work' in header for exceeded-goal variant, got: %q", m.header)
	}
}

func TestNewMondayCommitmentScreen_MetGoal_HeaderContainsLastWeekStats(t *testing.T) {
	m := newCommitmentScreen(20, 20)
	if !strings.Contains(m.header, "20") {
		t.Errorf("expected session count in header, got: %q", m.header)
	}
}

// Prefill for >= 100%: last week's actual session count.
func TestNewMondayCommitmentScreen_MetGoal_PrefillIsLastWeekSessions(t *testing.T) {
	m := newCommitmentScreen(22, 20)
	if m.textInput.Value() != "22" {
		t.Errorf("expected prefill=22 (lastWeekSessions) for met-goal, got %q", m.textInput.Value())
	}
}

func TestNewMondayCommitmentScreen_ExceededGoal_PrefillIsLastWeekSessions(t *testing.T) {
	m := newCommitmentScreen(30, 20)
	if m.textInput.Value() != "30" {
		t.Errorf("expected prefill=30 (lastWeekSessions) for exceeded-goal, got %q", m.textInput.Value())
	}
}

// ---------------------------------------------------------------------------
// Copy variant: 70–99% (near miss)
// ---------------------------------------------------------------------------

func TestNewMondayCommitmentScreen_NearMiss_HeaderContainsFreshStart(t *testing.T) {
	// 14/20 = 70% — exact boundary
	m := newCommitmentScreen(14, 20)
	if !strings.Contains(m.header, "fresh start") {
		t.Errorf("expected 'fresh start' in near-miss header, got: %q", m.header)
	}
}

func TestNewMondayCommitmentScreen_NearMiss_HeaderContainsLastWeekStats(t *testing.T) {
	m := newCommitmentScreen(16, 20)
	if !strings.Contains(m.header, "16") {
		t.Errorf("expected last-week session count in near-miss header, got: %q", m.header)
	}
}

// Prefill for 70–99%: the weeklyGoal itself.
func TestNewMondayCommitmentScreen_NearMiss_PrefillIsWeeklyGoal(t *testing.T) {
	m := newCommitmentScreen(15, 20) // 75%
	if m.textInput.Value() != "20" {
		t.Errorf("expected prefill=20 (weeklyGoal) for near-miss, got %q", m.textInput.Value())
	}
}

func TestNewMondayCommitmentScreen_NearMiss_ExactBoundary70Pct_PrefillIsGoal(t *testing.T) {
	// 14/20 = 70.0% — sits exactly on the >= 0.70 boundary
	m := newCommitmentScreen(14, 20)
	if m.textInput.Value() != "20" {
		t.Errorf("expected prefill=20 for 70%% boundary, got %q", m.textInput.Value())
	}
}

// ---------------------------------------------------------------------------
// Copy variant: below 70%
// ---------------------------------------------------------------------------

func TestNewMondayCommitmentScreen_BelowThreshold_HeaderContainsNewWeek(t *testing.T) {
	m := newCommitmentScreen(10, 20) // 50%
	if !strings.Contains(m.header, "new week") {
		t.Errorf("expected 'new week' in below-threshold header, got: %q", m.header)
	}
}

func TestNewMondayCommitmentScreen_BelowThreshold_HeaderDoesNotContainStats(t *testing.T) {
	// Below 70% shows a generic message — no last-week session count.
	m := newCommitmentScreen(5, 20)
	if strings.Contains(m.header, "last week") {
		t.Errorf("did not expect 'last week' stats in below-threshold header, got: %q", m.header)
	}
}

// Prefill for below 70%: weeklyGoal * 8 / 10 (80% rounded down, min 1).
func TestNewMondayCommitmentScreen_BelowThreshold_PrefillIs80PctOfGoal(t *testing.T) {
	// 20 * 8 / 10 = 16
	m := newCommitmentScreen(5, 20)
	if m.textInput.Value() != "16" {
		t.Errorf("expected prefill=16 (80%% of 20) for below-threshold, got %q", m.textInput.Value())
	}
}

func TestNewMondayCommitmentScreen_BelowThreshold_PrefillRoundsDown(t *testing.T) {
	// 15 * 8 / 10 = 12 (integer division: 120/10=12)
	m := newCommitmentScreen(2, 15)
	if m.textInput.Value() != "12" {
		t.Errorf("expected prefill=12 (80%% of 15), got %q", m.textInput.Value())
	}
}

func TestNewMondayCommitmentScreen_BelowThreshold_ZeroGoal_PrefillMinOne(t *testing.T) {
	// weeklyGoal=0 → 0*8/10=0 → clamps to 1
	m := newCommitmentScreen(0, 0)
	if m.textInput.Value() != "1" {
		t.Errorf("expected prefill=1 for zero goal (minimum guard), got %q", m.textInput.Value())
	}
}

func TestNewMondayCommitmentScreen_BelowThreshold_SmallGoal_PrefillMinOne(t *testing.T) {
	// weeklyGoal=1 → 1*8/10=0 → clamps to 1
	m := newCommitmentScreen(0, 1)
	if m.textInput.Value() != "1" {
		t.Errorf("expected prefill=1 (minimum guard for small goal), got %q", m.textInput.Value())
	}
}

// ---------------------------------------------------------------------------
// Just-below-70% boundary (69%)
// ---------------------------------------------------------------------------

func TestNewMondayCommitmentScreen_69Pct_UsesNewWeekVariant(t *testing.T) {
	// 13/20 = 65% — should fall through to below-70% variant
	m := newCommitmentScreen(13, 20)
	if !strings.Contains(m.header, "new week") {
		t.Errorf("expected below-70%% 'new week' header for 65%%, got: %q", m.header)
	}
}

// ---------------------------------------------------------------------------
// currentWeek is stored on the model
// ---------------------------------------------------------------------------

func TestNewMondayCommitmentScreen_CurrentWeekStored(t *testing.T) {
	m := NewMondayCommitmentScreen(10, 20, "2024-W07")
	if m.currentWeek != "2024-W07" {
		t.Errorf("expected currentWeek=2024-W07, got %q", m.currentWeek)
	}
}

// ---------------------------------------------------------------------------
// Esc key — marks week without saving goal (PopScreen, no goal written)
// ---------------------------------------------------------------------------

// Esc transitions away without panicking. We can't check config side-effects
// easily in unit tests, but we can verify the model state and absence of panic.
func TestUpdate_Esc_DoesNotPanic(t *testing.T) {
	m := newCommitmentScreen(10, 20)
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Update panicked on Esc: %v", r)
		}
	}()
	msg := tea.KeyMsg{Type: tea.KeyEsc}
	m.Update(msg) // must not panic
}

// ---------------------------------------------------------------------------
// Enter key — invalid/empty input does not panic
// ---------------------------------------------------------------------------

func TestUpdate_Enter_WithValidNumber_DoesNotPanic(t *testing.T) {
	m := newCommitmentScreen(10, 20)
	m.textInput.SetValue("15")
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Update panicked on Enter with valid input: %v", r)
		}
	}()
	msg := tea.KeyMsg{Type: tea.KeyEnter}
	m.Update(msg)
}

func TestUpdate_Enter_WithEmptyInput_DoesNotPanic(t *testing.T) {
	m := newCommitmentScreen(10, 20)
	m.textInput.SetValue("")
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Update panicked on Enter with empty input: %v", r)
		}
	}()
	msg := tea.KeyMsg{Type: tea.KeyEnter}
	m.Update(msg)
}

func TestUpdate_Enter_WithNonNumericInput_DoesNotPanic(t *testing.T) {
	m := newCommitmentScreen(10, 20)
	m.textInput.SetValue("abc")
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Update panicked on Enter with non-numeric input: %v", r)
		}
	}()
	msg := tea.KeyMsg{Type: tea.KeyEnter}
	m.Update(msg)
}
