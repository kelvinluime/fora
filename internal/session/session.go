// Package session owns the one focus/break countdown for the whole app.
//
// The countdown lives here, outside the bubbletea model tree, and ticks in its
// own goroutine. It only accrues on the screens where the work actually
// happens — the timer screen, and the notes/history screens for the card being
// worked on. Everywhere else the clock is held (see SetCounting), so time never
// builds up while the user browses boards or pokes at settings. Screens are
// pure views over Snapshot().
package session

import (
	"fmt"
	"math/rand"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/systray"
)

// TickMsg is delivered to the bubbletea program once per second while a session
// is running, and once on every explicit state change, so whichever screen is
// active re-renders from the current Snapshot.
type TickMsg struct{}

// RolloverMsg is delivered when a focus/break block completes and the next one
// begins, so a screen showing derived stats (e.g. sessions completed today) can
// refresh.
type RolloverMsg struct{}

var breakActivities = []string{
	"Stand up and stretch for a minute",
	"Look 20 feet away for 20 seconds",
	"Drink a glass of water",
	"Take 5 deep breaths",
	"Do some neck rolls",
	"Walk around for a minute",
	"Close your eyes and rest them",
	"Step outside for fresh air",
}

// Snapshot is an immutable read of the controller state for rendering.
type Snapshot struct {
	Running       bool
	Paused        bool
	Held          bool // true = off a counting screen; the clock doesn't accrue
	OnTimerScreen bool // true = the active screen is literally the timer screen
	Focused       bool // true = focus block, false = break block
	Anonymous     bool
	Remaining     time.Duration
	Elapsed       time.Duration // into the current focus/break block
	FocusDur      time.Duration
	BreakDur      time.Duration
	CardID        string
	CardTitle     string
	BoardID       string
	BoardTitle    string
	ChainLength   int
	BreakActivity string
}

// Controller is the process-wide session state. All fields are guarded by mu.
type Controller struct {
	mu      sync.Mutex
	prog    *tea.Program
	systray chan<- systray.SystrayMsg

	running       bool
	paused        bool
	held          bool
	onTimerScreen bool
	focused       bool
	anonymous     bool
	remaining     time.Duration
	focusDur      time.Duration
	breakDur      time.Duration
	cardID        string
	cardTitle     string
	boardID       string
	boardTitle    string
	chainLength   int
	breakActivity string
}

// Default is the process-wide session controller.
var Default = &Controller{
	focusDur: 25 * time.Minute,
	breakDur: 5 * time.Minute,
}

// Wire connects the controller to the bubbletea program and the systray
// channel. Call once at startup, before the program runs. A nil systray
// channel (headless mode) is fine.
func (c *Controller) Wire(p *tea.Program, st chan<- systray.SystrayMsg) {
	c.mu.Lock()
	c.prog = p
	c.systray = st
	c.mu.Unlock()
}

// Hydrate restores state from config so a session survives an app restart. A
// restored session comes back paused — the user resumes it with space.
func (c *Controller) Hydrate() {
	focusMin, _ := config.GetFocusTimerDuration()
	breakMin, _ := config.GetBreakTimerDuration()
	anon, _ := config.GetAnonymousMode()
	cached, focused, _ := config.GetCachedTimerState()

	c.mu.Lock()
	defer c.mu.Unlock()
	c.focusDur = time.Duration(focusMin) * time.Minute
	c.breakDur = time.Duration(breakMin) * time.Minute
	c.anonymous = anon
	c.cardID = config.GetActiveTimerCardID()
	c.cardTitle = config.GetActiveTimerCardTitle()
	c.boardID = config.GetActiveTimerBoardId()
	c.boardTitle = config.GetActiveTimerBoardTitle()
	// A session started by an older build (or before title persistence) has
	// the ids but not the titles — recover them from the local card/board
	// cache so the header and systray can still name the task after a restart.
	if c.cardTitle == "" && c.cardID != "" {
		c.cardTitle = cache.QueryCachedCardName(c.cardID)
	}
	if c.boardTitle == "" {
		if bt, err := cache.QueryCachedBoardTitleSync(); err == nil {
			c.boardTitle = bt
		}
	}
	if cached > 0 {
		c.running = true
		c.paused = true
		c.focused = focused
		c.remaining = time.Duration(cached) * time.Second
	}
}

// RunTicker drives the countdown once per second until the process exits. Call
// it once, in a goroutine, after Wire. Each tick is a no-op unless a session is
// running and unpaused.
func (c *Controller) RunTicker() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for range t.C {
		c.tick()
	}
}

// Snapshot returns an immutable read of the current state.
func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

// Start begins a fresh focus session for the given card, replacing any current
// session. Focus/break durations are re-read from config so a change made in
// settings takes effect from the next session. The session starts paused — the
// user presses space to begin the countdown, so merely opening a card's timer
// never silently starts tracking time.
func (c *Controller) Start(cardID, cardTitle, boardID, boardTitle string) {
	focusMin, _ := config.GetFocusTimerDuration()
	breakMin, _ := config.GetBreakTimerDuration()

	c.mu.Lock()
	c.focusDur = time.Duration(focusMin) * time.Minute
	c.breakDur = time.Duration(breakMin) * time.Minute
	c.running = true
	c.paused = true
	c.focused = true
	c.remaining = c.focusDur
	c.chainLength = 0
	c.cardID, c.cardTitle = cardID, cardTitle
	c.boardID, c.boardTitle = boardID, boardTitle
	snap := c.snapshotLocked()
	c.mu.Unlock()

	persistActiveCard(cardID, cardTitle, boardID, boardTitle)
	config.SetCachedTimerState(int(snap.Remaining.Seconds()), true)
	c.notify(snap)
}

// SwitchCard re-points the running session at a different card without stopping
// the clock — the remaining block now counts toward the new card, and the
// chain is preserved. No-op if no session is running.
func (c *Controller) SwitchCard(cardID, cardTitle, boardID, boardTitle string) {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.cardID, c.cardTitle = cardID, cardTitle
	c.boardID, c.boardTitle = boardID, boardTitle
	snap := c.snapshotLocked()
	c.mu.Unlock()

	persistActiveCard(cardID, cardTitle, boardID, boardTitle)
	c.notify(snap)
}

func persistActiveCard(cardID, cardTitle, boardID, boardTitle string) {
	config.SetActiveTimerCardID(cardID)
	config.SetActiveTimerCardTitle(cardTitle)
	config.SetActiveTimerBoardId(boardID)
	config.SetActiveTimerBoardTitle(boardTitle)
}

// Resume unpauses the running session. No-op if there's no session or it's
// already running.
func (c *Controller) Resume() {
	c.mu.Lock()
	if !c.running || !c.paused {
		c.mu.Unlock()
		return
	}
	c.paused = false
	snap := c.snapshotLocked()
	c.mu.Unlock()
	config.SetCachedTimerState(int(snap.Remaining.Seconds()), snap.Focused)
	c.notify(snap)
}

// Toggle pauses or resumes the running session. No-op if none is running.
func (c *Controller) Toggle() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.paused = !c.paused
	snap := c.snapshotLocked()
	c.mu.Unlock()
	c.notify(snap)
}

// SetCounting gates whether the countdown accrues, from the active screen.
// The clock advances only where the work is — the timer screen and the
// notes/history screens for the card being worked on — so navigating away
// stops the accrual instead of banking time spent browsing.
//
// Held is deliberately not the same as paused: pausing is a decision the user
// makes and has to undo with space, while a hold lifts on its own as soon as a
// counting screen comes back. A session paused before the user wandered off is
// still paused when they return.
func (c *Controller) SetCounting(v bool) {
	c.mu.Lock()
	if c.held == !v {
		c.mu.Unlock()
		return
	}
	c.held = !v
	snap := c.snapshotLocked()
	c.mu.Unlock()
	c.notify(snap)
}

// SetOnTimerScreen records whether the active screen is literally the timer
// screen. This gates the tray's Pause/Skip/Reset menu items, which only make
// sense to click from the screen they act on — distinct from Held, which
// gates clock accrual across a wider set of "counting" screens (the timer
// screen plus notes/history for the active card).
func (c *Controller) SetOnTimerScreen(v bool) {
	c.mu.Lock()
	if c.onTimerScreen == v {
		c.mu.Unlock()
		return
	}
	c.onTimerScreen = v
	snap := c.snapshotLocked()
	c.mu.Unlock()
	c.notify(snap)
}

// SetScreen atomically applies both SetCounting and SetOnTimerScreen for a
// single screen transition, in one locked mutation and notify. Calling them
// separately (as two Set* calls) would let the tray observe an intermediate
// snapshot where only one of Held/OnTimerScreen reflects the new screen —
// e.g. briefly still enabled after navigating away from the timer screen,
// because Held flipped but OnTimerScreen hadn't yet.
func (c *Controller) SetScreen(holdsTimer, onTimerScreen bool) {
	c.mu.Lock()
	held := !holdsTimer
	if c.held == held && c.onTimerScreen == onTimerScreen {
		c.mu.Unlock()
		return
	}
	c.held = held
	c.onTimerScreen = onTimerScreen
	snap := c.snapshotLocked()
	c.mu.Unlock()
	c.notify(snap)
}

// Reset restarts the current focus/break block from the top.
func (c *Controller) Reset() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	c.paused = false
	if c.focused {
		c.remaining = c.focusDur
	} else {
		c.remaining = c.breakDur
	}
	snap := c.snapshotLocked()
	c.mu.Unlock()
	config.SetCachedTimerState(int(snap.Remaining.Seconds()), snap.Focused)
	c.notify(snap)
}

// Skip jumps to the next block. Skipping a focus block saves the partial time
// (marked skipped, so it doesn't count as a completed session) and breaks the
// chain; skipping a break keeps the chain.
func (c *Controller) Skip() {
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return
	}
	var save *focusSessionRow
	if c.focused {
		if elapsed := c.focusDur - c.remaining; elapsed > 0 {
			save = &focusSessionRow{
				cardID: c.cardID, cardName: c.cardTitle,
				boardName: c.boardTitle, boardID: c.boardID,
				duration: int(elapsed.Seconds()), chainLength: 0, skipped: true,
			}
		}
		c.chainLength = 0
		c.focused = false
		c.remaining = c.breakDur
	} else {
		c.focused = true
		c.remaining = c.focusDur
	}
	c.paused = false
	snap := c.snapshotLocked()
	c.mu.Unlock()

	if save != nil {
		save.insert()
	}
	config.SetCachedTimerState(int(snap.Remaining.Seconds()), snap.Focused)
	c.notify(snap)
	c.sendRollover()
}

// SetAnonymous sets hide mode, which masks the card and board names in the
// header, body, and systray.
func (c *Controller) SetAnonymous(v bool) {
	c.mu.Lock()
	c.anonymous = v
	snap := c.snapshotLocked()
	c.mu.Unlock()
	config.SetAnonymousMode(v)
	c.notify(snap)
}

func (c *Controller) tick() {
	c.mu.Lock()
	if !c.running || c.paused || c.held {
		c.mu.Unlock()
		return
	}
	c.remaining -= time.Second
	var save *focusSessionRow
	rolled := false
	if c.remaining <= 0 {
		save = c.rolloverLocked()
		rolled = true
	}
	snap := c.snapshotLocked()
	c.mu.Unlock()

	config.SetCachedTimerState(int(snap.Remaining.Seconds()), snap.Focused)
	if save != nil {
		save.insert()
	}
	c.notify(snap)
	if rolled {
		c.sendRollover()
	}
}

// rolloverLocked advances focus→break or break→focus when the current block
// hits zero, returning a focus session to persist if a focus block just
// completed. Caller holds c.mu.
func (c *Controller) rolloverLocked() *focusSessionRow {
	var row *focusSessionRow
	if c.focused {
		c.chainLength++
		c.breakActivity = breakActivities[rand.Intn(len(breakActivities))]
		row = &focusSessionRow{
			cardID: c.cardID, cardName: c.cardTitle,
			boardName: c.boardTitle, boardID: c.boardID,
			duration: int(c.focusDur.Seconds()), chainLength: c.chainLength,
			skipped: false,
		}
		c.focused = false
		c.remaining = c.breakDur
	} else {
		c.focused = true
		c.remaining = c.focusDur
	}
	return row
}

func (c *Controller) snapshotLocked() Snapshot {
	total := c.focusDur
	if !c.focused {
		total = c.breakDur
	}
	elapsed := total - c.remaining
	if elapsed < 0 {
		elapsed = 0
	}
	return Snapshot{
		Running:       c.running,
		Paused:        c.paused,
		Held:          c.held,
		OnTimerScreen: c.onTimerScreen,
		Focused:       c.focused,
		Anonymous:     c.anonymous,
		Remaining:     c.remaining,
		Elapsed:       elapsed,
		FocusDur:      c.focusDur,
		BreakDur:      c.breakDur,
		CardID:        c.cardID,
		CardTitle:     c.cardTitle,
		BoardID:       c.boardID,
		BoardTitle:    c.boardTitle,
		ChainLength:   c.chainLength,
		BreakActivity: c.breakActivity,
	}
}

// notify pushes the latest state to the systray and wakes the active bubbletea
// screen so it re-renders.
func (c *Controller) notify(s Snapshot) {
	c.mu.Lock()
	prog, st := c.prog, c.systray
	c.mu.Unlock()

	if st != nil {
		title := s.CardTitle
		if !s.Focused {
			title = "Break"
		}
		if s.Anonymous {
			title = ""
		}
		trySend(st, systray.SystrayMsg{Data: systray.TickTimerMessage{
			TimeLeft: mmss(s.Remaining),
			Title:    title,
			Focused:  s.Focused,
			Paused:   s.Paused,
			Held:     s.Held,
		}})
		// Only enable the tray's pause/skip/reset items while a session is
		// running AND the timer screen is actually showing — clicking them
		// from elsewhere (e.g. browsing other cards) would act on a screen
		// the user isn't looking at.
		trySend(st, systray.SystrayMsg{Data: systray.ScreenChangeMessage{OnTimerScreen: s.Running && s.OnTimerScreen}})
	}
	if prog != nil {
		// Always off the caller's stack: Toggle/Start/Reset/Skip run inside a
		// screen's Update (on the bubbletea event loop), and prog.Send blocks
		// until that same loop consumes the message — sending inline would
		// deadlock. tick() runs on the ticker goroutine and is fine either
		// way; go keeps both paths uniform.
		go prog.Send(TickMsg{})
	}
}

func (c *Controller) sendRollover() {
	c.mu.Lock()
	prog := c.prog
	c.mu.Unlock()
	if prog != nil {
		go prog.Send(RolloverMsg{})
	}
}

func trySend(ch chan<- systray.SystrayMsg, msg systray.SystrayMsg) {
	select {
	case ch <- msg:
	default:
	}
}

func mmss(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

type focusSessionRow struct {
	cardID, cardName, boardName, boardID string
	duration, chainLength                int
	skipped                              bool
}

func (r *focusSessionRow) insert() {
	skipped := 0
	if r.skipped {
		skipped = 1
	}
	db.ExecuteQuery(
		"INSERT INTO focus_sessions (card_id, card_name, board_name, board_id, duration, end_time, chain_length, skipped) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		r.cardID, r.cardName, r.boardName, r.boardID, r.duration,
		time.Now().UTC().Format(time.RFC3339), r.chainLength, skipped,
	)
}
