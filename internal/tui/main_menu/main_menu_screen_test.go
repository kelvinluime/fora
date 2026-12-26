package main_menu

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestHelpOverlayToggles locks in that "?" opens the full keymap overlay on the
// menu screen and any key closes it — the footer bar only hints the common
// keys, so the overlay is where the rest are discoverable.
func TestHelpOverlayToggles(t *testing.T) {
	m := mainMenuScreenModel{
		delegateKeys: newDelegateKeyMap(),
		width:        100,
		height:       30,
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = updated.(mainMenuScreenModel)
	if !m.showHelp {
		t.Fatal("expected showHelp after pressing ?")
	}

	v := m.View()
	for _, want := range []string{"jump to item", "hide / show", "close"} {
		if !strings.Contains(v, want) {
			t.Fatalf("expected help overlay to list %q, got:\n%s", want, v)
		}
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updated.(mainMenuScreenModel)
	if m.showHelp {
		t.Fatal("expected any key to close the help overlay")
	}
}
