package select_task

import (
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/api/trello"
	"github.com/kelvinluime/focora/internal/config"
	"github.com/kelvinluime/focora/internal/db"
)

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

		return fetchTrelloCardsMessage{cards, nil}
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

type queryCachedCardsMessage struct {
	cards []*trello.Card
	err   error
}

func queryCachedCards() tea.Cmd {
	return func() tea.Msg {
		currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
		if getCurrentBoardErr != nil {
			return queryCachedCardsMessage{nil, getCurrentBoardErr}
		}

		query := "SELECT id, name, list_name, pos FROM cards_cache WHERE board_id = ?"
		rows, err := db.Query(query, currentBoardId)

		if err != nil {
			return queryCachedCardsMessage{nil, err}
		}

		cards := []*trello.Card{}
		for rows.Next() {
			var card trello.Card
			var pos *float64
			card.List = &trello.List{}
			err := rows.Scan(&card.ID, &card.Name, &card.List.Name, &pos)
			if err != nil {
				return queryCachedCardsMessage{nil, err}
			}

			// Set pos field (handle NULL values from older cache entries)
			if pos != nil {
				card.Pos = *pos
			}

			cards = append(cards, &card)
		}

		return queryCachedCardsMessage{cards, nil}
	}
}

type addTaskMessage struct {
	card *trello.Card
	err  error
}

func addTask(title string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return addTaskMessage{nil, err}
		}

		board, err := trello.GetBoard(currentBoardId)
		if err != nil {
			return addTaskMessage{nil, err}
		}

		lists, err := board.GetLists()
		if err != nil {
			return addTaskMessage{nil, err}
		}

		var doingList *trello.List
		for _, list := range lists {
			if strings.EqualFold(strings.ToLower(list.Name), "doing") {
				doingList = list
				break
			}
		}

		if doingList == nil {
			return addTaskMessage{nil, errors.New("no 'doing' list found")}
		}

		newCard := trello.Card{
			Name: title,
			List: doingList,
		}
		addCardErr := doingList.AddCard(&newCard)
		if addCardErr != nil {
			return addTaskMessage{nil, addCardErr}
		}

		return addTaskMessage{&newCard, nil}

	}
}

type moveTaskRightMessage struct {
	err      error
	listName string
	cards    []*trello.Card
}

func moveTaskRight(cardID string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return moveTaskRightMessage{err, "", nil}
		}

		board, err := trello.GetBoard(currentBoardId)
		if err != nil {
			return moveTaskRightMessage{err, "", nil}
		}

		card, err := trello.GetCard(cardID)
		if err != nil {
			return moveTaskRightMessage{err, "", nil}
		}

		if card.List == nil {
			return moveTaskRightMessage{errors.New("card has no list assigned"), "", nil}
		}

		lists, err := board.GetLists()
		if err != nil {
			return moveTaskRightMessage{err, "", nil}
		}

		var nextList *trello.List
		for i, list := range lists {
			if list.ID == card.List.ID {
				if i+1 < len(lists) {
					nextList = lists[i+1]
				}
				break
			}
		}

		if nextList == nil {
			return moveTaskRightMessage{errors.New("no next list found"), "", nil}
		}

		err = card.Update(trello.Arguments{"idList": nextList.ID})
		if err != nil {
			return moveTaskRightMessage{err, "", nil}
		}

		// Fetch updated cards after the move
		cards, err := trello.GetCards(currentBoardId)
		if err != nil {
			return moveTaskRightMessage{err, "", nil}
		}

		return moveTaskRightMessage{nil, nextList.Name, cards}
	}
}

type moveTaskLeftMessage struct {
	err      error
	listName string
	cards    []*trello.Card
}

func moveTaskLeft(cardID string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return moveTaskLeftMessage{err, "", nil}
		}

		board, err := trello.GetBoard(currentBoardId)
		if err != nil {
			return moveTaskLeftMessage{err, "", nil}
		}

		card, err := trello.GetCard(cardID)
		if err != nil {
			return moveTaskLeftMessage{err, "", nil}
		}

		if card.List == nil {
			return moveTaskLeftMessage{errors.New("card has no list assigned"), "", nil}
		}

		lists, err := board.GetLists()
		if err != nil {
			return moveTaskLeftMessage{err, "", nil}
		}

		var prevList *trello.List
		for i, list := range lists {
			if list.ID == card.List.ID {
				if i-1 >= 0 {
					prevList = lists[i-1]
				}
				break
			}
		}

		if prevList == nil {
			return moveTaskLeftMessage{errors.New("no previous list found"), "", nil}
		}

		err = card.Update(trello.Arguments{"idList": prevList.ID})
		if err != nil {
			return moveTaskLeftMessage{err, "", nil}
		}

		// Fetch updated cards after the move
		cards, err := trello.GetCards(currentBoardId)
		if err != nil {
			return moveTaskLeftMessage{err, "", nil}
		}

		return moveTaskLeftMessage{nil, prevList.Name, cards}
	}
}
