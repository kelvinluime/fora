package activity

import (
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// calcCurrentStreak
// ---------------------------------------------------------------------------

func TestCalcCurrentStreak_Empty(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	streak := calcCurrentStreak(map[string]int{}, today, todayStr)
	if streak != 0 {
		t.Errorf("expected streak 0 for empty counts, got %d", streak)
	}
}

func TestCalcCurrentStreak_OnlyToday(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	counts := map[string]int{todayStr: 2}
	streak := calcCurrentStreak(counts, today, todayStr)
	if streak != 1 {
		t.Errorf("expected streak 1 when only today has sessions, got %d", streak)
	}
}

func TestCalcCurrentStreak_ConsecutiveDaysEndingToday(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	counts := map[string]int{
		"2024-01-13": 1,
		"2024-01-14": 3,
		"2024-01-15": 2,
	}
	streak := calcCurrentStreak(counts, today, todayStr)
	if streak != 3 {
		t.Errorf("expected streak 3 for 3 consecutive days ending today, got %d", streak)
	}
}

// When today has no sessions the function allows starting from yesterday.
func TestCalcCurrentStreak_NoSessionsTodayFallsBackToYesterday(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	counts := map[string]int{
		"2024-01-13": 1,
		"2024-01-14": 2,
		// No entry for today (2024-01-15)
	}
	streak := calcCurrentStreak(counts, today, todayStr)
	if streak != 2 {
		t.Errorf("expected streak 2 (yesterday + day before), got %d", streak)
	}
}

// A gap in the sequence should stop the streak at the contiguous tail.
func TestCalcCurrentStreak_GapBreaksStreak(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	counts := map[string]int{
		"2024-01-10": 1,
		"2024-01-11": 1,
		// gap: 2024-01-12 missing
		"2024-01-13": 1,
		"2024-01-14": 1,
		"2024-01-15": 1,
	}
	streak := calcCurrentStreak(counts, today, todayStr)
	if streak != 3 {
		t.Errorf("expected streak 3 (gap stops counting), got %d", streak)
	}
}

// Only yesterday has sessions (no today entry, no day before yesterday).
func TestCalcCurrentStreak_OnlyYesterday(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	counts := map[string]int{"2024-01-14": 1}
	streak := calcCurrentStreak(counts, today, todayStr)
	if streak != 1 {
		t.Errorf("expected streak 1 for only yesterday, got %d", streak)
	}
}

// Neither today nor yesterday has sessions.
func TestCalcCurrentStreak_NeitherTodayNorYesterday(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	counts := map[string]int{"2024-01-13": 1}
	streak := calcCurrentStreak(counts, today, todayStr)
	if streak != 0 {
		t.Errorf("expected streak 0 when today and yesterday have no sessions, got %d", streak)
	}
}

// Long streak of 7 consecutive days.
func TestCalcCurrentStreak_LongStreak(t *testing.T) {
	today := date(2024, 1, 15)
	todayStr := today.Format("2006-01-02")
	counts := make(map[string]int)
	for i := 0; i < 7; i++ {
		d := today.AddDate(0, 0, -i)
		counts[d.Format("2006-01-02")] = 1
	}
	streak := calcCurrentStreak(counts, today, todayStr)
	if streak != 7 {
		t.Errorf("expected streak 7 for 7 consecutive days, got %d", streak)
	}
}

// ---------------------------------------------------------------------------
// calcBestStreak
// ---------------------------------------------------------------------------

func TestCalcBestStreak_Empty(t *testing.T) {
	best := calcBestStreak(map[string]int{})
	if best != 0 {
		t.Errorf("expected best streak 0 for empty counts, got %d", best)
	}
}

func TestCalcBestStreak_SingleDay(t *testing.T) {
	best := calcBestStreak(map[string]int{"2024-01-01": 3})
	if best != 1 {
		t.Errorf("expected best streak 1 for single day, got %d", best)
	}
}

func TestCalcBestStreak_AllConsecutive(t *testing.T) {
	counts := map[string]int{
		"2024-01-01": 1,
		"2024-01-02": 2,
		"2024-01-03": 1,
		"2024-01-04": 4,
		"2024-01-05": 1,
	}
	best := calcBestStreak(counts)
	if best != 5 {
		t.Errorf("expected best streak 5 for 5 consecutive days, got %d", best)
	}
}

func TestCalcBestStreak_TwoSeparateStreaks_PicksLonger(t *testing.T) {
	counts := map[string]int{
		// Short streak: 2 days
		"2024-01-01": 1,
		"2024-01-02": 1,
		// gap
		// Long streak: 4 days
		"2024-01-10": 1,
		"2024-01-11": 1,
		"2024-01-12": 1,
		"2024-01-13": 1,
	}
	best := calcBestStreak(counts)
	if best != 4 {
		t.Errorf("expected best streak 4, got %d", best)
	}
}

func TestCalcBestStreak_GapOfOneDayResetsStreak(t *testing.T) {
	counts := map[string]int{
		"2024-01-01": 1,
		"2024-01-02": 1,
		// 2024-01-03 missing
		"2024-01-04": 1,
	}
	best := calcBestStreak(counts)
	if best != 2 {
		t.Errorf("expected best streak 2 (gap resets run), got %d", best)
	}
}

func TestCalcBestStreak_IgnoresDatesWithZeroCount(t *testing.T) {
	// Dates with count == 0 should not contribute to any streak.
	counts := map[string]int{
		"2024-01-01": 1,
		"2024-01-02": 0, // zero — treated as no session
		"2024-01-03": 1,
	}
	best := calcBestStreak(counts)
	// 01-02 has zero sessions so the streak is 1-1 and 3-1, best=1.
	if best != 1 {
		t.Errorf("expected best streak 1 when middle day has 0 sessions, got %d", best)
	}
}

func TestCalcBestStreak_MultipleSessions_SameDay_CountsAsOne(t *testing.T) {
	// Multiple sessions on the same day still count as a single streak day.
	counts := map[string]int{
		"2024-03-01": 5,
		"2024-03-02": 3,
		"2024-03-03": 7,
	}
	best := calcBestStreak(counts)
	if best != 3 {
		t.Errorf("expected best streak 3, got %d", best)
	}
}

func TestCalcBestStreak_LongHistoricalStreak(t *testing.T) {
	counts := make(map[string]int)
	base := date(2023, 6, 1)
	for i := 0; i < 30; i++ {
		d := base.AddDate(0, 0, i)
		counts[d.Format("2006-01-02")] = 1
	}
	best := calcBestStreak(counts)
	if best != 30 {
		t.Errorf("expected best streak 30 for 30 consecutive days, got %d", best)
	}
}

// ---------------------------------------------------------------------------
// formatDuration
// ---------------------------------------------------------------------------

func TestFormatDuration_LessThanOneHour(t *testing.T) {
	tests := []struct {
		secs     int
		expected string
	}{
		{0, "0m"},
		{59, "0m"},
		{60, "1m"},
		{90, "1m"},
		{3599, "59m"},
	}
	for _, tt := range tests {
		got := formatDuration(tt.secs)
		if got != tt.expected {
			t.Errorf("formatDuration(%d) = %q, want %q", tt.secs, got, tt.expected)
		}
	}
}

func TestFormatDuration_OneHourOrMore(t *testing.T) {
	tests := []struct {
		secs     int
		expected string
	}{
		{3600, "1h 0m"},
		{3660, "1h 1m"},
		{7200, "2h 0m"},
		{7320, "2h 2m"},
		{90061, "25h 1m"},
	}
	for _, tt := range tests {
		got := formatDuration(tt.secs)
		if got != tt.expected {
			t.Errorf("formatDuration(%d) = %q, want %q", tt.secs, got, tt.expected)
		}
	}
}

// ---------------------------------------------------------------------------
// colsFromWidth
// ---------------------------------------------------------------------------

func TestColsFromWidth_ZeroOrNegative(t *testing.T) {
	for _, w := range []int{0, -1, -100} {
		got := colsFromWidth(w)
		if got != 12 {
			t.Errorf("colsFromWidth(%d) = %d, want 12 (minimum fallback)", w, got)
		}
	}
}

func TestColsFromWidth_VeryNarrowTerminal(t *testing.T) {
	// With width 20, the formula gives (20-8-4)/3 = 2, which is below the
	// minimum of 12, so it should clamp to 12.
	got := colsFromWidth(20)
	if got != 12 {
		t.Errorf("colsFromWidth(20) = %d, want 12 (minimum clamp)", got)
	}
}

func TestColsFromWidth_NormalTerminal(t *testing.T) {
	// With width 80: (80-8-4)/3 = 22, which is within [12, 52].
	got := colsFromWidth(80)
	if got != 22 {
		t.Errorf("colsFromWidth(80) = %d, want 22", got)
	}
}

func TestColsFromWidth_WideTerminal(t *testing.T) {
	// With width 200: (200-8-4)/3 = 62, which exceeds the maximum of 52.
	got := colsFromWidth(200)
	if got != 52 {
		t.Errorf("colsFromWidth(200) = %d, want 52 (maximum clamp)", got)
	}
}

func TestColsFromWidth_ExactMaximum(t *testing.T) {
	// Width that gives exactly 52: 52*3 + 8 + 4 = 168.
	got := colsFromWidth(168)
	if got != 52 {
		t.Errorf("colsFromWidth(168) = %d, want 52", got)
	}
}

// ---------------------------------------------------------------------------
// daysToMondayFrom
// ---------------------------------------------------------------------------

func TestDaysToMondayFrom(t *testing.T) {
	tests := []struct {
		weekday  time.Weekday
		expected int
	}{
		{time.Monday, 0},
		{time.Tuesday, 1},
		{time.Wednesday, 2},
		{time.Thursday, 3},
		{time.Friday, 4},
		{time.Saturday, 5},
		{time.Sunday, 6},
	}
	for _, tt := range tests {
		// Find a date that falls on tt.weekday.
		base := date(2024, 1, 1) // Monday
		offset := int(tt.weekday) - int(time.Monday)
		if offset < 0 {
			offset += 7
		}
		d := base.AddDate(0, 0, offset)
		got := daysToMondayFrom(d)
		if got != tt.expected {
			t.Errorf("daysToMondayFrom(%v) = %d, want %d", tt.weekday, got, tt.expected)
		}
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// date is a convenience constructor that returns a UTC midnight time value.
func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
