package common

import (
	"os"

	"github.com/charmbracelet/x/term"
)

// TerminalSizeSync reads the current terminal dimensions directly via the
// same syscall bubbletea's own tea.WindowSize() uses internally, instead of
// going through its async Cmd/Msg round trip. Screens call it synchronously
// at construction time so their very first render already has real
// dimensions, rather than falling back to a zero/default size for one frame
// until the async WindowSizeMsg arrives. Returns (0, 0) if the size can't be
// determined (e.g. output isn't a TTY) — callers should keep their existing
// fallback-on-zero handling for that case.
func TerminalSizeSync() (width, height int) {
	w, h, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return 0, 0
	}
	return w, h
}
