package cache

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/api/trello"
	"github.com/kelvinluime/focora/internal/config"
	"github.com/kelvinluime/focora/internal/db"
)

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

type CacheCardsMessage struct {
	Err error
}

func CacheCards(cards []*trello.Card) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
		if getCurrentBoardErr != nil {
			return CacheCardsMessage{getCurrentBoardErr}
		}

		_, err := db.ExecuteQuery("DELETE FROM cards_cache WHERE board_id = ?", currentBoardId)
		if err != nil {
			return CacheCardsMessage{err}
		}

		for i, card := range cards {
			query := "INSERT INTO cards_cache (id, name, list_name, board_id, order_index, pos) VALUES (?, ?, ?, ?, ?, ?)"
			_, err := db.ExecuteQuery(query, card.ID, card.Name, card.List.Name, currentBoardId, i, card.Pos)
			if err != nil {
				return CacheCardsMessage{
					Err: err,
				}
			}
		}

		return CacheCardsMessage{nil}
	}
}
