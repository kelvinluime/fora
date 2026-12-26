package main_menu

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// A narrow terminal shouldn't make any line of the menu screen wider than the
// terminal itself — that's what makes the terminal soft-wrap a line and
// corrupt the whole frame (see the header-overflow fix in internal/tui/common).
func TestMainMenuViewNeverExceedsWidth(t *testing.T) {
	for _, width := range []int{100, 60, 40, 30} {
		m := mainMenuScreenModel{
			delegateKeys:    newDelegateKeyMap(),
			width:           width,
			height:          30,
			weeklyCompleted: 8,
			weeklyGoal:      15,
			dailyCompleted:  0,
			currentStreak:   12,
			yearTotal:       480,
		}

		for _, line := range strings.Split(m.View(), "\n") {
			if got := lipgloss.Width(line); got > width {
				t.Errorf("width=%d: line %q has width %d", width, line, got)
			}
		}
	}
}

// The weekly-progress line drops its trailing stats rather than wrapping when
// the terminal is too narrow to fit all of them.
func TestRenderNewWeeklyProgressFitsWidth(t *testing.T) {
	for _, width := range []int{80, 50, 30, 15} {
		line := renderNewWeeklyProgress(8, 15, 0, width)
		if got := lipgloss.Width(line); got > width {
			t.Errorf("width=%d: renderNewWeeklyProgress width=%d, line=%q", width, got, line)
		}
	}
}
