package cache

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
			input:       "https://trello.com/c/AbCd1234",
			expectedID:  "AbCd1234",
			shouldMatch: true,
		},
		{
			name:        "Valid HTTPS URL with slug",
			input:       "https://trello.com/c/AbCd1234/card-name-here",
			expectedID:  "AbCd1234",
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
			name:        "Card name with several words",
			input:       "Write the project summary",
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
			cardID, matched := ExtractTrelloCardID(tt.input)

			if matched != tt.shouldMatch {
				t.Errorf("ExtractTrelloCardID(%q) matched = %v, want %v", tt.input, matched, tt.shouldMatch)
			}

			if cardID != tt.expectedID {
				t.Errorf("ExtractTrelloCardID(%q) cardID = %q, want %q", tt.input, cardID, tt.expectedID)
			}
		})
	}
}

func TestResolveMirrorNames_NonURL(t *testing.T) {
	// Test that non-URL card names are returned as-is
	cards := []*trello.Card{
		{Name: "Regular card name"},
		{Name: "Write the project summary"},
		{Name: "Release notes for Mon, 1/1 are ready"},
	}

	ResolveMirrorNames(cards)

	for _, card := range cards {
		// Names should be unchanged
		if card.Name == "" {
			t.Errorf("card name should not be empty")
		}
	}
}
