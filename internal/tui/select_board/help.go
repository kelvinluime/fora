package select_board

import "github.com/charmbracelet/bubbles/key"

type delegateKeyMap struct {
	choose       key.Binding
	refresh      key.Binding
	back         key.Binding
	newBoard     key.Binding
	archiveBoard key.Binding
	star         key.Binding
}

func newDelegateKeyMap() *delegateKeyMap {
	return &delegateKeyMap{
		choose: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "choose"),
		),
		refresh: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "refresh"),
		),
		back: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "back"),
		),
		newBoard: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "new board"),
		),
		archiveBoard: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "archive board"),
		),
		star: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "star/unstar"),
		),
	}
}
