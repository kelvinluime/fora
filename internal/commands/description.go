package commands

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/api/trello"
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

func UpdateDescription(cardID, newDescription string) tea.Cmd {
	return func() tea.Msg {
		card, err := trello.GetCard(cardID)
		if err != nil {
			return UpdateDescriptionMessage{cardID, "", err}
		}

		err = card.Update(trello.Arguments{"desc": newDescription})
		if err != nil {
			return UpdateDescriptionMessage{cardID, "", err}
		}

		return UpdateDescriptionMessage{cardID, newDescription, nil}
	}
}