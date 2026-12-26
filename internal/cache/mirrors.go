package cache

import (
	"regexp"

	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/db"
)

var trelloCardURLRegexp = regexp.MustCompile(`^https?://trello\.com/c/([a-zA-Z0-9]+)`)

// ExtractTrelloCardID extracts the card ID from a Trello card URL.
// URLs can be in format: https://trello.com/c/CARDID or https://trello.com/c/CARDID/card-name
func ExtractTrelloCardID(url string) (string, bool) {
	matches := trelloCardURLRegexp.FindStringSubmatch(url)
	if len(matches) > 1 {
		return matches[1], true
	}
	return "", false
}

// BuildCardIndex builds a map from card short ID to card for in-memory mirror resolution.
func BuildCardIndex(cards []*trello.Card) map[string]*trello.Card {
	index := make(map[string]*trello.Card, len(cards))
	for _, card := range cards {
		index[card.ShortLink] = card
		index[card.ID] = card
	}
	return index
}

// QueryCachedCardName looks up a single card's cached name by ID.
func QueryCachedCardName(cardID string) string {
	rows, err := db.Query("SELECT name FROM cards_cache WHERE id = ? LIMIT 1", cardID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	if rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			return name
		}
	}
	return ""
}

// ResolveMirrorNames resolves mirror card names in cards, in-place. A
// "mirror" card's Name is literally the URL of the card it references.
// Resolves from an index built from cards plus any extraIndex batches (e.g.
// the board's open cards, when cards is a subset — like just the archived
// ones — that might mirror a card outside that subset but still on the same
// board). extraIndex cards are reference only; only cards is mutated. For a
// mirror whose target isn't found in the index at all (a true cross-board
// reference), falls back to the target's previously cached name to avoid
// leaving a raw URL where a real title was known.
func ResolveMirrorNames(cards []*trello.Card, extraIndex ...[]*trello.Card) {
	indexSource := make([]*trello.Card, 0, len(cards))
	indexSource = append(indexSource, cards...)
	for _, extra := range extraIndex {
		indexSource = append(indexSource, extra...)
	}
	index := BuildCardIndex(indexSource)
	for _, card := range cards {
		if cardID, isTrelloURL := ExtractTrelloCardID(card.Name); isTrelloURL {
			if resolved, ok := index[cardID]; ok && resolved.Name != card.Name {
				card.Name = resolved.Name
				card.Due = resolved.Due
				card.DueComplete = resolved.DueComplete
			} else {
				// Cross-board mirror: fall back to cached name if available
				cachedName := QueryCachedCardName(card.ID)
				if cachedName != "" {
					if _, isURL := ExtractTrelloCardID(cachedName); !isURL {
						card.Name = cachedName
					}
				}
			}
		}
	}
}
