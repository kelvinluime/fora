package db

import (
	"database/sql"
	"os"

	_ "github.com/mattn/go-sqlite3"
)

const dbFilename = "focora.db"

func CreateDatabaseConnection() (*sql.DB, error) {
	homeDir, userHomeDirErr := os.UserHomeDir()
	if userHomeDirErr != nil {
		return nil, userHomeDirErr
	}

	appDir := homeDir + "/.focora"
	db, dbErr := sql.Open("sqlite3", appDir+"/"+dbFilename)
	if dbErr != nil {
		return nil, dbErr
	}

	return db, nil
}

func Query(statement string, args ...any) (*sql.Rows, error) {
	db, dbErr := CreateDatabaseConnection()
	if dbErr != nil {
		return nil, dbErr
	}

	rows, queryErr := db.Query(statement, args...)
	if queryErr != nil {
		return nil, queryErr
	}

	db.Close()
	return rows, nil
}

func ExecuteQuery(query string, args ...any) (sql.Result, error) {
	db, dbErr := CreateDatabaseConnection()
	if dbErr != nil {
		return nil, dbErr
	}

	res, execErr := db.Exec(query, args...)
	if execErr != nil {
		return nil, execErr
	}

	db.Close()
	return res, nil
}

func CreateTablesIfNotExist() error {
	tableDDLs := []string{
		`
		CREATE TABLE IF NOT EXISTS config (
			key text NOT NULL,
			value text NOT NULL,
			created_at datetime DEFAULT CURRENT_TIMESTAMP
		)`,
		`
		CREATE TABLE IF NOT EXISTS boards_cache (
			id text NOT NULL,
			name text NOT NULL,
			starred integer NOT NULL,
			organization_display_name text NOT NULL
		)`,
		`
		CREATE TABLE IF NOT EXISTS cards_cache (
			id text NOT NULL,
			name text NOT NULL,
			list_name text NOT NULL,
			board_id text NOT NULL,
			order_index integer NOT NULL
		)`,
		`
		CREATE TABLE IF NOT EXISTS board_title_cache (
			id text NOT NULL,
			title text NOT NULL
		)`,
		`
		CREATE TABLE IF NOT EXISTS focus_sessions (
			card_id text NOT NULL,
			card_name text NOT NULL,
			board_name text NOT NULL,
			duration integer NOT NULL,
			end_time datetime NOT NULL
		)`,
	}

	db, dbErr := CreateDatabaseConnection()
	if dbErr != nil {
		return dbErr
	}

	for _, tableDDL := range tableDDLs {
		_, execErr := db.Exec(tableDDL)
		if execErr != nil {
			return execErr
		}
	}

	// Add order_index column if it doesn't exist
	_, err := db.Exec("ALTER TABLE cards_cache ADD COLUMN order_index integer")
	if err != nil {
		// Ignore error if column already exists
	}

	// Add pos column if it doesn't exist
	_, err = db.Exec("ALTER TABLE cards_cache ADD COLUMN pos real")
	if err != nil {
		// Ignore error if column already exists
	}

	// Add list_pos column if it doesn't exist
	_, err = db.Exec("ALTER TABLE cards_cache ADD COLUMN list_pos integer")
	if err != nil {
		// Ignore error if column already exists
	}

	db.Close()
	return nil
}
