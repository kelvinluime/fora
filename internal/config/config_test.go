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
