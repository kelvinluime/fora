package cache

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
			ShortLink: "AbCd1234",
			Name:      "Actual Card Name",
			Due:       &due,
		},
		{
			ID:   "card2",
			Name: "https://trello.com/c/AbCd1234",
		},
		{
			ID:   "card3",
			Name: "https://trello.com/c/AbCd1234/some-slug",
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

	ResolveMirrorNames(cards)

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

// TestResolveMirrorNames_ExtraIndex covers the case that motivated it: a
// batch (e.g. archived cards) that mirrors a card outside that batch but
// still on the same board (e.g. an open card) — the target must be found via
// extraIndex, not just within cards itself.
func TestResolveMirrorNames_ExtraIndex(t *testing.T) {
	cards := []*trello.Card{
		{
			ID:   "archived1",
			Name: "https://trello.com/c/openCard1",
		},
	}
	openCards := []*trello.Card{
		{
			ID:        "open1",
			ShortLink: "openCard1",
			Name:      "The Real Open Card",
		},
	}

	ResolveMirrorNames(cards, openCards)

	if cards[0].Name != "The Real Open Card" {
		t.Errorf("name = %q, want resolved via extraIndex", cards[0].Name)
	}
	// extraIndex must not be mutated or included in the returned cards.
	if len(cards) != 1 {
		t.Errorf("len(cards) = %d, want 1 (extraIndex must not be appended into cards)", len(cards))
	}
	if openCards[0].Name != "The Real Open Card" {
		t.Errorf("extraIndex card was mutated: %q", openCards[0].Name)
	}
}
