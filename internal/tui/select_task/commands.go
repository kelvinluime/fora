package select_task

import (
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/local"
)

type fetchTrelloCardsMessage struct {
	cards []*trello.Card
	lists []*trello.List
	err   error
	gen   int
}

// fetchTrelloCards fetches cards, stamping the response with gen so a stale
// response (superseded by a move/action dispatched after this one) can be
// dropped instead of overwriting newer state.
func fetchTrelloCards(gen int) tea.Cmd {
	return func() tea.Msg {
		msg := fetchTrelloCardsResult()
		msg.gen = gen
		return msg
	}
}

func fetchTrelloCardsResult() fetchTrelloCardsMessage {
	currentBoardId, err := config.GetCurrentBoardId()
	if err != nil {
		return fetchTrelloCardsMessage{err: err}
	}

	localMode, _ := config.GetLocalMode()
	if localMode {
		cards, lists, err := local.GetCards(currentBoardId)
		return fetchTrelloCardsMessage{cards: cards, lists: lists, err: err}
	}

	cards, lists, err := trello.GetCards(currentBoardId)
	if err != nil {
		return fetchTrelloCardsMessage{err: err}
	}

	cache.ResolveMirrorNames(cards)
	return fetchTrelloCardsMessage{cards: cards, lists: lists}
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

		localMode, _ := config.GetLocalMode()
		if localMode {
			board, err := local.GetBoard(currentBoardId)
			if err != nil {
				return getCurrentBoardTitleMessage{"", "", nil}
			}
			return getCurrentBoardTitleMessage{board.Name, board.ID, nil}
		}

		board, err := trello.GetBoard(currentBoardId)
		if err != nil {
			return getCurrentBoardTitleMessage{"", "", err}
		}

		return getCurrentBoardTitleMessage{board.Name, board.ID, nil}
	}
}

// queryCachedCardsSync reads cached cards directly (no tea.Cmd indirection).
// It's a fast local SQLite read, so the screen calls it synchronously at
// construction time — before its first render — instead of dispatching it
// as an async command and showing an empty first frame.
func queryCachedCardsSync() ([]*trello.Card, error) {
	currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
	if getCurrentBoardErr != nil {
		return nil, getCurrentBoardErr
	}

	query := "SELECT id, name, list_name, pos, due, due_complete, description, attachment_count FROM cards_cache WHERE board_id = ?"
	rows, err := db.Query(query, currentBoardId)

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := []*trello.Card{}
	for rows.Next() {
		var card trello.Card
		var pos *float64
		var due *time.Time
		var dueComplete *int
		var desc *string
		var attachmentCount *int
		card.List = &trello.List{}
		err := rows.Scan(&card.ID, &card.Name, &card.List.Name, &pos, &due, &dueComplete, &desc, &attachmentCount)
		if err != nil {
			return nil, err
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
		if desc != nil {
			card.Desc = *desc
		}
		if attachmentCount != nil {
			card.Badges.Attachments = *attachmentCount
		}

		cards = append(cards, &card)
	}

	return cards, nil
}

type renameTaskMessage struct {
	cardID   string
	newTitle string
	err      error
}

func renameTask(cardID, title string) tea.Cmd {
	return func() tea.Msg {
		localMode, _ := config.GetLocalMode()
		if localMode {
			err := local.UpdateCardName(cardID, title)
			return renameTaskMessage{cardID: cardID, newTitle: title, err: err}
		}

		err := trello.UpdateCardName(cardID, title)
		return renameTaskMessage{cardID: cardID, newTitle: title, err: err}
	}
}

type addTaskMessage struct {
	card *trello.Card
	err  error
}

// addTask creates a new card in the list named listName — the list the
// cursor was on when 'n' was pressed, or the screen's own fallback to the
// first known list if nothing was selected. An empty listName here means
// the screen doesn't know any list name yet (board still loading), so this
// errors rather than guessing one.
//
// When hasPos is true, pos is the target Trello position (see
// findAdjacentCardPos) that places the new card right after the card the
// cursor was on, instead of wherever the API defaults new cards to (which
// this app displays as the very top of the list).
//
// The list is resolved by name at call time rather than relying on a
// pre-built name->ID map on the model: that map is only populated once a
// live Trello fetch completes, but the tasks screen shows cached cards
// immediately on open (before that fetch resolves), so a stale/empty map
// would silently misroute the new card to whatever fallback it defaulted to.
func addTask(title, listName string, pos float64, hasPos bool) tea.Cmd {
	return func() tea.Msg {
		if listName == "" {
			return addTaskMessage{nil, fmt.Errorf("board still loading — try again in a moment")}
		}

		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return addTaskMessage{nil, err}
		}

		targetName := listName

		localMode, _ := config.GetLocalMode()

		if localMode {
			list, err := local.FindListByName(currentBoardId, targetName)
			if err != nil {
				return addTaskMessage{nil, err}
			}
			if list == nil {
				return addTaskMessage{nil, fmt.Errorf("list %q not found", targetName)}
			}
			card, err := local.AddCard(currentBoardId, list.ID, title, pos, hasPos)
			return addTaskMessage{card, err}
		}

		list, err := trello.FindListByName(currentBoardId, targetName)
		if err != nil {
			return addTaskMessage{nil, err}
		}
		if list == nil {
			return addTaskMessage{nil, fmt.Errorf("list %q not found", targetName)}
		}
		card, err := trello.AddCard(currentBoardId, list.ID, title, pos, hasPos)
		return addTaskMessage{card, err}
	}
}

type moveCardMessage struct {
	err      error
	cardID   string
	listName string
	atEnd    bool
	gen      int
}

// moveCardToList moves the card, stamping the response with gen so a stale
// response (superseded by another move dispatched after this one, e.g. from
// rapid repeated keypresses) gets dropped instead of clobbering newer state.
// atEnd is where the card should land in THIS APP's own rendering, which
// sorts cards within a list by Trello position descending — newest first,
// see sortCardsByList — not Trello's own ascending order. So a card destined
// for the app's front needs the numerically highest position in that list
// (Trello's "bottom"), and one destined for the app's end needs the lowest
// (Trello's "top") — the reverse of what the words suggest.
func moveCardToList(cardID, targetListID, targetListName string, atEnd bool, gen int) tea.Cmd {
	return func() tea.Msg {
		localMode, _ := config.GetLocalMode()
		if localMode {
			err := local.MoveCardToList(cardID, targetListID, atEnd)
			return moveCardMessage{err, cardID, targetListName, atEnd, gen}
		}
		trelloPos := "bottom"
		if atEnd {
			trelloPos = "top"
		}
		err := trello.MoveCardToList(cardID, targetListID, trelloPos)
		return moveCardMessage{err, cardID, targetListName, atEnd, gen}
	}
}

type moveTaskRightMessage struct {
	err      error
	cardID   string
	listName string
	cards    []*trello.Card
	lists    []*trello.List
	gen      int
}

// moveTaskRight moves the card to the next list, stamping the response with
// gen so a stale response can be dropped instead of overwriting newer state,
// and with cardID so the UI can re-select the card at its new position.
func moveTaskRight(cardID string, gen int) tea.Cmd {
	return func() tea.Msg {
		msg := moveTaskRightResult(cardID)
		msg.gen = gen
		msg.cardID = cardID
		return msg
	}
}

func moveTaskRightResult(cardID string) moveTaskRightMessage {
	currentBoardId, err := config.GetCurrentBoardId()
	if err != nil {
		return moveTaskRightMessage{err: err}
	}

	localMode, _ := config.GetLocalMode()
	if localMode {
		card, err := local.GetCard(cardID)
		if err != nil {
			return moveTaskRightMessage{err: err}
		}
		if card.List == nil {
			return moveTaskRightMessage{err: errors.New("card has no list assigned")}
		}
		lists, err := local.GetLists(currentBoardId)
		if err != nil {
			return moveTaskRightMessage{err: err}
		}
		var nextList *trello.List
		for i, l := range lists {
			if l.ID == card.List.ID && i+1 < len(lists) {
				nextList = lists[i+1]
				break
			}
		}
		if nextList == nil {
			return moveTaskRightMessage{err: errors.New("no next list found")}
		}
		if err := local.MoveCardToList(cardID, nextList.ID, false); err != nil {
			return moveTaskRightMessage{err: err}
		}
		cards, lists, err := local.GetCards(currentBoardId)
		return moveTaskRightMessage{listName: nextList.Name, cards: cards, lists: lists, err: err}
	}

	board, err := trello.GetBoard(currentBoardId)
	if err != nil {
		return moveTaskRightMessage{err: err}
	}

	card, err := trello.GetCard(cardID)
	if err != nil {
		return moveTaskRightMessage{err: err}
	}

	if card.List == nil {
		return moveTaskRightMessage{err: errors.New("card has no list assigned")}
	}

	lists, err := board.GetLists()
	if err != nil {
		return moveTaskRightMessage{err: err}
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
		return moveTaskRightMessage{err: errors.New("no next list found")}
	}

	// moveTaskRight lands the card at this app's front (see moveCardToList's
	// doc comment for why that's Trello's "bottom", not "top").
	err = card.Update(trello.Arguments{"idList": nextList.ID, "pos": "bottom"})
	if err != nil {
		return moveTaskRightMessage{err: err}
	}

	// Fetch updated cards after the move
	cards, lists, err := trello.GetCards(currentBoardId)
	if err != nil {
		return moveTaskRightMessage{err: err}
	}

	cache.ResolveMirrorNames(cards)
	return moveTaskRightMessage{listName: nextList.Name, cards: cards, lists: lists}
}

type moveTaskLeftMessage struct {
	err      error
	cardID   string
	listName string
	cards    []*trello.Card
	lists    []*trello.List
	gen      int
}

// moveTaskLeft moves the card to the previous list, stamping the response
// with gen so a stale response can be dropped instead of overwriting newer
// state, and with cardID so the UI can re-select the card at its new position.
func moveTaskLeft(cardID string, gen int) tea.Cmd {
	return func() tea.Msg {
		msg := moveTaskLeftResult(cardID)
		msg.gen = gen
		msg.cardID = cardID
		return msg
	}
}

func moveTaskLeftResult(cardID string) moveTaskLeftMessage {
	currentBoardId, err := config.GetCurrentBoardId()
	if err != nil {
		return moveTaskLeftMessage{err: err}
	}

	localMode, _ := config.GetLocalMode()
	if localMode {
		card, err := local.GetCard(cardID)
		if err != nil {
			return moveTaskLeftMessage{err: err}
		}
		if card.List == nil {
			return moveTaskLeftMessage{err: errors.New("card has no list assigned")}
		}
		lists, err := local.GetLists(currentBoardId)
		if err != nil {
			return moveTaskLeftMessage{err: err}
		}
		var prevList *trello.List
		for i, l := range lists {
			if l.ID == card.List.ID && i-1 >= 0 {
				prevList = lists[i-1]
				break
			}
		}
		if prevList == nil {
			return moveTaskLeftMessage{err: errors.New("no previous list found")}
		}
		if err := local.MoveCardToList(cardID, prevList.ID, true); err != nil {
			return moveTaskLeftMessage{err: err}
		}
		cards, lists, err := local.GetCards(currentBoardId)
		return moveTaskLeftMessage{listName: prevList.Name, cards: cards, lists: lists, err: err}
	}

	board, err := trello.GetBoard(currentBoardId)
	if err != nil {
		return moveTaskLeftMessage{err: err}
	}

	card, err := trello.GetCard(cardID)
	if err != nil {
		return moveTaskLeftMessage{err: err}
	}

	if card.List == nil {
		return moveTaskLeftMessage{err: errors.New("card has no list assigned")}
	}

	lists, err := board.GetLists()
	if err != nil {
		return moveTaskLeftMessage{err: err}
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
		return moveTaskLeftMessage{err: errors.New("no previous list found")}
	}

	// moveTaskLeft lands the card at this app's end (see moveCardToList's
	// doc comment for why that's Trello's "top", not "bottom").
	err = card.Update(trello.Arguments{"idList": prevList.ID, "pos": "top"})
	if err != nil {
		return moveTaskLeftMessage{err: err}
	}

	// Fetch updated cards after the move
	cards, lists, err := trello.GetCards(currentBoardId)
	if err != nil {
		return moveTaskLeftMessage{err: err}
	}

	cache.ResolveMirrorNames(cards)
	return moveTaskLeftMessage{listName: prevList.Name, cards: cards, lists: lists}
}

type archiveTaskMessage struct {
	err            error
	archivedCardID string
	gen            int
}

// archiveTask archives the card, stamping the response with gen so a stale
// response can be dropped instead of overwriting newer state. The caller
// already removed the card locally for an instant feel, so this only needs
// to report success/failure — no full re-fetch.
func archiveTask(cardID string, gen int) tea.Cmd {
	return func() tea.Msg {
		localMode, _ := config.GetLocalMode()
		if localMode {
			err := local.ArchiveCard(cardID)
			if err == nil {
				_ = cache.DeleteCachedCardSync(cardID)
			}
			return archiveTaskMessage{err: err, archivedCardID: cardID, gen: gen}
		}
		err := trello.ArchiveCard(cardID)
		if err == nil {
			_ = cache.DeleteCachedCardSync(cardID)
		}
		return archiveTaskMessage{err: err, archivedCardID: cardID, gen: gen}
	}
}
