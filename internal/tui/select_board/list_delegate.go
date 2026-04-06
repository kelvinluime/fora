package select_board

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/styles"
)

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
		if i, ok := m.SelectedItem().(boardsListItem); ok {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				switch {
				case key.Matches(msg, keys.choose):
					cmds := make([]tea.Cmd, 0)
					cmds = append(cmds, m.StartSpinner())
					cmds = append(cmds, m.NewStatusMessage(styles.StatusMessageStyle("Successfully selected board \""+i.OriginalTitle()+"\"")))
					cmds = append(cmds, insertCurrentBoardIdToConfigTable(i.ID(), i.OriginalTitle()))
					return tea.Batch(cmds...)
				}
			}
		} else if _, ok := m.SelectedItem().(tasksListItem); ok {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				switch {
				case key.Matches(msg, keys.choose):

					// Do something
				}
			}
		}

		return nil
	}

	help := []key.Binding{keys.choose, keys.refresh, keys.back}

	d.ShortHelpFunc = func() []key.Binding {
		return help
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{help}
	}

	return d
}
