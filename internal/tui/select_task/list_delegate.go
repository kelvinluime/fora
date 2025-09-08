package select_task

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
)

type delegateKeyMap struct {
	choose    key.Binding
	back      key.Binding
	moveRight key.Binding
	moveLeft  key.Binding
	refresh   key.Binding
	addTask   key.Binding
	escape    key.Binding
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
		moveRight: key.NewBinding(
			key.WithKeys("."),
			key.WithHelp(".", "move right"),
		),
		moveLeft: key.NewBinding(
			key.WithKeys(","),
			key.WithHelp(",", "move left"),
		),
		addTask: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "new task"),
		),
		escape: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "escape"),
		),
	}
}

type chooseMenuItemMessage struct {
	itemID    string
	itemTitle string
}

func newItemDelegate(keys *delegateKeyMap) list.DefaultDelegate {
	d := list.NewDefaultDelegate()

	d.UpdateFunc = func(msg tea.Msg, m *list.Model) tea.Cmd {
		if item, ok := m.SelectedItem().(taskListItem); ok {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				switch {
				case key.Matches(msg, keys.choose):
					cmds := make([]tea.Cmd, 0)

					cmds = append(cmds, func() tea.Msg {
						return chooseMenuItemMessage{
							itemID:    item.ID(),
							itemTitle: item.Title(),
						}
					})

					return tea.Batch(cmds...)
				}
			}
		}

		return nil
	}

	help := []key.Binding{
		keys.choose,
		keys.refresh,
		keys.moveLeft,
		keys.moveRight,
		keys.back,
		keys.addTask,
	}

	d.ShortHelpFunc = func() []key.Binding {
		return help
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{help}
	}

	return d
}
