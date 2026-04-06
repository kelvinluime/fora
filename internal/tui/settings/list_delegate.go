package settings

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
)

type delegateKeyMap struct {
	choose key.Binding
	quit   key.Binding
	back   key.Binding
}

func newDelegateKeyMap() *delegateKeyMap {
	return &delegateKeyMap{
		choose: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "choose"),
		),
		back: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "back"),
		),
		quit: key.NewBinding(
			key.WithKeys("q", "quit"),
			key.WithHelp("q", "quit"),
		),
	}
}

type chooseMenuItemMessage struct {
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
		if item, ok := m.SelectedItem().(settingsMenuListItem); ok {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				switch {
				case key.Matches(msg, keys.choose):
					cmds := make([]tea.Cmd, 0)

					title := item.Title()
					// switch title := item.Title(); title {
					// case "Select board":
					cmds = append(cmds, func() tea.Msg {
						return chooseMenuItemMessage{itemTitle: title}
					})
					// }

					return tea.Batch(cmds...)
				}
			}
		}

		return nil
	}

	help := []key.Binding{keys.choose, keys.back}

	d.ShortHelpFunc = func() []key.Binding {
		return help
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{help}
	}

	return d
}
