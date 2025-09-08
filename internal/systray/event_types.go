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
	Paused   bool
}

type QuitMessage struct{}

type StartTimerMessage struct{}

type PauseTimerMessage struct{}

type ResetTimerMessage struct{}

type SkipTimerMessage struct{}

type ScreenChangeMessage struct {
	OnTimerScreen bool
}
