package timer

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
)

type getCompletedFocusSessionsTodayMessage struct {
	count int
	err   error
}

func getCompletedFocusSessionsToday() tea.Cmd {
	return func() tea.Msg {
		// Get current time in the local time zone (e.g. system time zone)
		now := time.Now()
		loc := now.Location() // local time zone (respects DST)

		// Get the start and end of "today" in local time
		startLocal := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		endLocal := startLocal.Add(24 * time.Hour)

		// Convert to UTC for querying against UTC timestamps
		startUTC := startLocal.UTC().Format(time.RFC3339)
		endUTC := endLocal.UTC().Format(time.RFC3339)

		query := `
			SELECT COUNT(*) 
			FROM focus_sessions 
			WHERE end_time >= ? AND end_time < ?
		`

		rows, err := db.Query(query, startUTC, endUTC)
		if err != nil {
			return getCompletedFocusSessionsTodayMessage{0, err}
		}
		defer rows.Close()

		var count int
		if rows.Next() {
			if err := rows.Scan(&count); err != nil {
				return getCompletedFocusSessionsTodayMessage{0, err}
			}
		}

		return getCompletedFocusSessionsTodayMessage{count, nil}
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

type reloadCachedTimerStateMessage struct {
	duration int
	focused  bool
}

func reloadCachedTimerState() tea.Cmd {
	return func() tea.Msg {
		duration, focused, _ := config.GetCachedTimerState()
		return reloadCachedTimerStateMessage{duration, focused}
	}
}

type saveNewFocusSessionMessage struct {
	err error
}

func saveNewFocusSession(cardId, cardName, boardName, boardId string, duration, chainLength int) tea.Cmd {
	return func() tea.Msg {
		_, err := db.ExecuteQuery(
			"INSERT INTO focus_sessions (card_id, card_name, board_name, board_id, duration, end_time, chain_length) VALUES (?, ?, ?, ?, ?, ?, ?)",
			cardId,
			cardName,
			boardName,
			boardId,
			duration,
			time.Now().UTC().Format(time.RFC3339),
			chainLength,
		)
		return saveNewFocusSessionMessage{err}
	}
}
