package archived

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
)

type delegateKeyMap struct {
	restore key.Binding
	back    key.Binding
}

func newDelegateKeyMap() *delegateKeyMap {
	return &delegateKeyMap{
		restore: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "restore"),
		),
		back: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "back"),
		),
	}
}

// newItemDelegate returns a bare delegate used only to drive list.Model's
// internal state (selection, filtering) — View() renders items itself to
// match the rest of the app's look, so this delegate's own rendering is
// never used.
func newItemDelegate() list.DefaultDelegate {
	return list.NewDefaultDelegate()
}
