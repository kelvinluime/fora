package config

import (
	"database/sql"
	"os"
	"strconv"

	"github.com/kelvinluime/focora/internal/db"
	"github.com/spf13/viper"
)

const (
	appFolder      = ".focora"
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

	var id string
	for rows.Next() {
		rows.Scan(&id)
	}

	return id, nil
}

func CreateConfigFileIfNotExist() error {
	homeDir, userHomeDirErr := os.UserHomeDir()
	if userHomeDirErr != nil {
		return userHomeDirErr
	}

	appDir := homeDir + "/" + appFolder
	if _, isNotExistErr := os.Stat(appDir); os.IsNotExist(isNotExistErr) {
		err := os.Mkdir(appDir, os.ModePerm)
		if err != nil {
			return isNotExistErr
		}
	}

	if _, isNotExistErr := os.Stat(appDir + "/" + configFileName); !os.IsNotExist(isNotExistErr) {
		return nil
	}

	_, createErr := os.Create(appDir + "/" + configFileName)
	if createErr != nil {
		return createErr
	}

	// Write placeholder content to the file
	file, openErr := os.OpenFile(appDir+"/"+configFileName, os.O_APPEND|os.O_WRONLY, os.ModeAppend)
	if openErr != nil {
		return openErr
	}

	file.WriteString("[default]\n")
	file.WriteString("trello_api_key=PUT_YOUR_TRELLO_API_KEY_HERE\n")
	file.WriteString("trello_api_token=PUT_YOUR_TRELLO_API_TOKEN_HERE\n")

	defer file.Close()

	return nil
}

func GetFocusTimerDuration() (int, error) {
	rows, queryErr := queryConfig("focus_timer_duration")
	if queryErr != nil {
		return 25, queryErr
	}

	var duration string
	for rows.Next() {
		rows.Scan(&duration)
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

	var duration string
	for rows.Next() {
		rows.Scan(&duration)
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

func GetCachedTimerState() (int, bool, error) {
	durationRows, queryDurationErr := queryConfig("cached_timer_duration")
	if queryDurationErr != nil {
		return 0, true, nil // Default to 0 if not set
	}

	var duration string
	for durationRows.Next() {
		durationRows.Scan(&duration)
	}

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

	var focused bool
	for focusedRows.Next() {
		var focusedStr string
		focusedRows.Scan(&focusedStr)
		if focusedStr == "true" {
			focused = true
		} else {
			focused = false
		}
	}

	return durationInt, focused, nil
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

	tx.Exec("INSERT OR REPLACE INTO config (key, value) VALUES ('cached_timer_focused', ?)", strconv.FormatBool(focused))
	tx.Exec("INSERT OR REPLACE INTO config (key, value) VALUES ('cached_timer_duration', ?)", strconv.Itoa(duration))

	err := tx.Commit()
	if err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			return rollbackErr
		}
		return err
	}

	return nil
}
