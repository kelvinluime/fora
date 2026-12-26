package config

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"

	"github.com/kelvinluime/fora/internal/db"
	"github.com/spf13/viper"
)

const (
	appFolder      = ".fora"
	configFileName = "credential"
	configType     = "ini"
	configPath     = "$HOME"
)

func getConfig(name string) (string, error) {
	viperClient := viper.New()
	viperClient.SetConfigName(appFolder + "/" + configFileName)
	viperClient.SetConfigType(configType)
	viperClient.AddConfigPath(configPath)

	readInConfigErr := viperClient.ReadInConfig()
	if readInConfigErr != nil {
		return "", readInConfigErr
	}

	return viperClient.GetString(name), nil
}

// queryConfig returns the most recently written value for key. The config
// table has no unique constraint on key (every Set* call is a plain INSERT,
// never a real replace), so a key can accumulate many rows over the app's
// lifetime — "most recent" is decided entirely by this ordering.
// created_at has only second resolution (SQLite's CURRENT_TIMESTAMP), so two
// writes to the same key within the same second tie on it; ordering by rowid
// too breaks that tie deterministically in favor of whichever write actually
// happened last, instead of leaving it to SQLite's unspecified tie-break
// order — which could otherwise silently resurface a stale value.
func queryConfig(name string) (*sql.Rows, error) {
	return db.Query("SELECT value FROM config WHERE key = ? ORDER BY created_at DESC, rowid DESC LIMIT 1", name)
}

// currentBoardIdKey is the config key holding the current board id for the
// active mode. Local mode and Trello mode track their current board
// separately, so toggling modes doesn't leave the cards screen pointed at a
// board id that only means something in the other mode.
func currentBoardIdKey() string {
	if enabled, _ := GetLocalMode(); enabled {
		return "local_current_board_id"
	}
	return "current_board_id"
}

func GetCurrentBoardId() (string, error) {
	rows, queryErr := queryConfig(currentBoardIdKey())
	if queryErr != nil {
		return "", queryErr
	}
	defer rows.Close()

	var id string
	for rows.Next() {
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}

	return id, nil
}

// SetCurrentBoardId persists the current board id for the active mode,
// replacing any previous value rather than appending a new row (as the old
// select-board write did — that key grew by one row per board switch).
func SetCurrentBoardId(id string) error {
	key := currentBoardIdKey()
	if _, err := db.ExecuteQuery("DELETE FROM config WHERE key = ?", key); err != nil {
		return err
	}
	_, err := db.ExecuteQuery("INSERT INTO config (key, value) VALUES (?, ?)", key, id)
	return err
}

func CreateConfigFileIfNotExist() error {
	homeDir, userHomeDirErr := os.UserHomeDir()
	if userHomeDirErr != nil {
		return userHomeDirErr
	}

	appDir := filepath.Join(homeDir, appFolder)
	if _, isNotExistErr := os.Stat(appDir); os.IsNotExist(isNotExistErr) {
		if err := os.Mkdir(appDir, 0700); err != nil {
			return err
		}
	}

	configPath := filepath.Join(appDir, configFileName)
	if _, isNotExistErr := os.Stat(configPath); !os.IsNotExist(isNotExistErr) {
		return nil
	}

	file, createErr := os.OpenFile(configPath, os.O_CREATE|os.O_WRONLY, 0600)
	if createErr != nil {
		return createErr
	}
	defer file.Close()

	// Write placeholder content to the file
	lines := []string{
		"[default]\n",
		"trello_api_key=PUT_YOUR_TRELLO_API_KEY_HERE\n",
		"trello_api_token=PUT_YOUR_TRELLO_API_TOKEN_HERE\n",
	}
	for _, line := range lines {
		if _, err := file.WriteString(line); err != nil {
			return err
		}
	}

	return nil
}

func GetFocusTimerDuration() (int, error) {
	rows, queryErr := queryConfig("focus_timer_duration")
	if queryErr != nil {
		return 25, queryErr
	}
	defer rows.Close()

	var duration string
	for rows.Next() {
		if err := rows.Scan(&duration); err != nil {
			return 25, err
		}
	}
	if err := rows.Err(); err != nil {
		return 25, err
	}

	if duration == "" {
		return 25, nil
	}

	durationInt, err := strconv.Atoi(duration)
	if err != nil {
		return 25, nil // Default to 25 minutes if invalid value
	}

	return durationInt, nil
}

func SetFocusTimerDuration(duration int) error {
	query := "INSERT OR REPLACE INTO config (key, value) VALUES ('focus_timer_duration', ?)"
	_, err := db.ExecuteQuery(query, strconv.Itoa(duration))
	return err
}

func GetBreakTimerDuration() (int, error) {
	rows, queryErr := queryConfig("break_timer_duration")
	if queryErr != nil {
		return 5, queryErr
	}
	defer rows.Close()

	var duration string
	for rows.Next() {
		if err := rows.Scan(&duration); err != nil {
			return 5, err
		}
	}
	if err := rows.Err(); err != nil {
		return 5, err
	}

	if duration == "" {
		return 5, nil // Default to 5 minutes if not set
	}

	durationInt, err := strconv.Atoi(duration)
	if err != nil {
		return 5, nil // Default to 5 minutes if invalid value
	}

	return durationInt, nil
}

func SetBreakTimerDuration(duration int) error {
	query := "INSERT OR REPLACE INTO config (key, value) VALUES ('break_timer_duration', ?)"
	_, err := db.ExecuteQuery(query, strconv.Itoa(duration))
	return err
}

func GetWeeklyGoal() (int, error) {
	rows, queryErr := queryConfig("weekly_goal")
	if queryErr != nil {
		return 20, queryErr
	}
	defer rows.Close()

	var goal string
	for rows.Next() {
		if err := rows.Scan(&goal); err != nil {
			return 20, err
		}
	}
	if err := rows.Err(); err != nil {
		return 20, err
	}

	if goal == "" {
		return 20, nil
	}

	goalInt, err := strconv.Atoi(goal)
	if err != nil {
		return 20, nil
	}

	return goalInt, nil
}

func SetWeeklyGoal(goal int) error {
	query := "INSERT OR REPLACE INTO config (key, value) VALUES ('weekly_goal', ?)"
	_, err := db.ExecuteQuery(query, strconv.Itoa(goal))
	return err
}

func GetCachedTimerState() (int, bool, error) {
	durationRows, queryDurationErr := queryConfig("cached_timer_duration")
	if queryDurationErr != nil {
		return 0, true, nil // Default to 0 if not set
	}

	var duration string
	for durationRows.Next() {
		if err := durationRows.Scan(&duration); err != nil {
			durationRows.Close()
			return 0, true, err
		}
	}
	if err := durationRows.Err(); err != nil {
		durationRows.Close()
		return 0, true, err
	}
	durationRows.Close()

	if duration == "" {
		return 0, true, nil // Default to 0 if not set
	}

	durationInt, err := strconv.Atoi(duration)
	if err != nil {
		return 0, true, nil // Default to 0 if invalid value
	}

	focusedRows, queryFocusedErr := queryConfig("cached_timer_focused")
	if queryFocusedErr != nil {
		return durationInt, true, nil // Default to 0 if not set
	}
	defer focusedRows.Close()

	var focused bool
	for focusedRows.Next() {
		var focusedStr string
		if err := focusedRows.Scan(&focusedStr); err != nil {
			return durationInt, true, err
		}
		focused = focusedStr == "true"
	}
	if err := focusedRows.Err(); err != nil {
		return durationInt, true, err
	}

	return durationInt, focused, nil
}

func GetMondayCommitmentWeek() (string, error) {
	rows, queryErr := queryConfig("monday_commitment_week")
	if queryErr != nil {
		return "", queryErr
	}
	defer rows.Close()

	var week string
	if rows.Next() {
		if err := rows.Scan(&week); err != nil {
			return "", err
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return week, nil
}

func SetMondayCommitmentWeek(week string) error {
	query := "INSERT OR REPLACE INTO config (key, value) VALUES ('monday_commitment_week', ?)"
	_, err := db.ExecuteQuery(query, week)
	return err
}

func GetActiveTimerCardID() string {
	rows, err := queryConfig("active_timer_card_id")
	if err != nil {
		return ""
	}
	defer rows.Close()
	var id string
	if rows.Next() {
		rows.Scan(&id)
	}
	return id
}

func SetActiveTimerCardID(cardID string) error {
	_, err := db.ExecuteQuery("INSERT OR REPLACE INTO config (key, value) VALUES ('active_timer_card_id', ?)", cardID)
	return err
}

// GetActiveTimerBoardId returns the board ID the active-timer card (see
// GetActiveTimerCardID) belongs to, so screens outside that board — the
// board list, in particular — can show which board a running/paused timer
// is on.
func GetActiveTimerBoardId() string {
	rows, err := queryConfig("active_timer_board_id")
	if err != nil {
		return ""
	}
	defer rows.Close()
	var id string
	if rows.Next() {
		rows.Scan(&id)
	}
	return id
}

func SetActiveTimerBoardId(boardId string) error {
	_, err := db.ExecuteQuery("INSERT OR REPLACE INTO config (key, value) VALUES ('active_timer_board_id', ?)", boardId)
	return err
}

// GetActiveTimerCardTitle / GetActiveTimerBoardTitle return the card and board
// titles for the active-timer session, persisted so the header and systray can
// still name what's being worked on after an app restart.
func GetActiveTimerCardTitle() string {
	rows, err := queryConfig("active_timer_card_title")
	if err != nil {
		return ""
	}
	defer rows.Close()
	var v string
	if rows.Next() {
		rows.Scan(&v)
	}
	return v
}

func SetActiveTimerCardTitle(title string) error {
	_, err := db.ExecuteQuery("INSERT OR REPLACE INTO config (key, value) VALUES ('active_timer_card_title', ?)", title)
	return err
}

func GetActiveTimerBoardTitle() string {
	rows, err := queryConfig("active_timer_board_title")
	if err != nil {
		return ""
	}
	defer rows.Close()
	var v string
	if rows.Next() {
		rows.Scan(&v)
	}
	return v
}

func SetActiveTimerBoardTitle(title string) error {
	_, err := db.ExecuteQuery("INSERT OR REPLACE INTO config (key, value) VALUES ('active_timer_board_title', ?)", title)
	return err
}

func GetAnonymousMode() (bool, error) {
	rows, queryErr := queryConfig("anonymous_mode")
	if queryErr != nil {
		return false, queryErr
	}
	defer rows.Close()

	var val string
	for rows.Next() {
		if err := rows.Scan(&val); err != nil {
			return false, err
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}

	return val == "true", nil
}

func SetAnonymousMode(enabled bool) error {
	_, err := db.ExecuteQuery("INSERT OR REPLACE INTO config (key, value) VALUES ('anonymous_mode', ?)", strconv.FormatBool(enabled))
	return err
}

func GetLocalMode() (bool, error) {
	rows, queryErr := queryConfig("local_mode")
	if queryErr != nil {
		return false, queryErr
	}
	defer rows.Close()

	var val string
	for rows.Next() {
		if err := rows.Scan(&val); err != nil {
			return false, err
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}

	return val == "true", nil
}

func SetLocalMode(enabled bool) error {
	_, err := db.ExecuteQuery("INSERT OR REPLACE INTO config (key, value) VALUES ('local_mode', ?)", strconv.FormatBool(enabled))
	return err
}

func SetCachedTimerState(duration int, focused bool) error {
	conn, connErr := db.CreateDatabaseConnection()
	if connErr != nil {
		return connErr
	}

	tx, txErr := conn.Begin()
	if txErr != nil {
		return txErr
	}

	if _, err := tx.Exec("INSERT OR REPLACE INTO config (key, value) VALUES ('cached_timer_focused', ?)", strconv.FormatBool(focused)); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec("INSERT OR REPLACE INTO config (key, value) VALUES ('cached_timer_duration', ?)", strconv.Itoa(duration)); err != nil {
		tx.Rollback()
		return err
	}

	err := tx.Commit()
	if err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			return rollbackErr
		}
		return err
	}

	return nil
}
