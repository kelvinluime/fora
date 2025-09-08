package common

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/bubbles/key"
)

// Screen represents a common interface for all TUI screens
type Screen interface {
	tea.Model
	// GetKeymap returns the screen's keymap for help display
	GetKeymap() map[string]key.Binding
	// GetTitle returns the screen title for display
	GetTitle() string
}

// BaseScreen provides common functionality for all screens
type BaseScreen struct {
	title  string
	keymap map[string]key.Binding
	width  int
	height int
}

// NewBaseScreen creates a new base screen
func NewBaseScreen(title string, keymap map[string]key.Binding) BaseScreen {
	return BaseScreen{
		title:  title,
		keymap: keymap,
	}
}

// GetKeymap returns the screen's keymap
func (b BaseScreen) GetKeymap() map[string]key.Binding {
	return b.keymap
}

// GetTitle returns the screen title
func (b BaseScreen) GetTitle() string {
	return b.title
}

// SetSize updates the screen dimensions
func (b *BaseScreen) SetSize(width, height int) {
	b.width = width
	b.height = height
}

// GetSize returns the screen dimensions
func (b BaseScreen) GetSize() (int, int) {
	return b.width, b.height
}

// HandleCommonKeys handles common key bindings like quit, back
func (b BaseScreen) HandleCommonKeys(msg tea.KeyMsg) (handled bool, cmd tea.Cmd) {
	switch {
	case key.Matches(msg, b.keymap["quit"]):
		return true, tea.Quit
	case key.Matches(msg, b.keymap["back"]):
		// This should be handled by the root screen or calling screen
		return true, nil
	}
	return false, nil
}

// ScreenManager provides common screen management functionality
type ScreenManager struct {
	screens []Screen
	current int
}

// NewScreenManager creates a new screen manager
func NewScreenManager() *ScreenManager {
	return &ScreenManager{
		screens: make([]Screen, 0),
		current: -1,
	}
}

// PushScreen adds a new screen to the stack
func (sm *ScreenManager) PushScreen(screen Screen) {
	sm.screens = append(sm.screens, screen)
	sm.current = len(sm.screens) - 1
}

// PopScreen removes the current screen and returns to previous
func (sm *ScreenManager) PopScreen() Screen {
	if len(sm.screens) == 0 {
		return nil
	}
	
	// Remove current screen
	sm.screens = sm.screens[:len(sm.screens)-1]
	sm.current = len(sm.screens) - 1
	
	// Return new current screen
	if sm.current >= 0 {
		return sm.screens[sm.current]
	}
	return nil
}

// Current returns the current screen
func (sm *ScreenManager) Current() Screen {
	if sm.current >= 0 && sm.current < len(sm.screens) {
		return sm.screens[sm.current]
	}
	return nil
}

// IsEmpty returns true if no screens are in the stack
func (sm *ScreenManager) IsEmpty() bool {
	return len(sm.screens) == 0
}