package commands

import (
	"regexp"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/local"
)

var mirrorCardURLRe = regexp.MustCompile(`^https?://trello\.com/c/([a-zA-Z0-9]+)`)

type ViewDescriptionMessage struct {
	CardID         string
	CardTitle      string
	Description    string
	OriginalCardID string // non-empty when this is a mirror card; holds the original card's ID
	Err            error
}

type UpdateDescriptionMessage struct {
	CardID      string
	Description string
	Err         error
}

func ViewDescription(cardID string) tea.Cmd {
	return func() tea.Msg {
		localMode, _ := config.GetLocalMode()
		if localMode {
			card, err := local.GetCard(cardID)
			if err != nil {
				return ViewDescriptionMessage{"", "", "", "", err}
			}
			return ViewDescriptionMessage{
				CardID:      card.ID,
				CardTitle:   card.Name,
				Description: card.Desc,
			}
		}

		card, err := trello.GetCard(cardID)
		if err != nil {
			return ViewDescriptionMessage{"", "", "", "", err}
		}

		// Mirror cards have their name set to a Trello URL pointing to the original card.
		// Follow the link to read the original card's description and title instead.
		if m := mirrorCardURLRe.FindStringSubmatch(card.Name); len(m) > 1 {
			originalCard, err := trello.GetCard(m[1])
			if err != nil {
				return ViewDescriptionMessage{"", "", "", "", err}
			}
			return ViewDescriptionMessage{
				CardID:         card.ID,
				CardTitle:      originalCard.Name,
				Description:    originalCard.Desc,
				OriginalCardID: originalCard.ID,
			}
		}

		return ViewDescriptionMessage{
			CardID:      card.ID,
			CardTitle:   card.Name,
			Description: card.Desc,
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
		localMode, _ := config.GetLocalMode()
		if localMode {
			return FetchDescriptionHistoryMessage{CardID: cardID, Entries: nil}
		}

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
		localMode, _ := config.GetLocalMode()
		if localMode {
			err := local.UpdateCardDescription(cardID, newDescription)
			if err != nil {
				return UpdateDescriptionMessage{cardID, "", err}
			}
			return UpdateDescriptionMessage{cardID, newDescription, nil}
		}

		err := trello.UpdateCardDescription(cardID, newDescription)
		if err != nil {
			return UpdateDescriptionMessage{cardID, "", err}
		}

		return UpdateDescriptionMessage{cardID, newDescription, nil}
	}
}
