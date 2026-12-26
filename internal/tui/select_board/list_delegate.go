package select_board

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/styles"
)

func newItemDelegate(keys *delegateKeyMap) list.DefaultDelegate {
	d := list.NewDefaultDelegate()

	selectedBorder := lipgloss.Border{Left: "▌"}
	d.Styles.NormalTitle = lipgloss.NewStyle().Foreground(styles.DsignText).PaddingLeft(3)
	d.Styles.NormalDesc = lipgloss.NewStyle().Foreground(styles.DsignMuted).PaddingLeft(3)
	d.Styles.SelectedTitle = lipgloss.NewStyle().
		Foreground(styles.DsignBrand).Bold(true).
		MarginLeft(1).
		BorderStyle(selectedBorder).BorderLeft(true).
		BorderForeground(styles.DsignBrand).
		PaddingLeft(1)
	d.Styles.SelectedDesc = lipgloss.NewStyle().Foreground(styles.DsignMuted).PaddingLeft(3)
	d.Styles.DimmedTitle = lipgloss.NewStyle().Foreground(styles.DsignMuted).PaddingLeft(3)
	d.Styles.DimmedDesc = lipgloss.NewStyle().Foreground(styles.DsignMuted).PaddingLeft(3)

	d.UpdateFunc = func(msg tea.Msg, m *list.Model) tea.Cmd {
		if i, ok := m.SelectedItem().(boardsListItem); ok {
			switch msg := msg.(type) {
			case tea.KeyMsg:
				switch {
				case key.Matches(msg, keys.choose):
					// Persist synchronously (fast local SQLite) so backing out
					// to the menu and opening "Work on a task" immediately can't
					// race the write and read the previously selected board.
					err := config.SetCurrentBoardId(i.ID())
					title := i.OriginalTitle()
					return func() tea.Msg {
						return insertCurrentBoardIdToConfigTableMessage{boardTitle: title, err: err}
					}
				case key.Matches(msg, keys.star):
					return starBoardCmd(i.ID(), i.OriginalTitle(), i.Starred())
				}
			}
		}

		return nil
	}

	help := []key.Binding{keys.choose, keys.star, keys.refresh, keys.back}

	d.ShortHelpFunc = func() []key.Binding {
		return help
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{help}
	}

	return d
}
