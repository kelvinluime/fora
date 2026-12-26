package local

import (
	"fmt"
	"strings"
	"time"

	"github.com/adlio/trello"
	"github.com/kelvinluime/fora/internal/db"
)

func newID() string {
	return fmt.Sprintf("local_%d", time.Now().UnixNano())
}

func GetBoards() ([]*trello.Board, error) {
	rows, err := db.Query("SELECT id, name, COALESCE(starred, 0) FROM local_boards ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var boards []*trello.Board
	for rows.Next() {
		var b trello.Board
		if err := rows.Scan(&b.ID, &b.Name, &b.Starred); err != nil {
			return nil, err
		}
		boards = append(boards, &b)
	}
	return boards, rows.Err()
}

func StarBoard(boardID string, starred bool) error {
	val := 0
	if starred {
		val = 1
	}
	_, err := db.ExecuteQuery("UPDATE local_boards SET starred = ? WHERE id = ?", val, boardID)
	return err
}

func GetBoard(id string) (*trello.Board, error) {
	rows, err := db.Query("SELECT id, name FROM local_boards WHERE id = ? LIMIT 1", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if rows.Next() {
		var b trello.Board
		if err := rows.Scan(&b.ID, &b.Name); err != nil {
			return nil, err
		}
		return &b, rows.Err()
	}
	return nil, fmt.Errorf("local board not found: %s", id)
}

func GetLists(boardID string) ([]*trello.List, error) {
	rows, err := db.Query("SELECT id, name FROM local_lists WHERE board_id = ? ORDER BY pos ASC", boardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var lists []*trello.List
	for rows.Next() {
		var l trello.List
		if err := rows.Scan(&l.ID, &l.Name); err != nil {
			return nil, err
		}
		lists = append(lists, &l)
	}
	return lists, rows.Err()
}

// FindListByName returns the board's list matching name (case-insensitive),
// or nil if none match.
func FindListByName(boardID, name string) (*trello.List, error) {
	lists, err := GetLists(boardID)
	if err != nil {
		return nil, err
	}
	for _, l := range lists {
		if strings.EqualFold(l.Name, name) {
			return l, nil
		}
	}
	return nil, nil
}

func GetCards(boardID string) ([]*trello.Card, []*trello.List, error) {
	lists, err := GetLists(boardID)
	if err != nil {
		return nil, nil, err
	}

	listMap := make(map[string]*trello.List, len(lists))
	for _, l := range lists {
		listMap[l.ID] = l
	}

	rows, err := db.Query(
		"SELECT id, list_id, name, description, pos FROM local_cards WHERE board_id = ? AND archived_at IS NULL ORDER BY pos ASC",
		boardID,
	)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var cards []*trello.Card
	for rows.Next() {
		var c trello.Card
		var listID string
		if err := rows.Scan(&c.ID, &listID, &c.Name, &c.Desc, &c.Pos); err != nil {
			return nil, nil, err
		}
		if l, ok := listMap[listID]; ok {
			c.List = l
		}
		cards = append(cards, &c)
	}
	return cards, lists, rows.Err()
}

// GetArchivedCards returns the board's archived cards, most recently
// archived first, with their original list resolved for display.
func GetArchivedCards(boardID string) ([]*trello.Card, error) {
	lists, err := GetLists(boardID)
	if err != nil {
		return nil, err
	}
	listMap := make(map[string]*trello.List, len(lists))
	for _, l := range lists {
		listMap[l.ID] = l
	}

	rows, err := db.Query(
		"SELECT id, list_id, name, description, pos, archived_at FROM local_cards WHERE board_id = ? AND archived_at IS NOT NULL ORDER BY archived_at DESC",
		boardID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cards []*trello.Card
	for rows.Next() {
		var c trello.Card
		var listID string
		var archivedAt *time.Time
		if err := rows.Scan(&c.ID, &listID, &c.Name, &c.Desc, &c.Pos, &archivedAt); err != nil {
			return nil, err
		}
		// DateLastActivity doubles as "when archived" here, matching how the
		// Trello side surfaces it for the same screen.
		c.DateLastActivity = archivedAt
		if l, ok := listMap[listID]; ok {
			c.List = l
		}
		cards = append(cards, &c)
	}
	return cards, rows.Err()
}

func GetCard(cardID string) (*trello.Card, error) {
	rows, err := db.Query(
		"SELECT c.id, c.list_id, c.name, c.description, COALESCE(l.name, '') FROM local_cards c LEFT JOIN local_lists l ON l.id = c.list_id WHERE c.id = ? LIMIT 1",
		cardID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if rows.Next() {
		var c trello.Card
		var listID, listName string
		if err := rows.Scan(&c.ID, &listID, &c.Name, &c.Desc, &listName); err != nil {
			return nil, err
		}
		c.List = &trello.List{ID: listID, Name: listName}
		return &c, rows.Err()
	}
	return nil, fmt.Errorf("local card not found: %s", cardID)
}

// AddCard creates a card in listID. When hasPos is true, pos is used as the
// card's position directly instead of the default (highest in the list, i.e.
// newest-first at the top of this app's display).
func AddCard(boardID, listID, name string, pos float64, hasPos bool) (*trello.Card, error) {
	id := newID()

	cardPos := pos
	if !hasPos {
		var maxPos float64
		posRows, err := db.Query("SELECT COALESCE(MAX(pos), 0) FROM local_cards WHERE list_id = ?", listID)
		if err == nil {
			if posRows.Next() {
				posRows.Scan(&maxPos)
			}
			posRows.Close()
		}
		cardPos = maxPos + 1
	}

	_, err := db.ExecuteQuery(
		"INSERT INTO local_cards (id, list_id, board_id, name, description, pos) VALUES (?, ?, ?, ?, '', ?)",
		id, listID, boardID, name, cardPos,
	)
	if err != nil {
		return nil, err
	}

	list := &trello.List{ID: listID}
	listRows, lerr := db.Query("SELECT name FROM local_lists WHERE id = ? LIMIT 1", listID)
	if lerr == nil {
		if listRows.Next() {
			listRows.Scan(&list.Name)
		}
		listRows.Close()
	}

	return &trello.Card{ID: id, Name: name, List: list, Pos: cardPos}, nil
}

// MoveCardToList moves the card to targetListID, repositioning it to the
// end of that list's cards if atEnd is true, or the front if false, rather
// than leaving it at whatever numeric pos it had in its previous list.
// cardsToItems/sortCardsByList render a list's cards sorted by pos
// descending (newest first), so the front needs the highest pos here and
// the end needs the lowest — the reverse of what "append" suggests.
func MoveCardToList(cardID, targetListID string, atEnd bool) error {
	aggregate := "MAX(pos) + 1"
	if atEnd {
		aggregate = "MIN(pos) - 1"
	}
	var pos float64
	posRows, err := db.Query("SELECT COALESCE("+aggregate+", 0) FROM local_cards WHERE list_id = ?", targetListID)
	if err == nil {
		if posRows.Next() {
			posRows.Scan(&pos)
		}
		posRows.Close()
	}

	_, err = db.ExecuteQuery("UPDATE local_cards SET list_id = ?, pos = ? WHERE id = ?", targetListID, pos, cardID)
	return err
}

func UpdateCardDescription(cardID, desc string) error {
	_, err := db.ExecuteQuery(
		"UPDATE local_cards SET description = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		desc, cardID,
	)
	return err
}

func UpdateCardName(cardID, name string) error {
	_, err := db.ExecuteQuery(
		"UPDATE local_cards SET name = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		name, cardID,
	)
	return err
}

// ArchiveCard soft-archives a card (restorable via RestoreCard), matching
// Trello's own archive semantics rather than permanently deleting it.
func ArchiveCard(cardID string) error {
	_, err := db.ExecuteQuery("UPDATE local_cards SET archived_at = CURRENT_TIMESTAMP WHERE id = ?", cardID)
	return err
}

// RestoreCard un-archives a card, returning it to its original list.
// RestoreCard un-archives a card, returning it to its original list. If that
// list no longer exists, falls back to the board's first list instead.
func RestoreCard(cardID string) error {
	var boardID, listID string
	rows, err := db.Query("SELECT board_id, list_id FROM local_cards WHERE id = ?", cardID)
	if err != nil {
		return err
	}
	if rows.Next() {
		if err := rows.Scan(&boardID, &listID); err != nil {
			rows.Close()
			return err
		}
	}
	rows.Close()

	if lists, err := GetLists(boardID); err == nil && len(lists) > 0 {
		stillExists := false
		for _, l := range lists {
			if l.ID == listID {
				stillExists = true
				break
			}
		}
		if !stillExists {
			_, err := db.ExecuteQuery(
				"UPDATE local_cards SET list_id = ?, archived_at = NULL WHERE id = ?",
				lists[0].ID, cardID,
			)
			return err
		}
	}

	_, err = db.ExecuteQuery("UPDATE local_cards SET archived_at = NULL WHERE id = ?", cardID)
	return err
}

func ArchiveBoard(boardID string) error {
	_, err := db.ExecuteQuery("DELETE FROM local_boards WHERE id = ?", boardID)
	return err
}

func CreateBoard(name string) (*trello.Board, error) {
	id := newID()
	_, err := db.ExecuteQuery("INSERT INTO local_boards (id, name) VALUES (?, ?)", id, name)
	if err != nil {
		return nil, err
	}

	for i, listName := range []string{"To Do", "Doing", "Done"} {
		listID := newID()
		_, err := db.ExecuteQuery(
			"INSERT INTO local_lists (id, board_id, name, pos) VALUES (?, ?, ?, ?)",
			listID, id, listName, float64(i),
		)
		if err != nil {
			return nil, err
		}
	}

	return &trello.Board{ID: id, Name: name}, nil
}
