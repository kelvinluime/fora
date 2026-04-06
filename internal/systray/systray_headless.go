//go:build headless
// +build headless

package systray

type SystrayMsg struct {
	Type EventType
	Data interface{}
}

// Run is a no-op in headless mode - just drains the channel to prevent blocking
func Run(fc <-chan SystrayMsg, tc chan<- SystrayMsg) {
	// Drain the channel to prevent the TUI from blocking when sending messages
	go func() {
		for range fc {
			// Discard all messages
		}
	}()

	// Block forever since systray.Run() normally blocks
	select {}
}

// Quit is a no-op in headless mode
func Quit() {
	// No-op
}
