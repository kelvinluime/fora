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

		cards, err := trello.GetCards(currentBoardId)
		if err != nil {
			return preCacheCardsMessage{nil, err}
		}

		return preCacheCardsMessage{cards, nil}
	}
}

type weeklyProgressMessage struct {
	goal      int
	completed int
	err       error
}

func fetchWeeklyProgress() tea.Cmd {
	return func() tea.Msg {
		goal, err := config.GetWeeklyGoal()
		if err != nil {
			return weeklyProgressMessage{err: err}
		}

		now := time.Now()
		loc := now.Location()

		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

		// Find Monday of the current week
		wd := int(today.Weekday()) // Sunday=0, Monday=1, ..., Saturday=6
		if wd == 0 {
			wd = 7
		}
		daysToMonday := wd - 1
		thisMonday := today.AddDate(0, 0, -daysToMonday)
		nextMonday := thisMonday.AddDate(0, 0, 7)

		startUTC := thisMonday.UTC().Format(time.RFC3339)
		endUTC := nextMonday.UTC().Format(time.RFC3339)

		rows, err := db.Query(`SELECT COUNT(*) FROM focus_sessions WHERE end_time >= ? AND end_time < ?`, startUTC, endUTC)
		if err != nil {
			return weeklyProgressMessage{goal: goal, err: err}
		}
		defer rows.Close()

		var completed int
		if rows.Next() {
			rows.Scan(&completed)
		}

		return weeklyProgressMessage{goal: goal, completed: completed}
	}
}

type mondayCommitmentMessage struct {
	show            bool
	lastWeekSessions int
	weeklyGoal      int
	currentWeek     string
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
