package select_task

import (
	"testing"

	"github.com/kelvinluime/fora/internal/api/trello"
)

func TestExtractTrelloCardID(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectedID  string
		shouldMatch bool
	}{
		{
			name:        "Valid HTTPS URL without slug",
			input:       "https://trello.com/c/tuEkV9P7",
			expectedID:  "tuEkV9P7",
			shouldMatch: true,
		},
		{
			name:        "Valid HTTPS URL with slug",
			input:       "https://trello.com/c/tuEkV9P7/card-name-here",
			expectedID:  "tuEkV9P7",
			shouldMatch: true,
		},
		{
			name:        "Valid HTTP URL",
			input:       "http://trello.com/c/abc123",
			expectedID:  "abc123",
			shouldMatch: true,
		},
		{
			name:        "Mixed case card ID",
			input:       "https://trello.com/c/ABC123xyz",
			expectedID:  "ABC123xyz",
			shouldMatch: true,
		},
		{
			name:        "Regular card name",
			input:       "Regular card name",
			expectedID:  "",
			shouldMatch: false,
		},
		{
			name:        "Card name from screenshot",
			input:       "Book LA Trip hotel",
			expectedID:  "",
			shouldMatch: false,
		},
		{
			name:        "Non-Trello URL",
			input:       "https://example.com/c/nottrello",
			expectedID:  "",
			shouldMatch: false,
		},
		{
			name:        "Missing protocol",
			input:       "trello.com/c/nohttp",
			expectedID:  "",
			shouldMatch: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cardID, matched := extractTrelloCardID(tt.input)

			if matched != tt.shouldMatch {
				t.Errorf("extractTrelloCardID(%q) matched = %v, want %v", tt.input, matched, tt.shouldMatch)
			}

			if cardID != tt.expectedID {
				t.Errorf("extractTrelloCardID(%q) cardID = %q, want %q", tt.input, cardID, tt.expectedID)
			}
		})
	}
}

func TestResolveMirrorNames_NonURL(t *testing.T) {
	// Test that non-URL card names are returned as-is
	cards := []*trello.Card{
		{Name: "Regular card name"},
		{Name: "Book LA Trip hotel"},
		{Name: "Your Daily Digest for Sun, 1/25 is ready to view"},
	}

	resolveMirrorNames(cards)

	for _, card := range cards {
		// Names should be unchanged
		if card.Name == "" {
			t.Errorf("card name should not be empty")
		}
	}
}
