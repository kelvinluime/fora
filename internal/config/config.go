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

func queryConfig(name string) (*sql.Rows, error) {
	return db.Query("SELECT value FROM config WHERE key = ? ORDER BY created_at DESC LIMIT 1", name)
}

func GetCurrentBoardId() (string, error) {
	rows, queryErr := queryConfig("current_board_id")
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
