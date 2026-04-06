package timer

import (
	"os"
	"testing"
	"time"

	btimer "github.com/charmbracelet/bubbles/timer"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/internal/tui/root"
)

// ---------------------------------------------------------------------------
// TestMain — initialise tui.RootScreen so that resetTimer / skipToNextCycle
// can call PublishMessage without panicking.  We use a large buffered channel
// so the goroutine inside PublishMessage never blocks.
// ---------------------------------------------------------------------------

func TestMain(m *testing.M) {
	systrayCh := make(chan systray.SystrayMsg, 256)
	// Drain the channel in the background so it never fills up.
	go func() {
		for range systrayCh {
		}
	}()

	// A minimal tea.Model that satisfies the interface for root.NewRootScreen.
	tui.RootScreen = root.NewRootScreen(noopModel{}, systrayCh)
	os.Exit(m.Run())
}

// noopModel is a minimal Bubbletea model that does nothing.
type noopModel struct{}

func (noopModel) Init() tea.Cmd                       { return nil }
func (noopModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return noopModel{}, nil }
func (noopModel) View() string                        { return "" }

// ---------------------------------------------------------------------------
// Helper: build a minimal timerScreenModel for unit tests without hitting
// the config / database layer.
// ---------------------------------------------------------------------------

func newTestModel(focused bool, focusMins, breakMins int) timerScreenModel {
	focusDur := time.Duration(focusMins) * time.Minute
	breakDur := time.Duration(breakMins) * time.Minute

	var initialDur time.Duration
	if focused {
		initialDur = focusDur
	} else {
		initialDur = breakDur
	}

	return timerScreenModel{
		keymap:        common.TimerKeymap(),
		timer:         btimer.New(initialDur),
		focused:       focused,
		focusDuration: focusDur,
		breakDuration: breakDur,
		paused:        false,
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
// resetTimer
// ---------------------------------------------------------------------------

func TestResetTimer_WhileFocused_ResetsToFocusDuration(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.passed = 10 * time.Second
	m.paused = true

	result, _ := resetTimer(m)

	if result.timer.Timeout != 25*time.Minute {
		t.Errorf("expected timer.Timeout = 25m, got %v", result.timer.Timeout)
	}
	if result.paused {
		t.Error("expected paused=false after reset")
	}
	if result.passed != 0 {
		t.Errorf("expected passed=0 after reset, got %v", result.passed)
	}
	if !result.focused {
		t.Error("expected focused state to remain unchanged (true) after reset")
	}
}

func TestResetTimer_WhileOnBreak_ResetsToBreakDuration(t *testing.T) {
	m := newTestModel(false, 25, 5)
	m.passed = 2 * time.Minute

	result, _ := resetTimer(m)

	if result.timer.Timeout != 5*time.Minute {
		t.Errorf("expected timer.Timeout = 5m, got %v", result.timer.Timeout)
	}
	if result.focused {
		t.Error("expected focused state to remain unchanged (false) after reset")
	}
}

func TestResetTimer_DoesNotResetChainLength(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.chainLength = 4

	result, _ := resetTimer(m)

	if result.chainLength != 4 {
		t.Errorf("expected chainLength=4 after reset, got %d", result.chainLength)
	}
}

// ---------------------------------------------------------------------------
// skipToNextCycle
// ---------------------------------------------------------------------------

func TestSkipToNextCycle_FromFocus_SwitchesToBreak(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.chainLength = 3
	m.passed = 5 * time.Minute

	result, _ := skipToNextCycle(m)

	if result.focused {
		t.Error("expected focused=false after skipping from focus to break")
	}
	if result.timer.Timeout != 5*time.Minute {
		t.Errorf("expected timer.Timeout = 5m (break), got %v", result.timer.Timeout)
	}
	if result.chainLength != 0 {
		t.Errorf("expected chainLength=0 after skip, got %d", result.chainLength)
	}
	if result.passed != 0 {
		t.Errorf("expected passed=0 after skip, got %v", result.passed)
	}
}

func TestSkipToNextCycle_FromBreak_SwitchesToFocus(t *testing.T) {
	m := newTestModel(false, 25, 5)
	m.chainLength = 2

	result, _ := skipToNextCycle(m)

	if !result.focused {
		t.Error("expected focused=true after skipping from break to focus")
	}
	if result.timer.Timeout != 25*time.Minute {
		t.Errorf("expected timer.Timeout = 25m (focus), got %v", result.timer.Timeout)
	}
	// Skipping the break preserves the chain — it's a signal of deep engagement.
	if result.chainLength != 2 {
		t.Errorf("expected chainLength=2 (preserved) after skip from break, got %d", result.chainLength)
	}
}

// ---------------------------------------------------------------------------
// Chain length (TimeoutMsg handling)
// ---------------------------------------------------------------------------

func TestUpdate_TimeoutMsg_WhileFocused_IncrementsChainAndSwitchesToBreak(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.chainLength = 2

	updatedModel, _ := m.Update(btimer.TimeoutMsg{})
	result := updatedModel.(timerScreenModel)

	if result.chainLength != 3 {
		t.Errorf("expected chainLength=3 after focus timeout, got %d", result.chainLength)
	}
	if result.focused {
		t.Error("expected focused=false after focus timeout (switched to break)")
	}
}

func TestUpdate_TimeoutMsg_WhileOnBreak_DoesNotChangeChainLength(t *testing.T) {
	m := newTestModel(false, 25, 5)
	m.chainLength = 2

	updatedModel, _ := m.Update(btimer.TimeoutMsg{})
	result := updatedModel.(timerScreenModel)

	if result.chainLength != 2 {
		t.Errorf("expected chainLength=2 unchanged after break timeout, got %d", result.chainLength)
	}
	if !result.focused {
		t.Error("expected focused=true after break timeout")
	}
}

func TestUpdate_MultipleTimeoutCycles_ChainLengthAccumulates(t *testing.T) {
	m := newTestModel(true, 25, 5)

	// Cycle 1: focus timeout → chainLength becomes 1
	m1, _ := m.Update(btimer.TimeoutMsg{})
	r1 := m1.(timerScreenModel)
	if r1.chainLength != 1 {
		t.Errorf("cycle 1: expected chainLength=1, got %d", r1.chainLength)
	}

	// Cycle 2: break timeout → back to focus, chainLength stays 1
	m2, _ := r1.Update(btimer.TimeoutMsg{})
	r2 := m2.(timerScreenModel)
	if r2.chainLength != 1 {
		t.Errorf("cycle 2 (after break): expected chainLength=1, got %d", r2.chainLength)
	}

	// Cycle 3: focus timeout → chainLength becomes 2
	m3, _ := r2.Update(btimer.TimeoutMsg{})
	r3 := m3.(timerScreenModel)
	if r3.chainLength != 2 {
		t.Errorf("cycle 3: expected chainLength=2, got %d", r3.chainLength)
	}
}

func TestSkipToNextCycle_ResetsChainLength(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.chainLength = 5

	result, _ := skipToNextCycle(m)

	if result.chainLength != 0 {
		t.Errorf("expected chainLength=0 after skip, got %d", result.chainLength)
	}
}

// ---------------------------------------------------------------------------
// Break activity selection
// ---------------------------------------------------------------------------

func TestUpdate_TimeoutMsg_WhileFocused_SetsBreakActivity(t *testing.T) {
	m := newTestModel(true, 25, 5)

	updatedModel, _ := m.Update(btimer.TimeoutMsg{})
	result := updatedModel.(timerScreenModel)

	if result.breakActivity == "" {
		t.Error("expected breakActivity to be set after focus session ends")
	}

	found := false
	for _, a := range breakActivities {
		if result.breakActivity == a {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("breakActivity %q is not in the breakActivities list", result.breakActivity)
	}
}

func TestBreakActivities_NotEmpty(t *testing.T) {
	if len(breakActivities) == 0 {
		t.Error("breakActivities must not be empty")
	}
}

func TestBreakActivities_AllNonEmpty(t *testing.T) {
	for i, a := range breakActivities {
		if a == "" {
			t.Errorf("breakActivities[%d] is empty", i)
		}
	}
}

// ---------------------------------------------------------------------------
// pauseTimer / resumeTimer
// ---------------------------------------------------------------------------

func TestPauseTimer_UnpausedToPaused(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.paused = false

	result, _ := pauseTimer(m)

	if !result.paused {
		t.Error("expected paused=true after pauseTimer call")
	}
	if result.timer.Timeout != 25*time.Minute {
		t.Errorf("expected timer.Timeout = 25m after pause, got %v", result.timer.Timeout)
	}
}

func TestResumeTimer_PausedToResumed(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.paused = true

	result, _ := resumeTimer(m)

	if result.paused {
		t.Error("expected paused=false after resumeTimer call")
	}
}

func TestPauseTimer_WhileOnBreak(t *testing.T) {
	m := newTestModel(false, 25, 5)
	m.paused = false
	m.timer = btimer.New(5 * time.Minute)

	result, _ := pauseTimer(m)

	if !result.paused {
		t.Error("expected paused=true after pausing on break")
	}
	if result.timer.Timeout != 5*time.Minute {
		t.Errorf("expected break timer timeout 5m preserved, got %v", result.timer.Timeout)
	}
}

func TestPauseResume_RestoresOriginalState(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.paused = false

	r1, _ := pauseTimer(m)
	r2, _ := resumeTimer(r1)

	if r2.paused {
		t.Error("expected paused=false after pause then resume")
	}
}

// ---------------------------------------------------------------------------
// space key (toggle pause/resume) — key binding round-trip via Update
// ---------------------------------------------------------------------------

func TestUpdate_SpaceKey_PausesWhenRunning(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.paused = false

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}
	updatedModel, _ := m.Update(msg)
	result := updatedModel.(timerScreenModel)

	if !result.paused {
		t.Error("expected paused=true after pressing space when running")
	}
}

func TestUpdate_SpaceKey_ResumesWhenPaused(t *testing.T) {
	m := newTestModel(true, 25, 5)
	m.paused = true

	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}
	updatedModel, _ := m.Update(msg)
	result := updatedModel.(timerScreenModel)

	if result.paused {
		t.Error("expected paused=false after pressing space when paused")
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
	got := dailyGoalFrom(0)
	if got != 4 {
		t.Errorf("dailyGoalFrom(0) = %d, want 4 (fallback)", got)
	}
}

func TestDailyGoalFrom_NegativeWeeklyGoal_FallsBackToFour(t *testing.T) {
	got := dailyGoalFrom(-10)
	if got != 4 {
		t.Errorf("dailyGoalFrom(-10) = %d, want 4 (fallback)", got)
	}
}

func TestDailyGoalFrom_WeeklyGoalOfFour_FallsBackToFour(t *testing.T) {
	// 4 / 5 = 0 in integer division, so fallback to 4.
	got := dailyGoalFrom(4)
	if got != 4 {
		t.Errorf("dailyGoalFrom(4) = %d, want 4 (fallback because 4/5=0)", got)
	}
}
