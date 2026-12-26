package main_menu

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
)

type createAppFolderIfNotExistMessage struct {
	err error
}

func createAppFolderIfNotExist() tea.Cmd {
	return func() tea.Msg {
		err := config.CreateConfigFileIfNotExist()
		if err != nil {
			return createAppFolderIfNotExistMessage{err}
		}

		return createAppFolderIfNotExistMessage{nil}
	}
}

type createSqlTablesIfNotExistMessage struct {
	err error
}

func createSqlTablesIfNotExist() tea.Cmd {
	return func() tea.Msg {
		err := db.CreateTablesIfNotExist()
		if err != nil {
			return createSqlTablesIfNotExistMessage{err}
		}

		return createSqlTablesIfNotExistMessage{nil}
	}
}

type preCacheCardsMessage struct {
	cards []*trello.Card
	err   error
}

// preCacheCards fetches ALL cards (unfiltered) and resolves mirror names,
// so the task screen cache stays complete.
func preCacheCards() tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return preCacheCardsMessage{nil, err}
		}

		if currentBoardId == "" {
			return preCacheCardsMessage{nil, nil}
		}

		cards, _, err := trello.GetCards(currentBoardId)
		if err != nil {
			return preCacheCardsMessage{nil, err}
		}

		return preCacheCardsMessage{cards, nil}
	}
}

type weeklyProgressMessage struct {
	goal           int
	completed      int
	dailyCompleted int
	currentStreak  int
	yearTotal      int
	err            error
}

// fetchWeeklyProgressSync computes weekly progress stats directly (no
// tea.Cmd indirection). It only reads local focus_sessions data (SQLite,
// fast, no network involved), so the screen calls it synchronously at
// construction time — before its first render — instead of dispatching it
// as an async command and showing stale/zero values for a moment.
func fetchWeeklyProgressSync() weeklyProgressMessage {
	goal, err := config.GetWeeklyGoal()
	if err != nil {
		return weeklyProgressMessage{err: err}
	}

	now := time.Now()
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	// Weekly sessions
	wd := int(today.Weekday())
	if wd == 0 {
		wd = 7
	}
	thisMonday := today.AddDate(0, 0, -(wd - 1))
	nextMonday := thisMonday.AddDate(0, 0, 7)

	weeklyRows, err := db.Query(`SELECT COUNT(*) FROM focus_sessions WHERE end_time >= ? AND end_time < ? AND skipped = 0`,
		thisMonday.UTC().Format(time.RFC3339), nextMonday.UTC().Format(time.RFC3339))
	if err != nil {
		return weeklyProgressMessage{goal: goal, err: err}
	}
	var completed int
	if weeklyRows.Next() {
		weeklyRows.Scan(&completed)
	}
	weeklyRows.Close()

	// Daily sessions
	dailyRows, err := db.Query(`SELECT COUNT(*) FROM focus_sessions WHERE end_time >= ? AND end_time < ? AND skipped = 0`,
		today.UTC().Format(time.RFC3339), today.AddDate(0, 0, 1).UTC().Format(time.RFC3339))
	var dailyCompleted int
	if err == nil {
		if dailyRows.Next() {
			dailyRows.Scan(&dailyCompleted)
		}
		dailyRows.Close()
	}

	// Year total
	yearStart := time.Date(today.Year(), 1, 1, 0, 0, 0, 0, loc).UTC().Format(time.RFC3339)
	yearRows, err := db.Query(`SELECT COUNT(*) FROM focus_sessions WHERE end_time >= ? AND skipped = 0`, yearStart)
	var yearTotal int
	if err == nil {
		if yearRows.Next() {
			yearRows.Scan(&yearTotal)
		}
		yearRows.Close()
	}

	// Current streak: get all distinct session days in last 400 days, compute streak in Go
	streakStart := today.AddDate(0, 0, -400).UTC().Format(time.RFC3339)
	streakRows, err := db.Query(
		`SELECT DISTINCT date(end_time, 'localtime') FROM focus_sessions WHERE end_time >= ? AND skipped = 0 ORDER BY 1 DESC`,
		streakStart)
	var currentStreak int
	if err == nil {
		daySet := make(map[string]bool)
		for streakRows.Next() {
			var day string
			streakRows.Scan(&day)
			daySet[day] = true
		}
		streakRows.Close()
		for d := today; ; d = d.AddDate(0, 0, -1) {
			if daySet[d.Format("2006-01-02")] {
				currentStreak++
			} else {
				break
			}
		}
	}

	return weeklyProgressMessage{
		goal:           goal,
		completed:      completed,
		dailyCompleted: dailyCompleted,
		yearTotal:      yearTotal,
		currentStreak:  currentStreak,
	}
}

func fetchWeeklyProgress() tea.Cmd {
	return func() tea.Msg {
		return fetchWeeklyProgressSync()
	}
}

type mondayCommitmentMessage struct {
	show             bool
	lastWeekSessions int
	weeklyGoal       int
	currentWeek      string
}

func fetchMondayCommitment() tea.Cmd {
	return func() tea.Msg {
		now := time.Now()

		if now.Weekday() != time.Monday {
			return mondayCommitmentMessage{show: false}
		}

		year, week := now.ISOWeek()
		currentWeek := fmt.Sprintf("%d-W%02d", year, week)

		storedWeek, err := config.GetMondayCommitmentWeek()
		if err == nil && storedWeek == currentWeek {
			return mondayCommitmentMessage{show: false}
		}

		loc := now.Location()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

		// Monday of this week (today, since it's Monday)
		thisMonday := today
		lastMonday := thisMonday.AddDate(0, 0, -7)
		prevMonday := thisMonday.AddDate(0, 0, -14)

		thisMondayUTC := thisMonday.UTC().Format(time.RFC3339)
		lastMondayUTC := lastMonday.UTC().Format(time.RFC3339)
		prevMondayUTC := prevMonday.UTC().Format(time.RFC3339)

		// Check that the user has at least 2 prior weeks of data
		priorRows, err := db.Query(
			`SELECT COUNT(*) FROM focus_sessions WHERE end_time >= ? AND end_time < ?`,
			prevMondayUTC, thisMondayUTC,
		)
		if err != nil {
			return mondayCommitmentMessage{show: false}
		}
		var priorCount int
		if priorRows.Next() {
			priorRows.Scan(&priorCount)
		}
		priorRows.Close() // explicit close before opening second query on single-conn pool

		if priorCount == 0 {
			return mondayCommitmentMessage{show: false}
		}

		// Count last week's sessions
		lastWeekRows, err := db.Query(
			`SELECT COUNT(*) FROM focus_sessions WHERE end_time >= ? AND end_time < ?`,
			lastMondayUTC, thisMondayUTC,
		)
		if err != nil {
			return mondayCommitmentMessage{show: false}
		}

		var lastWeekSessions int
		if lastWeekRows.Next() {
			lastWeekRows.Scan(&lastWeekSessions)
		}
		lastWeekRows.Close() // close before next db call to avoid deadlock (maxOpenConns=1)

		weeklyGoal, err := config.GetWeeklyGoal()
		if err != nil {
			weeklyGoal = 20
		}

		return mondayCommitmentMessage{
			show:             true,
			lastWeekSessions: lastWeekSessions,
			weeklyGoal:       weeklyGoal,
			currentWeek:      currentWeek,
		}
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
