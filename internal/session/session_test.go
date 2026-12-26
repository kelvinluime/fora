package session

import (
	"os"
	"testing"
	"time"

	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/systray"
)

// withTempHome redirects HOME (and resets the shared db pool) for the duration
// of fn, so controller methods that persist state (config.Set*, focus-session
// inserts) never touch the developer's real ~/.fora database. Mirrors the
// helper in internal/config/config_test.go.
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

func newController() *Controller {
	return &Controller{focusDur: 25 * time.Minute, breakDur: 5 * time.Minute}
}

func TestMMSS(t *testing.T) {
	cases := map[time.Duration]string{
		0:                             "00:00",
		time.Minute:                   "01:00",
		2*time.Minute + 3*time.Second: "02:03",
		59 * time.Second:              "00:59",
		-5 * time.Second:              "00:00",
		90 * time.Minute:              "90:00",
	}
	for d, want := range cases {
		if got := mmss(d); got != want {
			t.Errorf("mmss(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestStart_BeginsFocusBlock(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("card1", "Task 1", "board1", "Board 1")

		s := c.Snapshot()
		if !s.Running || !s.Paused || !s.Focused {
			t.Fatalf("expected running, paused, focused; got %+v", s)
		}
		if s.Remaining != 25*time.Minute {
			t.Errorf("expected 25m remaining, got %v", s.Remaining)
		}
		if s.CardID != "card1" || s.CardTitle != "Task 1" || s.BoardID != "board1" {
			t.Errorf("card/board not set: %+v", s)
		}
		if s.ChainLength != 0 {
			t.Errorf("expected chain 0 on fresh start, got %d", s.ChainLength)
		}
	})
}

func TestToggle_PausesAndResumes(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B") // begins paused

		c.Toggle()
		if c.Snapshot().Paused {
			t.Fatal("expected running after toggling a freshly started session")
		}
		c.Toggle()
		if !c.Snapshot().Paused {
			t.Fatal("expected paused after second toggle")
		}
	})
}

func TestHydrate_RestoresCardAndBoardTitles(t *testing.T) {
	withTempHome(t, func() {
		src := newController()
		src.Start("card1", "Publish to package registry", "board1", "Fora")

		// A fresh controller (as on app restart) should recover the titles,
		// not just the ids, so the header/systray can still name the task.
		restored := &Controller{}
		restored.Hydrate()
		s := restored.Snapshot()
		if s.CardTitle != "Publish to package registry" {
			t.Errorf("card title not restored: %q", s.CardTitle)
		}
		if s.BoardTitle != "Fora" {
			t.Errorf("board title not restored: %q", s.BoardTitle)
		}
		if !s.Running || !s.Paused {
			t.Errorf("expected restored session to be running and paused, got %+v", s)
		}
	})
}

func TestResume_UnpausesOnlyWhenPaused(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B")
		c.Toggle() // Start begins paused; run it

		c.Resume() // already running — no-op
		if c.Snapshot().Paused {
			t.Fatal("Resume must not pause a running session")
		}

		c.Toggle() // pause
		c.Resume()
		if c.Snapshot().Paused {
			t.Fatal("expected Resume to unpause")
		}
	})
}

func TestResume_NoopWhenNotRunning(t *testing.T) {
	c := newController()
	c.Resume()
	if c.Snapshot().Running {
		t.Fatal("Resume must not start a session")
	}
}

func TestToggle_NoopWhenNotRunning(t *testing.T) {
	c := newController()
	c.Toggle()
	if c.Snapshot().Running || c.Snapshot().Paused {
		t.Fatal("toggle should do nothing when no session is running")
	}
}

func TestReset_RestartsCurrentBlock(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B")

		c.mu.Lock()
		c.remaining = 10 * time.Minute
		c.paused = true
		c.mu.Unlock()

		c.Reset()
		s := c.Snapshot()
		if s.Remaining != 25*time.Minute {
			t.Errorf("expected reset to 25m, got %v", s.Remaining)
		}
		if s.Paused {
			t.Error("expected reset to unpause")
		}
	})
}

func TestSkip_FromFocus_BreaksChainAndSwitchesToBreak(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B")
		c.mu.Lock()
		c.chainLength = 3
		c.remaining = 20 * time.Minute
		c.mu.Unlock()

		c.Skip()
		s := c.Snapshot()
		if s.Focused {
			t.Error("expected break after skipping a focus block")
		}
		if s.Remaining != 5*time.Minute {
			t.Errorf("expected 5m break, got %v", s.Remaining)
		}
		if s.ChainLength != 0 {
			t.Errorf("expected chain broken to 0, got %d", s.ChainLength)
		}
	})
}

func TestSkip_FromBreak_KeepsChain(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B")
		c.mu.Lock()
		c.focused = false
		c.remaining = 5 * time.Minute
		c.chainLength = 2
		c.mu.Unlock()

		c.Skip()
		s := c.Snapshot()
		if !s.Focused {
			t.Error("expected focus after skipping a break")
		}
		if s.ChainLength != 2 {
			t.Errorf("expected chain preserved at 2, got %d", s.ChainLength)
		}
	})
}

func TestSwitchCard_RepointsWithoutResettingBlock(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("card1", "Task 1", "board1", "Board 1")
		c.mu.Lock()
		c.chainLength = 4
		c.remaining = 12 * time.Minute
		c.mu.Unlock()

		c.SwitchCard("card2", "Task 2", "board2", "Board 2")
		s := c.Snapshot()
		if s.CardID != "card2" || s.CardTitle != "Task 2" || s.BoardID != "board2" {
			t.Errorf("expected switch to card2/board2, got %+v", s)
		}
		if s.Remaining != 12*time.Minute {
			t.Errorf("expected clock untouched at 12m, got %v", s.Remaining)
		}
		if s.ChainLength != 4 {
			t.Errorf("expected chain preserved at 4, got %d", s.ChainLength)
		}
		if !s.Running {
			t.Error("expected session still running after switch")
		}
	})
}

func TestSwitchCard_NoopWhenNotRunning(t *testing.T) {
	c := newController()
	c.SwitchCard("card2", "Task 2", "board2", "Board 2")
	if c.Snapshot().CardID != "" {
		t.Fatal("switch should do nothing when no session is running")
	}
}

func TestTick_RollsOverFocusToBreak(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B")
		c.mu.Lock()
		c.paused = false
		c.chainLength = 1
		c.remaining = time.Second
		c.mu.Unlock()

		c.tick()
		s := c.Snapshot()
		if s.Focused {
			t.Error("expected break block after focus rollover")
		}
		if s.Remaining != 5*time.Minute {
			t.Errorf("expected 5m break, got %v", s.Remaining)
		}
		if s.ChainLength != 2 {
			t.Errorf("expected chain incremented to 2, got %d", s.ChainLength)
		}
		if s.BreakActivity == "" {
			t.Error("expected a break activity to be chosen on rollover")
		}
	})
}

func TestTick_RollsOverBreakToFocus_ChainUnchanged(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B")
		c.mu.Lock()
		c.paused = false
		c.focused = false
		c.chainLength = 3
		c.remaining = time.Second
		c.mu.Unlock()

		c.tick()
		s := c.Snapshot()
		if !s.Focused {
			t.Error("expected focus block after break rollover")
		}
		if s.Remaining != 25*time.Minute {
			t.Errorf("expected 25m focus, got %v", s.Remaining)
		}
		if s.ChainLength != 3 {
			t.Errorf("expected chain unchanged at 3, got %d", s.ChainLength)
		}
	})
}

func TestTick_NoopWhenPaused(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("c", "t", "b", "B")
		c.mu.Lock()
		c.paused = true
		c.remaining = 10 * time.Minute
		c.mu.Unlock()

		c.tick()
		if c.Snapshot().Remaining != 10*time.Minute {
			t.Errorf("expected clock frozen while paused, got %v", c.Snapshot().Remaining)
		}
	})
}

func TestSnapshot_ElapsedTracksProgressIntoBlock(t *testing.T) {
	c := newController()
	c.mu.Lock()
	c.running = true
	c.focused = true
	c.remaining = 20 * time.Minute
	c.mu.Unlock()

	if got := c.Snapshot().Elapsed; got != 5*time.Minute {
		t.Errorf("expected 5m elapsed (25m - 20m), got %v", got)
	}
}

// The clock must not accrue while held: navigating off a counting screen
// freezes it where it stood, and coming back resumes from there.
func TestSetCounting_HeldClockDoesNotAccrue(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("card1", "Task 1", "board1", "Board 1")
		c.Resume()

		c.SetCounting(false)
		if !c.Snapshot().Held {
			t.Fatal("expected Held after SetCounting(false)")
		}

		before := c.Snapshot().Remaining
		c.tick()
		c.tick()
		if got := c.Snapshot().Remaining; got != before {
			t.Fatalf("held clock advanced: %v -> %v", before, got)
		}

		c.SetCounting(true)
		c.tick()
		if got, want := c.Snapshot().Remaining, before-time.Second; got != want {
			t.Fatalf("clock did not resume: got %v, want %v", got, want)
		}
	})
}

// A hold is not a pause. Releasing the hold must not start a session the user
// deliberately paused before navigating away.
func TestSetCounting_ReleaseDoesNotResumeAPausedSession(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		c.Start("card1", "Task 1", "board1", "Board 1") // starts paused

		c.SetCounting(false)
		c.SetCounting(true)

		if !c.Snapshot().Paused {
			t.Fatal("releasing the hold cleared the user's pause")
		}
		before := c.Snapshot().Remaining
		c.tick()
		if got := c.Snapshot().Remaining; got != before {
			t.Fatalf("paused clock advanced: %v -> %v", before, got)
		}
	})
}

// Held and Paused are different internally, and the tray must keep them
// separate too: Held signals the tray to show "(paused)" in the title (the
// clock isn't moving either way), but the Pause/Resume menu item's label and
// click action only track real Paused — Toggle() has no concept of Held, so
// conflating the two would make a "Resume" click silently pause a session
// that was never actually paused.
func TestSetCounting_HeldSetsTrayHeldNotPaused(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		st := make(chan systray.SystrayMsg, 8)
		c.Wire(nil, st)
		c.Start("card1", "Task 1", "board1", "Board 1")
		c.Resume()
		drainSystray(st)

		c.SetCounting(false)

		msg := lastTickTimerMessage(t, st)
		if !msg.Held {
			t.Fatal("expected tray TickTimerMessage.Held=true while Held")
		}
		if msg.Paused {
			t.Fatal("expected tray TickTimerMessage.Paused=false while merely Held (not user-paused)")
		}
	})
}

// The tray's Pause/Skip/Reset items must only be clickable while the timer
// screen is actually showing, even if a session is running elsewhere (e.g.
// while browsing the task list) — a click acts on the screen it's scoped to.
func TestSetOnTimerScreen_GatesTrayMenuItemsIndependentlyOfRunning(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		st := make(chan systray.SystrayMsg, 8)
		c.Wire(nil, st)
		c.Start("card1", "Task 1", "board1", "Board 1")
		c.Resume()
		c.SetOnTimerScreen(true)
		drainSystray(st)

		c.SetOnTimerScreen(false)
		if got := lastScreenChangeMessage(t, st); got.OnTimerScreen {
			t.Fatal("expected tray items disabled off the timer screen, even while running")
		}

		c.SetOnTimerScreen(true)
		if got := lastScreenChangeMessage(t, st); !got.OnTimerScreen {
			t.Fatal("expected tray items re-enabled back on the timer screen")
		}
	})
}

// OnTimerScreen alone isn't enough to enable the tray items — a session must
// actually be running too, mirroring notify()'s `s.Running && s.OnTimerScreen`.
func TestSetOnTimerScreen_DisabledWhenNotRunning(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		st := make(chan systray.SystrayMsg, 8)
		c.Wire(nil, st)

		c.SetOnTimerScreen(true)

		if got := lastScreenChangeMessage(t, st); got.OnTimerScreen {
			t.Fatal("expected tray items disabled while no session is running, even on the timer screen")
		}
	})
}

// SetScreen must update Held and OnTimerScreen together in one locked
// mutation and one notify, not as two separate Set* calls — otherwise the
// tray can briefly observe one flag updated without the other (e.g. still
// enabled for one notify cycle after navigating away from the timer screen).
func TestSetScreen_AtomicSingleNotify(t *testing.T) {
	withTempHome(t, func() {
		c := newController()
		st := make(chan systray.SystrayMsg, 8)
		c.Wire(nil, st)
		c.Start("card1", "Task 1", "board1", "Board 1")
		c.Resume()
		c.SetScreen(true, true) // on the timer screen
		drainSystray(st)

		c.SetScreen(false, false) // navigate away entirely

		tickCount, screenCount := 0, 0
		var lastTick systray.TickTimerMessage
		var lastScreen systray.ScreenChangeMessage
		for done := false; !done; {
			select {
			case msg := <-st:
				switch d := msg.Data.(type) {
				case systray.TickTimerMessage:
					tickCount++
					lastTick = d
				case systray.ScreenChangeMessage:
					screenCount++
					lastScreen = d
				}
			default:
				done = true
			}
		}

		if tickCount != 1 || screenCount != 1 {
			t.Fatalf("expected exactly one notify (1 TickTimerMessage, 1 ScreenChangeMessage), got %d/%d", tickCount, screenCount)
		}
		if !lastTick.Held {
			t.Fatal("expected Held=true after SetScreen(false, false)")
		}
		if lastScreen.OnTimerScreen {
			t.Fatal("expected OnTimerScreen=false after SetScreen(false, false)")
		}
	})
}

func lastScreenChangeMessage(t *testing.T, st chan systray.SystrayMsg) systray.ScreenChangeMessage {
	t.Helper()
	var last systray.ScreenChangeMessage
	found := false
	for {
		select {
		case msg := <-st:
			if sc, ok := msg.Data.(systray.ScreenChangeMessage); ok {
				last = sc
				found = true
			}
		default:
			if !found {
				t.Fatal("no ScreenChangeMessage sent to tray")
			}
			return last
		}
	}
}

func drainSystray(st chan systray.SystrayMsg) {
	for {
		select {
		case <-st:
		default:
			return
		}
	}
}

func lastTickTimerMessage(t *testing.T, st chan systray.SystrayMsg) systray.TickTimerMessage {
	t.Helper()
	var last systray.TickTimerMessage
	found := false
	for {
		select {
		case msg := <-st:
			if tt, ok := msg.Data.(systray.TickTimerMessage); ok {
				last = tt
				found = true
			}
		default:
			if !found {
				t.Fatal("no TickTimerMessage sent to tray")
			}
			return last
		}
	}
}
