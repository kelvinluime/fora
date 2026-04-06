package select_task

import (
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
)

// resolveMirrorNames resolves mirror card names in-place using the card index.
// For same-board mirrors, resolves from the in-memory index.
// For cross-board mirrors, falls back to the previously cached name to avoid
// overwriting a resolved name with a URL.
func resolveMirrorNames(cards []*trello.Card) {
	index := buildCardIndex(cards)
	for _, card := range cards {
		if cardID, isTrelloURL := extractTrelloCardID(card.Name); isTrelloURL {
			if resolved, ok := index[cardID]; ok && resolved.Name != card.Name {
				card.Name = resolved.Name
				card.Due = resolved.Due
				card.DueComplete = resolved.DueComplete
			} else {
				// Cross-board mirror: fall back to cached name if available
				cachedName := queryCachedCardName(card.ID)
				if cachedName != "" {
					if _, isURL := extractTrelloCardID(cachedName); !isURL {
						card.Name = cachedName
					}
				}
			}
		}
	}
}

// queryCachedCardName looks up a single card's cached name by ID.
func queryCachedCardName(cardID string) string {
	rows, err := db.Query("SELECT name FROM cards_cache WHERE id = ? LIMIT 1", cardID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	if rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			return name
		}
	}
	return ""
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

		resolveMirrorNames(cards)
		return fetchTrelloCardsMessage{cards, nil}
	}
}

type getCurrentBoardTitleMessage struct {
	title string
	id    string
	err   error
}

func getCurrentBoardTitle() tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return getCurrentBoardTitleMessage{"", "", err}
		}

		if currentBoardId == "" {
			return getCurrentBoardTitleMessage{"", "", nil}
		}

		board, err := trello.GetBoard(currentBoardId)
		if err != nil {
			return getCurrentBoardTitleMessage{"", "", err}
		}

		return getCurrentBoardTitleMessage{board.Name, board.ID, nil}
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

		query := "SELECT id, name, list_name, pos, due, due_complete FROM cards_cache WHERE board_id = ?"
		rows, err := db.Query(query, currentBoardId)

		if err != nil {
			return queryCachedCardsMessage{nil, err}
		}
		defer rows.Close()

		cards := []*trello.Card{}
		for rows.Next() {
			var card trello.Card
			var pos *float64
			var due *time.Time
			var dueComplete *int
			card.List = &trello.List{}
			err := rows.Scan(&card.ID, &card.Name, &card.List.Name, &pos, &due, &dueComplete)
			if err != nil {
				return queryCachedCardsMessage{nil, err}
			}

			if pos != nil {
				card.Pos = *pos
			}
			if due != nil {
				card.Due = due
			}
			if dueComplete != nil && *dueComplete == 1 {
				card.DueComplete = true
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

		resolveMirrorNames(cards)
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

		resolveMirrorNames(cards)
		return moveTaskLeftMessage{nil, prevList.Name, cards}
	}
}

type archiveTaskMessage struct {
	err   error
	cards []*trello.Card
}

func archiveTask(cardID string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return archiveTaskMessage{err, nil}
		}

		err = trello.ArchiveCard(cardID)
		if err != nil {
			return archiveTaskMessage{err, nil}
		}

		// Fetch updated cards after archiving
		cards, err := trello.GetCards(currentBoardId)
		if err != nil {
			return archiveTaskMessage{err, nil}
		}

		resolveMirrorNames(cards)
		return archiveTaskMessage{nil, cards}
	}
}
