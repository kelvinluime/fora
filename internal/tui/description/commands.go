package description

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/db"
)

type saveBgFocusSessionMessage struct {
	err error
}

func saveBgFocusSession(cardId, cardName, boardName, boardId string, duration, chainLength int) tea.Cmd {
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
		return saveBgFocusSessionMessage{err}
	}
}
