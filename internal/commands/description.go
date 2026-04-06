package commands

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
)

type ViewDescriptionMessage struct {
	CardID      string
	CardTitle   string
	Description string
	Err         error
}

type UpdateDescriptionMessage struct {
	CardID      string
	Description string
	Err         error
}

func ViewDescription(cardID string) tea.Cmd {
	return func() tea.Msg {
		card, err := trello.GetCard(cardID)
		if err != nil {
			return ViewDescriptionMessage{"", "", "", err}
		}

		return ViewDescriptionMessage{
			CardID:      card.ID,
			CardTitle:   card.Name,
			Description: card.Desc,
			Err:         nil,
		}
	}
}

type DescriptionHistoryEntry struct {
	ID         string
	Date       time.Time
	OldDesc    string
	NewDesc    string
	AuthorName string
}

type FetchDescriptionHistoryMessage struct {
	CardID  string
	Entries []DescriptionHistoryEntry
	Err     error
}

func FetchDescriptionHistory(cardID string) tea.Cmd {
	return func() tea.Msg {
		actions, err := trello.GetDescriptionHistory(cardID)
		if err != nil {
			return FetchDescriptionHistoryMessage{CardID: cardID, Err: err}
		}
		var entries []DescriptionHistoryEntry
		for _, a := range actions {
			entries = append(entries, DescriptionHistoryEntry{
				ID:         a.ID,
				Date:       a.Date,
				OldDesc:    a.Data.Old.Desc,
				NewDesc:    a.Data.Card.Desc,
				AuthorName: a.MemberCreator.FullName,
			})
		}
		return FetchDescriptionHistoryMessage{CardID: cardID, Entries: entries}
	}
}

func UpdateDescription(cardID, newDescription string) tea.Cmd {
	return func() tea.Msg {
		err := trello.UpdateCardDescription(cardID, newDescription)
		if err != nil {
			return UpdateDescriptionMessage{cardID, "", err}
		}

		return UpdateDescriptionMessage{cardID, newDescription, nil}
	}
}