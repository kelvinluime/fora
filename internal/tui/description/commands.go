package description

import (
	tea "github.com/charmbracelet/bubbletea"
	trelloapi "github.com/kelvinluime/fora/internal/api/trello"
)

type fetchAttachmentsMsg struct {
	attachments []*trelloapi.Attachment
	err         error
}

func fetchAttachments(cardID string) tea.Cmd {
	return func() tea.Msg {
		atts, err := trelloapi.GetCardAttachments(cardID)
		return fetchAttachmentsMsg{attachments: atts, err: err}
	}
}
