package select_task

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
)

type delegateKeyMap struct {
	choose       key.Binding
	hideNames    key.Binding
	description  key.Binding
	back         key.Binding
	moveRight    key.Binding
	moveLeft     key.Binding
	addTask      key.Binding
	renameTask   key.Binding
	archiveTask  key.Binding
	viewArchived key.Binding
	escape       key.Binding
	help         key.Binding
}

func newDelegateKeyMap() *delegateKeyMap {
	return &delegateKeyMap{
		choose: key.NewBinding(
			key.WithKeys(" "),
			key.WithHelp("space", "start / switch"),
		),
		hideNames: key.NewBinding(
			key.WithKeys("i"),
			key.WithHelp("i", "hide / show"),
		),
		description: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "description"),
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
		renameTask: key.NewBinding(
			key.WithKeys("e"),
			key.WithHelp("e", "edit title"),
		),
		archiveTask: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "archive task"),
		),
		viewArchived: key.NewBinding(
			key.WithKeys("a"),
			key.WithHelp("a", "view archived"),
		),
		escape: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "escape"),
		),
		help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
	}
}

// enterCardMessage is emitted when the user presses space on a card: start a
// session for it (or switch the running session to it) and open the timer.
type enterCardMessage struct {
	itemID    string
	itemTitle string
}

// Global session controls from the cards screen (no-ops if no session runs):
// i hides/shows names.
type toggleHideMessage struct{}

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
		if item, ok := m.SelectedItem().(taskListItem); ok && item.ID() != "" {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				switch {
				case key.Matches(msg, keys.choose):
					return func() tea.Msg {
						return enterCardMessage{
							itemID:    item.ID(),
							itemTitle: item.Title(),
						}
					}
				case key.Matches(msg, keys.description):
					return func() tea.Msg {
						return openDescriptionMessage{
							itemID:    item.ID(),
							itemTitle: item.Title(),
						}
					}
				case key.Matches(msg, keys.hideNames):
					return func() tea.Msg { return toggleHideMessage{} }
				}
			}
		}

		return nil
	}

	help := []key.Binding{
		keys.choose,
		keys.hideNames,
		keys.description,
		keys.moveLeft,
		keys.moveRight,
		keys.back,
		keys.addTask,
		keys.renameTask,
		keys.archiveTask,
		keys.viewArchived,
	}

	d.ShortHelpFunc = func() []key.Binding {
		return help
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{help}
	}

	return d
}
