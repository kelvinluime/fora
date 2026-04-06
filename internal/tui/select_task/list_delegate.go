package select_task

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
)

type delegateKeyMap struct {
	choose      key.Binding
	startTimer  key.Binding
	back        key.Binding
	moveRight   key.Binding
	moveLeft    key.Binding
	addTask     key.Binding
	archiveTask key.Binding
	escape      key.Binding
}

func newDelegateKeyMap() *delegateKeyMap {
	return &delegateKeyMap{
		choose: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "description"),
		),
		startTimer: key.NewBinding(
			key.WithKeys(" "),
			key.WithHelp("space", "start timer"),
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
		archiveTask: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "archive task"),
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

type startTimerMessage struct {
	itemID    string
	itemTitle string
}

type openDescriptionMessage struct {
	itemID    string
	itemTitle string
}

func newItemDelegate(keys *delegateKeyMap) list.DefaultDelegate {
	d := list.NewDefaultDelegate()

	// Remove default 2-char left padding so list items align with AppStyle padding
	d.Styles.NormalTitle = d.Styles.NormalTitle.PaddingLeft(0)
	d.Styles.NormalDesc = d.Styles.NormalDesc.PaddingLeft(0)
	d.Styles.SelectedTitle = d.Styles.SelectedTitle.PaddingLeft(0).BorderLeft(false)
	d.Styles.SelectedDesc = d.Styles.SelectedDesc.PaddingLeft(0).BorderLeft(false)
	d.Styles.DimmedTitle = d.Styles.DimmedTitle.PaddingLeft(0)
	d.Styles.DimmedDesc = d.Styles.DimmedDesc.PaddingLeft(0)

	d.UpdateFunc = func(msg tea.Msg, m *list.Model) tea.Cmd {
		if item, ok := m.SelectedItem().(taskListItem); ok {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				switch {
				case key.Matches(msg, keys.choose):
					return func() tea.Msg {
						return openDescriptionMessage{
							itemID:    item.ID(),
							itemTitle: item.Title(),
						}
					}
				case key.Matches(msg, keys.startTimer):
					return func() tea.Msg {
						return startTimerMessage{
							itemID:    item.ID(),
							itemTitle: item.Title(),
						}
					}
				}
			}
		}

		return nil
	}

	help := []key.Binding{
		keys.choose,
		keys.startTimer,
		keys.moveLeft,
		keys.moveRight,
		keys.back,
		keys.addTask,
		keys.archiveTask,
	}

	d.ShortHelpFunc = func() []key.Binding {
		return help
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{help}
	}

	return d
}
