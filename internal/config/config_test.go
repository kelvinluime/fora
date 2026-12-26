package config_test

import (
	"os"
	"testing"

	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
)

func withTempHome(t *testing.T, fn func()) {
	t.Helper()
	oldHome := os.Getenv("HOME")
	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)
	defer func() {
		os.Setenv("HOME", oldHome)
		db.ResetPool() // ensure the next test gets a fresh pool pointed at its own temp dir
	}()
	os.MkdirAll(tmpDir+"/.fora", 0755)
	db.ResetPool() // reset before init so getPool() picks up the new HOME
	if err := db.CreateTablesIfNotExist(); err != nil {
		t.Fatalf("CreateTablesIfNotExist: %v", err)
	}
	fn()
}

func TestFocusAndBreakDuration(t *testing.T) {
	withTempHome(t, func() {
		d, err := config.GetFocusTimerDuration()
		if err != nil || d != 25 {
			t.Fatalf("expected default focus duration 25, got %d, err %v", d, err)
		}
		if err := config.SetFocusTimerDuration(30); err != nil {
			t.Fatalf("SetFocusTimerDuration: %v", err)
		}
		d, err = config.GetFocusTimerDuration()
		if err != nil || d != 30 {
			t.Fatalf("expected 30, got %d, err %v", d, err)
		}

		b, err := config.GetBreakTimerDuration()
		if err != nil || b != 5 {
			t.Fatalf("expected default break duration 5, got %d, err %v", b, err)
		}
		if err := config.SetBreakTimerDuration(10); err != nil {
			t.Fatalf("SetBreakTimerDuration: %v", err)
		}
		b, err = config.GetBreakTimerDuration()
		if err != nil || b != 10 {
			t.Fatalf("expected 10, got %d, err %v", b, err)
		}
	})
}

// TestConfigTieBreaksOnRowidNotJustTimestamp reproduces the active-timer
// marker (and any other config value read via queryConfig) intermittently
// reverting to a stale value. The config table has no unique constraint on
// key, so every Set* call is a plain INSERT rather than a real replace, and
// "most recent" is decided by ORDER BY created_at DESC — but created_at has
// only second resolution, so two writes to the same key within the same
// second tie on it. Without a deterministic tie-break, which of the tied
// rows comes back is unspecified — this could silently resurface an older
// value instead of the one actually written last.
func TestConfigTieBreaksOnRowidNotJustTimestamp(t *testing.T) {
	withTempHome(t, func() {
		// Insert directly with an identical, explicit created_at so both
		// rows tie regardless of real wall-clock timing — simulating two
		// writes landing within the same second.
		if _, err := db.ExecuteQuery(
			"INSERT INTO config (key, value, created_at) VALUES ('active_timer_card_id', 'cardA', '2026-01-01 00:00:00')",
		); err != nil {
			t.Fatalf("insert cardA: %v", err)
		}
		if _, err := db.ExecuteQuery(
			"INSERT INTO config (key, value, created_at) VALUES ('active_timer_card_id', 'cardB', '2026-01-01 00:00:00')",
		); err != nil {
			t.Fatalf("insert cardB: %v", err)
		}

		if got := config.GetActiveTimerCardID(); got != "cardB" {
			t.Fatalf("expected the later write (cardB) to win a same-timestamp tie, got %q", got)
		}
	})
}

// TestCurrentBoardIdIsPerMode locks in that local mode and Trello mode track
// their current board separately, so toggling modes doesn't leave the cards
// screen pointed at the other mode's board id.
func TestCurrentBoardIdIsPerMode(t *testing.T) {
	withTempHome(t, func() {
		mustGet := func() string {
			id, err := config.GetCurrentBoardId()
			if err != nil {
				t.Fatalf("GetCurrentBoardId: %v", err)
			}
			return id
		}

		// Trello mode (default).
		if err := config.SetCurrentBoardId("trello-1"); err != nil {
			t.Fatalf("SetCurrentBoardId(trello): %v", err)
		}
		if got := mustGet(); got != "trello-1" {
			t.Fatalf("trello mode: got %q, want trello-1", got)
		}

		// Switch to local mode: its board is independent and unset.
		if err := config.SetLocalMode(true); err != nil {
			t.Fatalf("SetLocalMode(true): %v", err)
		}
		if got := mustGet(); got != "" {
			t.Fatalf("local mode with no local board: got %q, want empty", got)
		}
		if err := config.SetCurrentBoardId("local-9"); err != nil {
			t.Fatalf("SetCurrentBoardId(local): %v", err)
		}
		if got := mustGet(); got != "local-9" {
			t.Fatalf("local mode: got %q, want local-9", got)
		}

		// Back to Trello mode: its board is still what it was.
		if err := config.SetLocalMode(false); err != nil {
			t.Fatalf("SetLocalMode(false): %v", err)
		}
		if got := mustGet(); got != "trello-1" {
			t.Fatalf("trello mode after round trip: got %q, want trello-1", got)
		}
	})
}

// TestSetCurrentBoardIdReplaces locks in that SetCurrentBoardId overwrites
// rather than appending a row per call.
func TestSetCurrentBoardIdReplaces(t *testing.T) {
	withTempHome(t, func() {
		for _, id := range []string{"a", "b", "c"} {
			if err := config.SetCurrentBoardId(id); err != nil {
				t.Fatalf("SetCurrentBoardId(%q): %v", id, err)
			}
		}

		rows, err := db.Query("SELECT COUNT(*) FROM config WHERE key = 'current_board_id'")
		if err != nil {
			t.Fatalf("count: %v", err)
		}
		var n int
		if rows.Next() {
			_ = rows.Scan(&n)
		}
		rows.Close()
		if n != 1 {
			t.Fatalf("expected exactly 1 current_board_id row after 3 writes, got %d", n)
		}

		id, _ := config.GetCurrentBoardId()
		if id != "c" {
			t.Fatalf("expected latest value c, got %q", id)
		}
	})
}

func TestCachedTimerState(t *testing.T) {
	withTempHome(t, func() {
		d, f, err := config.GetCachedTimerState()
		if err != nil || d != 0 || !f {
			t.Fatalf("expected default 0,true got %d,%v err %v", d, f, err)
		}
		if err := config.SetCachedTimerState(42, false); err != nil {
			t.Fatalf("SetCachedTimerState: %v", err)
		}
		d, f, err = config.GetCachedTimerState()
		if err != nil || d != 42 || f {
			t.Fatalf("expected 42,false got %d,%v err %v", d, f, err)
		}
	})
}
