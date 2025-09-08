package main_menu

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/api/trello"
	"github.com/kelvinluime/focora/internal/config"
	"github.com/kelvinluime/focora/internal/db"
)

var includedListNames = map[string]struct{}{
	"to do": {},
	"doing": {},
}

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

type fetchTrelloCardsMessage struct {
	cards []*trello.Card
	err   error
}

func fetchTrelloCards() tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return fetchTrelloCardsMessage{nil, err}
		}

		cards, err := trello.GetCards(currentBoardId)
		if err != nil {
			return fetchTrelloCardsMessage{nil, err}
		}

		filteredCards := []*trello.Card{}

		for i := len(cards) - 1; i >= 0; i-- {
			card := cards[i]
			if _, ok := includedListNames[strings.ToLower(card.List.Name)]; !ok {
				continue
			}
			filteredCards = append(filteredCards, card)
		}

		return fetchTrelloCardsMessage{filteredCards, nil}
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
