package common

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/styles"
)

// A long, ANSI-styled right side (long card title + board crumb) shouldn't
// push the header line past the terminal width — that overflow is what makes
// the terminal soft-wrap the line and corrupt the whole frame.
func TestHeaderFitsWidth(t *testing.T) {
	right := styles.DMutedStyle.Render("⏱ 24:12 (paused) · An example card title that is too long…") +
		" " + styles.DMutedStyle.Render("⌂ Example Board") + "  "

	for _, width := range []int{80, 60, 40, 30, 20} {
		header := Header("menu", right, width)
		firstLine, _, _ := strings.Cut(header, "\n")
		if got := lipgloss.Width(firstLine); got > width {
			t.Errorf("width=%d: header line width=%d exceeds terminal width", width, got)
		}
	}
}

// When there's no room left for the right side at all (left content alone
// already fills the width), it's dropped entirely rather than forced in.
func TestHeaderDropsRightWhenNoRoom(t *testing.T) {
	right := styles.DMutedStyle.Render("⌂ Example Board")
	header := Header("menu", right, 1)
	firstLine, _, _ := strings.Cut(header, "\n")
	if strings.Contains(firstLine, "Example Board") {
		t.Errorf("expected right side to be dropped at width=1, got %q", firstLine)
	}
}

// RenderFrame must clamp every line before lipgloss's own Width() constraint
// sees it. lipgloss word-wraps (rather than truncates) any line still wider
// than the target width, which silently adds an extra line to the block —
// on a real terminal that overflows the fixed-height alt-screen and scrolls
// everything above it (including the header) off the top. This reproduces
// the exact failure: a bottom key bar one cell too wide for the frame.
func TestRenderFrameNeverGrowsLineCount(t *testing.T) {
	width, height := 45, 10
	content := strings.Join([]string{
		"line one",
		" ↑↓ move  enter open  1-4 jump  q quit  ? help", // 46 cells wide, 1 over
		"line three",
	}, "\n")

	out := RenderFrame(content, width, height)

	for _, line := range strings.Split(out, "\n") {
		if got := lipgloss.Width(line); got > width {
			t.Errorf("line %q has width %d, want <= %d", line, got, width)
		}
	}
	if got := strings.Count(out, "\n") + 1; got != height {
		t.Errorf("RenderFrame(%q, %d, %d) produced %d lines, want %d", content, width, height, got, height)
	}
}

// withTempHome keeps the session controller's config writes off the real
// ~/.fora. Mirrors the helper in internal/config/config_test.go.
func withTempHome(t *testing.T, fn func()) {
	t.Helper()
	oldHome := os.Getenv("HOME")
	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)
	defer func() {
		os.Setenv("HOME", oldHome)
		db.ResetPool()
	}()
	os.MkdirAll(tmpDir+"/.fora", 0755)
	db.ResetPool()
	if err := db.CreateTablesIfNotExist(); err != nil {
		t.Fatalf("CreateTablesIfNotExist: %v", err)
	}
	fn()
}

// A stopped clock reads as "paused" whichever way it stopped — the user never
// sees the held/paused distinction, only whether the number is moving.
func TestActiveTimerStrLabelsAnyStoppedClockAsPaused(t *testing.T) {
	withTempHome(t, func() {
		session.Default.Start("card1", "Task 1", "board1", "Board 1") // starts paused
		session.Default.SetCounting(false)
		if got := ActiveTimerStr(); !strings.Contains(got, "(paused)") {
			t.Errorf("paused and held, got %q", got)
		}

		session.Default.Resume() // held only
		if got := ActiveTimerStr(); !strings.Contains(got, "(paused)") {
			t.Errorf("held should read as paused, got %q", got)
		}

		session.Default.SetCounting(true)
		if got := ActiveTimerStr(); strings.Contains(got, "(paused)") {
			t.Errorf("a counting clock should carry no marker, got %q", got)
		}
	})
}

// The controls a screen advertises have to match what the keys can do: a held
// clock can't be paused, reset or skipped from there.
func TestSessionKeyHintsDropControlsWhileHeld(t *testing.T) {
	withTempHome(t, func() {
		session.Default.Start("card1", "Task 1", "board1", "Board 1")

		session.Default.SetCounting(true)
		if got := strings.Join(SessionKeyHints(), " "); !strings.Contains(got, "pause") {
			t.Errorf("expected pause offered while counting, got %q", got)
		}

		session.Default.SetCounting(false)
		if got := strings.Join(SessionKeyHints(), " "); strings.Contains(got, "pause") {
			t.Errorf("expected no pause hint while held, got %q", got)
		}
	})
}
