package cache

import (
	"regexp"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
)

var trelloURLRegexp = regexp.MustCompile(`^https?://trello\.com/c/[a-zA-Z0-9]+`)

type CacheBoardTitleMessage struct {
	Err error
}

func CacheBoardTitle(boardTitle string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
		if getCurrentBoardErr != nil {
			return QueryCachedBoardTitleMessage{"", getCurrentBoardErr}
		}

		if currentBoardId == "" {
			return QueryCachedBoardTitleMessage{"", nil}
		}

		query := "INSERT INTO board_title_cache (id, title) VALUES (?, ?)"
		_, err := db.ExecuteQuery(query, currentBoardId, boardTitle)
		if err != nil {
			return CacheBoardTitleMessage{err}
		}

		return CacheBoardTitleMessage{nil}
	}
}

type QueryCachedBoardTitleMessage struct {
	Title string
	Err   error
}

func QueryCachedBoardTitle() tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return QueryCachedBoardTitleMessage{"", err}
		}

		if currentBoardId == "" {
			return QueryCachedBoardTitleMessage{"", nil}
		}

		rows, err := db.Query("SELECT title FROM board_title_cache WHERE id = ?", currentBoardId)
		if err != nil {
			return QueryCachedBoardTitleMessage{"", err}
		}
		defer rows.Close()

		var title string
		for rows.Next() {
			err := rows.Scan(&title)
			if err != nil {
				return QueryCachedBoardTitleMessage{"", err}
			}
		}

		return QueryCachedBoardTitleMessage{title, nil}
	}
}

type QueryCachedDescriptionMessage struct {
	CardID      string
	Description string
	Found       bool
	Err         error
}

func QueryCachedDescription(cardID string) tea.Cmd {
	return func() tea.Msg {
		rows, err := db.Query("SELECT description FROM cards_cache WHERE id = ?", cardID)
		if err != nil {
			return QueryCachedDescriptionMessage{cardID, "", false, err}
		}
		defer rows.Close()

		if rows.Next() {
			var desc *string
			if err := rows.Scan(&desc); err != nil {
				return QueryCachedDescriptionMessage{cardID, "", false, err}
			}
			if desc != nil {
				return QueryCachedDescriptionMessage{cardID, *desc, true, nil}
			}
		}

		return QueryCachedDescriptionMessage{cardID, "", false, nil}
	}
}

type CacheDescriptionMessage struct {
	Err error
}

func CacheDescription(cardID, description string) tea.Cmd {
	return func() tea.Msg {
		_, err := db.ExecuteQuery("UPDATE cards_cache SET description = ? WHERE id = ?", description, cardID)
		return CacheDescriptionMessage{err}
	}
}

type CacheCardsMessage struct {
	Err error
}

func CacheCards(cards []*trello.Card) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
		if getCurrentBoardErr != nil {
			return CacheCardsMessage{getCurrentBoardErr}
		}

		// Snapshot existing resolved mirror card data before overwriting, so we
		// never replace resolved names/dates with raw URL data.
		type cachedCard struct {
			name        string
			due         *time.Time
			dueComplete int
			description string
		}
		cachedMirrors := make(map[string]cachedCard)
		rows, err := db.Query("SELECT id, name, due, due_complete, description FROM cards_cache WHERE board_id = ?", currentBoardId)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, name string
				var due *time.Time
				var dueComplete *int
				var desc *string
				if rows.Scan(&id, &name, &due, &dueComplete, &desc) == nil {
					dc := 0
					if dueComplete != nil {
						dc = *dueComplete
					}
					d := ""
					if desc != nil {
						d = *desc
					}
					cachedMirrors[id] = cachedCard{name: name, due: due, dueComplete: dc, description: d}
				}
			}
		}

		tx, err := db.BeginTx()
		if err != nil {
			return CacheCardsMessage{err}
		}
		defer tx.Rollback()

		if _, err := tx.Exec("DELETE FROM cards_cache WHERE board_id = ?", currentBoardId); err != nil {
			return CacheCardsMessage{err}
		}

		for i, card := range cards {
			name := card.Name
			due := card.Due
			var dueComplete int
			if card.DueComplete {
				dueComplete = 1
			}
			description := ""

			// Preserve previously cached data
			if cached, ok := cachedMirrors[card.ID]; ok {
				description = cached.description
				// If the name is still a URL, preserve the resolved name/due
				if trelloURLRegexp.MatchString(name) {
					name = cached.name
					due = cached.due
					dueComplete = cached.dueComplete
				}
			}

			query := "INSERT INTO cards_cache (id, name, list_name, board_id, order_index, pos, due, due_complete, description) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)"
			if _, err := tx.Exec(query, card.ID, name, card.List.Name, currentBoardId, i, card.Pos, due, dueComplete, description); err != nil {
				return CacheCardsMessage{Err: err}
			}
		}

		if err := tx.Commit(); err != nil {
			return CacheCardsMessage{err}
		}

		return CacheCardsMessage{nil}
	}
}
