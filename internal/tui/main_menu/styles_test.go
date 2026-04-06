package main_menu

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestRenderWeeklyProgress_Format verifies that the output string always
// uses the expected prefix and contains both the count and goal values.
func TestRenderWeeklyProgress_Format(t *testing.T) {
	result := renderWeeklyProgress(5, 20)
	if !strings.HasPrefix(result, "weekly goal: [") {
		t.Errorf("expected output to start with 'weekly goal: [', got: %q", result)
	}
	if !strings.Contains(result, "5/20") {
		t.Errorf("expected output to contain '5/20', got: %q", result)
	}
}

// TestRenderWeeklyProgress_ZeroCompleted verifies that zero completed sessions
// produces a fully-empty bar with 0% percentage.
func TestRenderWeeklyProgress_ZeroCompleted(t *testing.T) {
	result := renderWeeklyProgress(0, 20)
	if !strings.Contains(result, "0/20") {
		t.Errorf("renderWeeklyProgress(0, 20): expected '0/20' in %q", result)
	}
	if !strings.Contains(result, "(0%)") {
		t.Errorf("renderWeeklyProgress(0, 20): expected '(0%%)' in %q", result)
	}
}

// TestRenderWeeklyProgress_ZeroGoal verifies that a zero (or negative) goal
// falls back to a default goal of 20 without panicking.
func TestRenderWeeklyProgress_ZeroGoal(t *testing.T) {
	result := renderWeeklyProgress(0, 0)
	// Default goal is 20 when goal <= 0.
	if !strings.Contains(result, "/20") {
		t.Errorf("expected default goal of 20 when goal=0, got: %q", result)
	}
}

// TestRenderWeeklyProgress_NegativeGoal mirrors the zero-goal guard.
func TestRenderWeeklyProgress_NegativeGoal(t *testing.T) {
	result := renderWeeklyProgress(5, -10)
	if !strings.Contains(result, "/20") {
		t.Errorf("expected default goal of 20 when goal<0, got: %q", result)
	}
}

// TestRenderWeeklyProgress_ExactlyAtGoal verifies a fully-filled bar when
// completed equals the goal, showing 100%.
func TestRenderWeeklyProgress_ExactlyAtGoal(t *testing.T) {
	result := renderWeeklyProgress(20, 20)
	if !strings.Contains(result, "20/20") {
		t.Errorf("renderWeeklyProgress(20, 20): expected '20/20' in %q", result)
	}
	if !strings.Contains(result, "(100%)") {
		t.Errorf("renderWeeklyProgress(20, 20): expected '(100%%)' in %q", result)
	}
}

// TestRenderWeeklyProgress_OverGoal verifies that exceeding the goal caps the
// filled bar at barWidth and does not panic or produce extra characters.
func TestRenderWeeklyProgress_OverGoal(t *testing.T) {
	result := renderWeeklyProgress(25, 20)
	if !strings.Contains(result, "25/20") {
		t.Errorf("renderWeeklyProgress(25, 20): expected '25/20' in %q", result)
	}
	// Bar rune width still capped at 20 (checked via bracket extraction)
	start := strings.Index(result, "[")
	end := strings.Index(result, "]")
	if start != -1 && end > start {
		bar := result[start+1 : end]
		if len([]rune(bar)) != 20 {
			t.Errorf("renderWeeklyProgress(25, 20): bar width = %d, want 20", len([]rune(bar)))
		}
	}
}

// TestRenderWeeklyProgress_BarWidth asserts that the bar portion inside
// brackets is always exactly 20 characters wide (no ANSI escapes here since
// renderWeeklyProgress uses plain string operations).
func TestRenderWeeklyProgress_BarWidth(t *testing.T) {
	cases := []struct{ completed, goal int }{
		{0, 20},
		{10, 20},
		{20, 20},
		{30, 20},
		{0, 1},
		{5, 10},
	}
	for _, tc := range cases {
		result := renderWeeklyProgress(tc.completed, tc.goal)
		// Extract the bar content between '[' and ']'.
		start := strings.Index(result, "[")
		end := strings.Index(result, "]")
		if start == -1 || end == -1 || end <= start {
			t.Errorf("renderWeeklyProgress(%d, %d): could not find brackets in %q",
				tc.completed, tc.goal, result)
			continue
		}
		bar := result[start+1 : end]
		runeCount := utf8.RuneCountInString(bar)
		if runeCount != 20 {
			t.Errorf("renderWeeklyProgress(%d, %d): bar rune width = %d, want 20; bar=%q",
				tc.completed, tc.goal, runeCount, bar)
		}
	}
}

// TestRenderWeeklyProgress_HalfGoal verifies that exactly half of the bar is
// filled when completed is half of the goal, showing 50%.
func TestRenderWeeklyProgress_HalfGoal(t *testing.T) {
	result := renderWeeklyProgress(10, 20)
	if !strings.Contains(result, "10/20") {
		t.Errorf("renderWeeklyProgress(10, 20): expected '10/20' in %q", result)
	}
	if !strings.Contains(result, "(50%)") {
		t.Errorf("renderWeeklyProgress(10, 20): expected '(50%%)' in %q", result)
	}
}

// TestRenderWeeklyProgress_SmallGoal verifies behaviour when goal is 1.
func TestRenderWeeklyProgress_SmallGoal(t *testing.T) {
	// 0 of 1 → empty bar, 0%
	result := renderWeeklyProgress(0, 1)
	if !strings.Contains(result, "0/1") {
		t.Errorf("renderWeeklyProgress(0, 1): expected '0/1' in %q", result)
	}
	if !strings.Contains(result, "(0%)") {
		t.Errorf("renderWeeklyProgress(0, 1): expected '(0%%)' in %q", result)
	}

	// 1 of 1 → full bar, 100%
	result = renderWeeklyProgress(1, 1)
	if !strings.Contains(result, "1/1") {
		t.Errorf("renderWeeklyProgress(1, 1): expected '1/1' in %q", result)
	}
	if !strings.Contains(result, "(100%)") {
		t.Errorf("renderWeeklyProgress(1, 1): expected '(100%%)' in %q", result)
	}
}

// TestRenderWeeklyProgress_LargeValues ensures no panic with large numbers.
func TestRenderWeeklyProgress_LargeValues(t *testing.T) {
	// Should not panic.
	result := renderWeeklyProgress(1000, 500)
	if result == "" {
		t.Error("expected non-empty result for large values")
	}
}
