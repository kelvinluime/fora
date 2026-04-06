package select_task

import (
	"testing"
	"time"

	"github.com/kelvinluime/fora/internal/api/trello"
)

func TestResolveMirrorNames_InMemory(t *testing.T) {
	due := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)

	cards := []*trello.Card{
		{
			ID:        "card1",
			ShortLink: "tuEkV9P7",
			Name:      "Actual Card Name",
			Due:       &due,
		},
		{
			ID:   "card2",
			Name: "https://trello.com/c/tuEkV9P7",
		},
		{
			ID:   "card3",
			Name: "https://trello.com/c/tuEkV9P7/some-slug",
		},
		{
			ID:   "card4",
			Name: "https://trello.com/c/unknownID",
		},
		{
			ID:   "card5",
			Name: "Regular card name",
		},
	}

	resolveMirrorNames(cards)

	tests := []struct {
		cardID       string
		expectedName string
		expectedDue  bool
	}{
		{"card1", "Actual Card Name", true},
		{"card2", "Actual Card Name", true},
		{"card3", "Actual Card Name", true},
		{"card4", "https://trello.com/c/unknownID", false}, // cross-board, unresolved
		{"card5", "Regular card name", false},
	}

	cardMap := make(map[string]*trello.Card)
	for _, c := range cards {
		cardMap[c.ID] = c
	}

	for _, tt := range tests {
		t.Run(tt.cardID, func(t *testing.T) {
			card := cardMap[tt.cardID]
			if card.Name != tt.expectedName {
				t.Errorf("card %s name = %q, want %q", tt.cardID, card.Name, tt.expectedName)
			}
			if (card.Due != nil) != tt.expectedDue {
				t.Errorf("card %s hasDue = %v, want %v", tt.cardID, card.Due != nil, tt.expectedDue)
			}
		})
	}
}
