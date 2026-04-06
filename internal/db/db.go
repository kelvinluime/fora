package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "github.com/mattn/go-sqlite3"
)

const dbFilename = "fora.db"

var (
	dbOnce  sync.Once
	dbPool  *sql.DB
	dbError error
)

// getPool returns the singleton connection pool, initializing it on first call.
func getPool() (*sql.DB, error) {
	dbOnce.Do(func() {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			dbError = err
			return
		}
		appDir := filepath.Join(homeDir, ".fora")
		dbPool, dbError = sql.Open("sqlite3", filepath.Join(appDir, dbFilename))
		if dbError != nil {
			return
		}
		// SQLite does not support concurrent writers; serialize all access.
		dbPool.SetMaxOpenConns(1)
		dbPool.SetMaxIdleConns(1)
		dbPool.SetConnMaxLifetime(0)
	})
	return dbPool, dbError
}

// CreateDatabaseConnection returns the shared connection pool.
// Callers must NOT call Close() on the returned *sql.DB.
func CreateDatabaseConnection() (*sql.DB, error) {
	return getPool()
}

// ResetPool tears down the singleton pool so that the next call to getPool()
// re-initialises it. Intended only for use in tests that change HOME between
// calls (e.g. withTempHome helpers).
func ResetPool() {
	if dbPool != nil {
		dbPool.Close()
	}
	dbPool = nil
	dbError = nil
	dbOnce = sync.Once{}
}

func Query(statement string, args ...any) (*sql.Rows, error) {
	p, err := getPool()
	if err != nil {
		return nil, err
	}
	return p.Query(statement, args...)
}

func ExecuteQuery(query string, args ...any) (sql.Result, error) {
	p, err := getPool()
	if err != nil {
		return nil, err
	}
	return p.Exec(query, args...)
}

func BeginTx() (*sql.Tx, error) {
	p, err := getPool()
	if err != nil {
		return nil, err
	}
	return p.Begin()
}

// addColumnIfNotExists runs an ALTER TABLE ... ADD COLUMN statement, ignoring
// the error when the column already exists (SQLite's only migration mechanism).
func addColumnIfNotExists(p *sql.DB, stmt string) error {
	_, err := p.Exec(stmt)
	if err != nil && !strings.Contains(err.Error(), "duplicate column name") {
		return err
	}
	return nil
}

func CreateTablesIfNotExist() error {
	p, err := getPool()
	if err != nil {
		return err
	}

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
			board_id text NOT NULL,
			duration integer NOT NULL,
			end_time datetime NOT NULL
		)`,
	}

	for _, tableDDL := range tableDDLs {
		_, execErr := p.Exec(tableDDL)
		if execErr != nil {
			return execErr
		}
	}

	migrations := []string{
		// cards_cache columns
		"ALTER TABLE cards_cache ADD COLUMN order_index integer",
		"ALTER TABLE cards_cache ADD COLUMN pos real",
		"ALTER TABLE cards_cache ADD COLUMN list_pos integer",
		"ALTER TABLE cards_cache ADD COLUMN due datetime",
		"ALTER TABLE cards_cache ADD COLUMN due_complete integer DEFAULT 0",
		"ALTER TABLE cards_cache ADD COLUMN description text DEFAULT ''",
		// focus_sessions columns
		"ALTER TABLE focus_sessions ADD COLUMN board_id text",
		"ALTER TABLE focus_sessions ADD COLUMN intention text",
		"ALTER TABLE focus_sessions ADD COLUMN chain_length integer DEFAULT 0",
		"ALTER TABLE focus_sessions ADD COLUMN distraction_count integer DEFAULT 0",
		"ALTER TABLE focus_sessions ADD COLUMN intention_outcome text",
		"ALTER TABLE focus_sessions ADD COLUMN energy_level integer",
	}

	for _, stmt := range migrations {
		if err := addColumnIfNotExists(p, stmt); err != nil {
			return err
		}
	}

	return nil
}
