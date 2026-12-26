package archived

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/local"
)

type fetchArchivedCardsMessage struct {
	cards []*trello.Card
	err   error
}

func fetchArchivedCards() tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return fetchArchivedCardsMessage{err: err}
		}

		localMode, _ := config.GetLocalMode()
		if localMode {
			cards, err := local.GetArchivedCards(currentBoardId)
			return fetchArchivedCardsMessage{cards: cards, err: err}
		}

		cards, err := trello.GetArchivedCards(currentBoardId)
		if err != nil {
			return fetchArchivedCardsMessage{err: err}
		}

		// A mirror card's Name is literally the URL of the card it
		// references. Its target is often an *open* card on this same
		// board (not itself archived), so it won't be found by indexing
		// the archived batch alone — fetch the board's open cards too as
		// extra resolution context. Best-effort: if this fails, mirror
		// resolution just falls back to whatever the archived batch and
		// cache already cover, rather than failing the whole screen.
		openCards, _, _ := trello.GetCards(currentBoardId)
		cache.ResolveMirrorNames(cards, openCards)
		return fetchArchivedCardsMessage{cards: cards}
	}
}

type restoreCardMessage struct {
	cardID string
	title  string
	err    error
}

// restoreCard un-archives the card, stamping the response with the card's
// own title (not an id) since the caller only needs it for a status message.
//
// Routes by the card ID's own "local_" prefix (how every local-mode ID is
// generated) rather than the current config.GetLocalMode() setting — the
// global mode toggle can have changed since this card was fetched (or the
// list can be showing a stale cached row from an earlier mode), and the ID
// itself is the one thing that's always accurate about where the card
// actually lives.
func restoreCard(cardID, title string) tea.Cmd {
	return func() tea.Msg {
		if strings.HasPrefix(cardID, "local_") {
			err := local.RestoreCard(cardID)
			return restoreCardMessage{cardID: cardID, title: title, err: err}
		}
		err := trello.RestoreCard(cardID)
		return restoreCardMessage{cardID: cardID, title: title, err: err}
	}
}
