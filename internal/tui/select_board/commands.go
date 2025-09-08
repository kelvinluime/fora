package select_board

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/api/trello"
	"github.com/kelvinluime/focora/internal/config"
	"github.com/kelvinluime/focora/internal/db"
)

type fetchTrelloBoardsMessage struct {
	boards []*trello.Board
	err    error
}

func fetchTrelloBoards() tea.Cmd {
	return func() tea.Msg {
		boards, err := trello.GetMyBoards()
		if err != nil {
			return fetchTrelloBoardsMessage{nil, err}
		}

		return fetchTrelloBoardsMessage{boards, nil}
	}
}

type insertCurrentBoardIdToConfigTableMessage struct {
	boardTitle string
	err        error
}

func insertCurrentBoardIdToConfigTable(id string, title string) tea.Cmd {
	return func() tea.Msg {
		query := fmt.Sprintf("INSERT INTO config (key, value) VALUES ('current_board_id', '%s')", id)
		_, err := db.ExecuteQuery(query)
		if err != nil {
			return insertCurrentBoardIdToConfigTableMessage{"", err}
		}

		return insertCurrentBoardIdToConfigTableMessage{title, err}
	}
}

type getCurrentBoardTitleMessage struct {
	title string
	err   error
}

func getCurrentBoardTitle() tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return getCurrentBoardTitleMessage{"", err}
		}

		if currentBoardId == "" {
			return getCurrentBoardTitleMessage{"", nil}
		}

		board, err := trello.GetBoard(currentBoardId)
		if err != nil {
			return getCurrentBoardTitleMessage{"", err}
		}

		return getCurrentBoardTitleMessage{board.Name, nil}
	}
}

type cacheBoardsMessage struct {
	err error
}

func cacheBoards(boards []*trello.Board) tea.Cmd {
	return func() tea.Msg {
		_, err := db.ExecuteQuery("DELETE FROM boards_cache")
		if err != nil {
			return cacheBoardsMessage{err}
		}

		for _, board := range boards {
			query := "INSERT INTO boards_cache (id, name, starred, organization_display_name) VALUES (?, ?, ?, ?)"
			_, err := db.ExecuteQuery(query, board.ID, board.Name, board.Starred, board.Organization.DisplayName)
			if err != nil {
				return cacheBoardsMessage{err}
			}
		}

		return cacheBoardsMessage{nil}
	}
}

type queryCachedBoardsMessage struct {
	boards []*trello.Board
	err    error
}

func queryCachedBoards() tea.Cmd {
	return func() tea.Msg {
		rows, err := db.Query("SELECT id, name, starred, organization_display_name FROM boards_cache")
		if err != nil {
			return queryCachedBoardsMessage{nil, err}
		}

		boards := make([]*trello.Board, 0)
		for rows.Next() {
			var board trello.Board
			err := rows.Scan(&board.ID, &board.Name, &board.Starred, &board.Organization.DisplayName)
			if err != nil {
				return queryCachedBoardsMessage{nil, err}
			}

			boards = append(boards, &board)
		}

		return queryCachedBoardsMessage{boards, nil}
	}
}
