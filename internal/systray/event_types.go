package systray

type EventType int

type SelectTaskMessage struct {
	Title          string
	CachedDuration int
	CachedFocused  bool
}

type BackPageMessage struct{}

type TickTimerMessage struct {
	TimeLeft string
	Title    string
	Focused  bool
	Paused   bool
	// Held mirrors Controller.Held: the clock is frozen because the user
	// navigated off a counting screen, not because they explicitly paused.
	// Kept separate from Paused so the tray title can read "(paused)" for
	// either state while the Pause/Resume menu item's label and click
	// action (which only toggles real Paused) stay accurate.
	Held bool
}

type QuitMessage struct{}

type StartTimerMessage struct{}

type PauseTimerMessage struct{}

type ResetTimerMessage struct{}

type SkipTimerMessage struct{}

type ScreenChangeMessage struct {
	OnTimerScreen bool
}
