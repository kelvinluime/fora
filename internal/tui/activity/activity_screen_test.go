package activity

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// cellChar
// ---------------------------------------------------------------------------

// Tests use dailyTarget=6 (goal 30, ceil(30/5)=6).
// Thresholds: t1=2, t2=4 → L1: 1-2, L2: 3-4, L3: 5-6, L4: 7+

func TestCellChar_ZeroCount_ReturnsEmpty(t *testing.T) {
	got := cellChar(0, 6)
	if got != heatmapEmpty {
		t.Errorf("cellChar(0, 6) = %q, want heatmapEmpty", got)
	}
}

func TestCellChar_L1_BelowFirstThird(t *testing.T) {
	for _, count := range []int{1, 2} {
		got := cellChar(count, 6)
		if got != heatmapL1 {
			t.Errorf("cellChar(%d, 6) = %q, want heatmapL1", count, got)
		}
	}
}

func TestCellChar_L2_BelowTwoThirds(t *testing.T) {
	for _, count := range []int{3, 4} {
		got := cellChar(count, 6)
		if got != heatmapL2 {
			t.Errorf("cellChar(%d, 6) = %q, want heatmapL2", count, got)
		}
	}
}

func TestCellChar_L3_AtTarget(t *testing.T) {
	for _, count := range []int{5, 6} {
		got := cellChar(count, 6)
		if got != heatmapL3 {
			t.Errorf("cellChar(%d, 6) = %q, want heatmapL3", count, got)
		}
	}
}

func TestCellChar_L4_AboveTarget(t *testing.T) {
	for _, count := range []int{7, 100} {
		got := cellChar(count, 6)
		if got != heatmapL4 {
			t.Errorf("cellChar(%d, 6) = %q, want heatmapL4", count, got)
		}
	}
}

// Empty level is distinct from all non-empty levels.
func TestCellChar_EmptyIsDistinct(t *testing.T) {
	empty := cellChar(0, 6)
	for _, count := range []int{1, 3, 5, 7} {
		if cellChar(count, 6) == empty {
			t.Errorf("cellChar(%d, 6) should differ from empty", count)
		}
	}
}

// Small target (dailyTarget=2): L1=1, L2=1(same), L3=2, L4=3+
func TestCellChar_SmallTarget(t *testing.T) {
	if got := cellChar(0, 2); got != heatmapEmpty {
		t.Errorf("cellChar(0, 2) = %q, want heatmapEmpty", got)
	}
	if got := cellChar(1, 2); got != heatmapL2 {
		t.Errorf("cellChar(1, 2) = %q, want heatmapL2", got)
	}
	if got := cellChar(2, 2); got != heatmapL3 {
		t.Errorf("cellChar(2, 2) = %q, want heatmapL3", got)
	}
	if got := cellChar(3, 2); got != heatmapL4 {
		t.Errorf("cellChar(3, 2) = %q, want heatmapL4", got)
	}
}

func TestHeatmapThresholds(t *testing.T) {
	tests := []struct {
		target     int
		wantT1, wantT2 int
	}{
		{1, 0, 0},
		{2, 1, 1},
		{3, 1, 2},
		{6, 2, 4},
		{9, 3, 6},
		{12, 4, 8},
	}
	for _, tt := range tests {
		t1, t2 := heatmapThresholds(tt.target)
		if t1 != tt.wantT1 || t2 != tt.wantT2 {
			t.Errorf("heatmapThresholds(%d) = (%d, %d), want (%d, %d)", tt.target, t1, t2, tt.wantT1, tt.wantT2)
		}
	}
}

// ---------------------------------------------------------------------------
// renderWeeklyDigest (via activityScreenModel helper)
// ---------------------------------------------------------------------------

func newScreenWithStats(stats *ActivityStats) activityScreenModel {
	m := NewActivityScreen()
	m.loading = false
	m.stats = stats
	return m
}

// renderWeeklyDigest returns empty string when stats is nil.
func TestRenderWeeklyDigest_NilStats_ReturnsEmpty(t *testing.T) {
	m := NewActivityScreen()
	m.stats = nil
	got := m.renderWeeklyDigest()
	if got != "" {
		t.Errorf("expected empty string for nil stats, got %q", got)
	}
}

// renderWeeklyDigest returns empty string when both weeks have zero sessions.
func TestRenderWeeklyDigest_BothWeeksZero_ReturnsEmptyState(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 0,
		PrevWeekSessions: 0,
	})
	got := m.renderWeeklyDigest()
	// When there is no data, the empty state prompt should be shown.
	if !strings.Contains(got, "complete your first session") {
		t.Errorf("expected empty-state prompt, got %q", got)
	}
}

// renderWeeklyDigest shows "Last 7 days" header when there is data.
func TestRenderWeeklyDigest_WithLastWeekSessions_ShowsHeader(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 5,
		PrevWeekSessions: 3,
		LastWeekSeconds:  3600,
	})
	got := m.renderWeeklyDigest()
	if !strings.Contains(got, "Last 7 days") {
		t.Errorf("expected 'Last 7 days' header, got %q", got)
	}
}

// When LastWeekSessions > PrevWeekSessions, a positive delta is shown.
func TestRenderWeeklyDigest_PositiveDelta_ShowsArrowUp(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 8,
		PrevWeekSessions: 5,
		LastWeekSeconds:  7200,
	})
	got := m.renderWeeklyDigest()
	if !strings.Contains(got, "+3") {
		t.Errorf("expected '+3' positive delta in output, got %q", got)
	}
}

// When LastWeekSessions == PrevWeekSessions, no delta indicator should appear.
func TestRenderWeeklyDigest_ZeroDelta_NoIndicator(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 5,
		PrevWeekSessions: 5,
		LastWeekSeconds:  3600,
	})
	got := m.renderWeeklyDigest()
	// No "+" and no "fewer" text for zero delta.
	if strings.Contains(got, "↑") {
		t.Errorf("unexpected upward delta indicator when delta=0, got %q", got)
	}
	if strings.Contains(got, "fewer") {
		t.Errorf("unexpected 'fewer' text when delta=0, got %q", got)
	}
}

// When LastWeekSessions < PrevWeekSessions, a negative delta ("fewer") is shown.
func TestRenderWeeklyDigest_NegativeDelta_ShowsFewer(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 3,
		PrevWeekSessions: 7,
		LastWeekSeconds:  1800,
	})
	got := m.renderWeeklyDigest()
	if !strings.Contains(got, "fewer") {
		t.Errorf("expected 'fewer' for negative delta, got %q", got)
	}
}

// Best day line is present when LastWeekBestDay is set.
func TestRenderWeeklyDigest_WithBestDay_ShowsBestDay(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions:     5,
		PrevWeekSessions:     0,
		LastWeekBestDay:      "Wednesday",
		LastWeekBestDayCount: 3,
	})
	got := m.renderWeeklyDigest()
	if !strings.Contains(got, "Wednesday") {
		t.Errorf("expected best day 'Wednesday' in output, got %q", got)
	}
	if !strings.Contains(got, "3 sessions") {
		t.Errorf("expected '3 sessions' best day count in output, got %q", got)
	}
}

// No best day line when LastWeekBestDay is empty.
func TestRenderWeeklyDigest_EmptyBestDay_NoBestDayLine(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 5,
		PrevWeekSessions: 0,
		LastWeekBestDay:  "",
	})
	got := m.renderWeeklyDigest()
	if strings.Contains(got, "best day") {
		t.Errorf("unexpected 'best day' line when LastWeekBestDay is empty, got %q", got)
	}
}

// Top task is shown when LastWeekTopTask is set.
func TestRenderWeeklyDigest_WithTopTask_ShowsTask(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions:     5,
		PrevWeekSessions:     0,
		LastWeekTopTask:      "Fix authentication bug",
		LastWeekTopTaskCount: 4,
	})
	got := m.renderWeeklyDigest()
	if !strings.Contains(got, "Fix authentication bug") {
		t.Errorf("expected top task name in output, got %q", got)
	}
	if !strings.Contains(got, "4 sessions") {
		t.Errorf("expected '4 sessions' top task count in output, got %q", got)
	}
}

// Long task names are truncated to 42 chars + "...".
func TestRenderWeeklyDigest_LongTopTask_Truncated(t *testing.T) {
	longTask := "This is a very long task name that exceeds forty five characters easily"
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions:     5,
		PrevWeekSessions:     0,
		LastWeekTopTask:      longTask,
		LastWeekTopTaskCount: 2,
	})
	got := m.renderWeeklyDigest()
	if !strings.Contains(got, "...") {
		t.Errorf("expected '...' for long task name truncation, got %q", got)
	}
	// Should contain first 42 chars, not the full string.
	if strings.Contains(got, longTask) {
		t.Errorf("expected task to be truncated, but full task name appeared in output")
	}
}

// No top task line when LastWeekTopTask is empty.
func TestRenderWeeklyDigest_EmptyTopTask_NoTopTaskLine(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 5,
		PrevWeekSessions: 0,
		LastWeekTopTask:  "",
	})
	got := m.renderWeeklyDigest()
	if strings.Contains(got, "top task") {
		t.Errorf("unexpected 'top task' line when LastWeekTopTask is empty, got %q", got)
	}
}

// Only PrevWeekSessions > 0 is enough to trigger the digest.
func TestRenderWeeklyDigest_OnlyPrevWeek_ShowsHeader(t *testing.T) {
	m := newScreenWithStats(&ActivityStats{
		LastWeekSessions: 0,
		PrevWeekSessions: 4,
	})
	got := m.renderWeeklyDigest()
	if !strings.Contains(got, "Last 7 days") {
		t.Errorf("expected 'Last 7 days' header when only PrevWeekSessions > 0, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// renderStats (flow & distraction summary line)
// ---------------------------------------------------------------------------

// renderStats includes streak, best streak, and best week fields.
func TestRenderStats_ContainsExpectedFields(t *testing.T) {
	got := renderStats(5, 10, 3, 0)

	checks := []string{"streak", "best", "best week"}
	for _, s := range checks {
		if !strings.Contains(got, s) {
			t.Errorf("renderStats output missing field %q: %q", s, got)
		}
	}
}

// renderStats: streak value appears in output.
func TestRenderStats_StreakValue(t *testing.T) {
	got := renderStats(7, 14, 0, 0)
	if !strings.Contains(got, "7 days") {
		t.Errorf("expected '7 days' in streak output, got %q", got)
	}
	if !strings.Contains(got, "14 days") {
		t.Errorf("expected '14 days' in best streak output, got %q", got)
	}
}

// renderStats: best week value appears in output.
func TestRenderStats_BestWeekValue(t *testing.T) {
	got := renderStats(0, 0, 12, 0)
	if !strings.Contains(got, "12") {
		t.Errorf("expected best week count '12' in output, got %q", got)
	}
}

// renderStats: zero values display without error.
func TestRenderStats_ZeroValues(t *testing.T) {
	got := renderStats(0, 0, 0, 0)
	if !strings.Contains(got, "streak") {
		t.Errorf("expected 'streak' in output, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// formatDuration (tested via existing commands_test.go; extra edge cases here)
// ---------------------------------------------------------------------------

// Exactly one hour.
func TestFormatDuration_ExactlyOneHour(t *testing.T) {
	got := formatDuration(3600)
	if got != "1h 0m" {
		t.Errorf("formatDuration(3600) = %q, want %q", got, "1h 0m")
	}
}

// Zero seconds.
func TestFormatDuration_Zero(t *testing.T) {
	got := formatDuration(0)
	if got != "0m" {
		t.Errorf("formatDuration(0) = %q, want %q", got, "0m")
	}
}
