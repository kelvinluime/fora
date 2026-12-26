package timer

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/db"
)

type getCompletedFocusSessionsTodayMessage struct {
	count int
	err   error
}

func getCompletedFocusSessionsToday() tea.Cmd {
	return func() tea.Msg {
		count, err := completedFocusSessionsToday()
		return getCompletedFocusSessionsTodayMessage{count, err}
	}
}

// completedFocusSessionsToday counts non-skipped focus sessions finished today
// (local time). Cheap local SQLite COUNT — safe to call synchronously from
// NewTimerScreen so the first frame renders the right "session N of M".
func completedFocusSessionsToday() (int, error) {
	now := time.Now()
	startLocal := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	endLocal := startLocal.Add(24 * time.Hour)

	rows, err := db.Query(`
		SELECT COUNT(*)
		FROM focus_sessions
		WHERE end_time >= ? AND end_time < ?
		  AND skipped = 0
	`, startLocal.UTC().Format(time.RFC3339), endLocal.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var count int
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			return 0, err
		}
	}
	return count, nil
}
