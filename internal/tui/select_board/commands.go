package select_board

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/local"
)

type fetchTrelloBoardsMessage struct {
	boards []*trello.Board
	err    error
}

func fetchTrelloBoards() tea.Cmd {
	return func() tea.Msg {
		localMode, _ := config.GetLocalMode()
		if localMode {
			boards, err := local.GetBoards()
			return fetchTrelloBoardsMessage{boards, err}
		}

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

		localMode, _ := config.GetLocalMode()
		if localMode {
			board, err := local.GetBoard(currentBoardId)
			if err != nil {
				return getCurrentBoardTitleMessage{"", nil}
			}
			return getCurrentBoardTitleMessage{board.Name, nil}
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

// queryCachedBoardsSync reads cached boards directly (no tea.Cmd
// indirection). It's a fast local SQLite read, so the screen calls it
// synchronously at construction time — before its first render — instead
// of dispatching it as an async command and showing an empty first frame.
func queryCachedBoardsSync() ([]*trello.Board, error) {
	rows, err := db.Query("SELECT id, name, starred, organization_display_name FROM boards_cache")
	if err != nil {
		return nil, err
	}

	boards := make([]*trello.Board, 0)
	for rows.Next() {
		var board trello.Board
		err := rows.Scan(&board.ID, &board.Name, &board.Starred, &board.Organization.DisplayName)
		if err != nil {
			return nil, err
		}

		boards = append(boards, &board)
	}

	return boards, nil
}

type createLocalBoardMessage struct {
	board *trello.Board
	err   error
}

func createLocalBoardCmd(name string) tea.Cmd {
	return func() tea.Msg {
		board, err := local.CreateBoard(name)
		return createLocalBoardMessage{board, err}
	}
}

type createTrelloBoardMessage struct {
	board *trello.Board
	err   error
}

func createTrelloBoardCmd(name string) tea.Cmd {
	return func() tea.Msg {
		board, err := trello.CreateBoard(name)
		return createTrelloBoardMessage{board, err}
	}
}

type archiveBoardMessage struct {
	boardID string
	err     error
}

func archiveBoardCmd(boardID string) tea.Cmd {
	return func() tea.Msg {
		localMode, _ := config.GetLocalMode()
		var err error
		if localMode {
			err = local.ArchiveBoard(boardID)
		} else {
			err = trello.ArchiveBoard(boardID)
		}
		return archiveBoardMessage{boardID, err}
	}
}

type starBoardMessage struct {
	boardID       string
	originalTitle string
	starred       bool
	err           error
}

func starBoardCmd(boardID, originalTitle string, currentlyStarred bool) tea.Cmd {
	return func() tea.Msg {
		newStarred := !currentlyStarred
		localMode, _ := config.GetLocalMode()

		var err error
		if localMode {
			err = local.StarBoard(boardID, newStarred)
		} else if newStarred {
			err = trello.StarBoard(boardID)
		} else {
			err = trello.UnstarBoard(boardID)
		}

		return starBoardMessage{boardID, originalTitle, newStarred, err}
	}
}
