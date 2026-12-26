package cache

import (
	"regexp"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
)

var trelloURLRegexp = regexp.MustCompile(`^https?://trello\.com/c/[a-zA-Z0-9]+`)

type CacheBoardTitleMessage struct {
	Err error
}

func CacheBoardTitle(boardTitle string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
		if getCurrentBoardErr != nil {
			return QueryCachedBoardTitleMessage{"", getCurrentBoardErr}
		}

		if currentBoardId == "" {
			return QueryCachedBoardTitleMessage{"", nil}
		}

		// board_title_cache has a unique index on id (see db.CreateTablesIfNotExist),
		// so OR REPLACE actually replaces the existing row instead of
		// endlessly appending new ones for the same board.
		query := "INSERT OR REPLACE INTO board_title_cache (id, title) VALUES (?, ?)"
		_, err := db.ExecuteQuery(query, currentBoardId, boardTitle)
		if err != nil {
			return CacheBoardTitleMessage{err}
		}

		return CacheBoardTitleMessage{nil}
	}
}

type QueryCachedBoardTitleMessage struct {
	Title string
	Err   error
}

// QueryCachedBoardTitleSync reads the cached board title directly (no
// tea.Cmd indirection). It's a fast local SQLite read, so screens call it
// synchronously at construction time — before their first render — instead
// of dispatching it as an async command and showing a stale/blank title for
// a moment.
func QueryCachedBoardTitleSync() (string, error) {
	currentBoardId, err := config.GetCurrentBoardId()
	if err != nil {
		return "", err
	}

	if currentBoardId == "" {
		return "", nil
	}

	rows, err := db.Query("SELECT title FROM board_title_cache WHERE id = ?", currentBoardId)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var title string
	for rows.Next() {
		if err := rows.Scan(&title); err != nil {
			return "", err
		}
	}

	return title, nil
}

func QueryCachedBoardTitle() tea.Cmd {
	return func() tea.Msg {
		title, err := QueryCachedBoardTitleSync()
		return QueryCachedBoardTitleMessage{title, err}
	}
}

type CacheBoardListOrderMessage struct {
	Err error
}

// CacheBoardListOrder persists the board's real list order so it's available
// on the next cold start, before the live Trello fetch resolves — otherwise
// the cached-card render has no way to know true list order for boards whose
// list names don't match the generic name-based fallback guess.
func CacheBoardListOrder(listNames []string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
		if getCurrentBoardErr != nil {
			return CacheBoardListOrderMessage{getCurrentBoardErr}
		}

		tx, err := db.BeginTx()
		if err != nil {
			return CacheBoardListOrderMessage{err}
		}
		defer tx.Rollback()

		if _, err := tx.Exec("DELETE FROM board_list_order_cache WHERE board_id = ?", currentBoardId); err != nil {
			return CacheBoardListOrderMessage{err}
		}

		for i, name := range listNames {
			if _, err := tx.Exec("INSERT INTO board_list_order_cache (board_id, list_name, position) VALUES (?, ?, ?)", currentBoardId, name, i); err != nil {
				return CacheBoardListOrderMessage{err}
			}
		}

		if err := tx.Commit(); err != nil {
			return CacheBoardListOrderMessage{err}
		}

		return CacheBoardListOrderMessage{nil}
	}
}

// QueryCachedBoardListOrderSync reads the board's cached list order directly
// (no tea.Cmd indirection). It's a fast local SQLite read, so screens call it
// synchronously at construction time — before their first render — instead
// of dispatching it as an async command and showing an empty first frame.
func QueryCachedBoardListOrderSync() ([]string, error) {
	currentBoardId, err := config.GetCurrentBoardId()
	if err != nil {
		return nil, err
	}

	if currentBoardId == "" {
		return nil, nil
	}

	rows, err := db.Query("SELECT list_name FROM board_list_order_cache WHERE board_id = ? ORDER BY position", currentBoardId)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	return names, nil
}

type CacheCursorPositionMessage struct {
	Err error
}

// CacheCursorPosition persists the tasks screen's currently selected
// (list, card) so the next cold open can restore the cursor exactly where
// the user left it — generically, for any board's list names, instead of
// guessing a conventionally-named list to focus.
func CacheCursorPosition(listName, cardID string) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, err := config.GetCurrentBoardId()
		if err != nil {
			return CacheCursorPositionMessage{err}
		}
		if currentBoardId == "" {
			return CacheCursorPositionMessage{nil}
		}

		query := "INSERT INTO cursor_position_cache (board_id, list_name, card_id) VALUES (?, ?, ?) " +
			"ON CONFLICT(board_id) DO UPDATE SET list_name = excluded.list_name, card_id = excluded.card_id"
		_, err = db.ExecuteQuery(query, currentBoardId, listName, cardID)
		return CacheCursorPositionMessage{err}
	}
}

// QueryCachedCursorPositionSync reads the cached cursor position directly (no
// tea.Cmd indirection), so the tasks screen can restore it synchronously at
// construction time, same as the other cached-content reads.
func QueryCachedCursorPositionSync() (listName, cardID string, err error) {
	currentBoardId, err := config.GetCurrentBoardId()
	if err != nil {
		return "", "", err
	}
	if currentBoardId == "" {
		return "", "", nil
	}

	rows, err := db.Query("SELECT list_name, card_id FROM cursor_position_cache WHERE board_id = ?", currentBoardId)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()

	for rows.Next() {
		if err := rows.Scan(&listName, &cardID); err != nil {
			return "", "", err
		}
	}

	return listName, cardID, nil
}

type QueryCachedDescriptionMessage struct {
	CardID      string
	Description string
	Found       bool
	Err         error
}

func QueryCachedDescription(cardID string) tea.Cmd {
	return func() tea.Msg {
		desc, found, err := QueryCachedDescriptionSync(cardID)
		return QueryCachedDescriptionMessage{cardID, desc, found, err}
	}
}

// QueryCachedDescriptionSync reads a card's cached description body directly
// (no tea.Cmd indirection). It's a fast local SQLite read, so the
// description screen calls it synchronously at construction time — before
// its first render — so a card that's been opened before shows its real
// content immediately instead of a "Loading description..." frame until the
// async read lands. found is false when the card isn't cached or its
// description column is NULL.
func QueryCachedDescriptionSync(cardID string) (description string, found bool, err error) {
	rows, err := db.Query("SELECT description FROM cards_cache WHERE id = ?", cardID)
	if err != nil {
		return "", false, err
	}
	defer rows.Close()

	if rows.Next() {
		var desc *string
		if err := rows.Scan(&desc); err != nil {
			return "", false, err
		}
		if desc != nil {
			return *desc, true, nil
		}
	}

	return "", false, nil
}

type CacheDescriptionMessage struct {
	Err error
}

func CacheDescription(cardID, description string) tea.Cmd {
	return func() tea.Msg {
		_, err := db.ExecuteQuery("UPDATE cards_cache SET description = ? WHERE id = ?", description, cardID)
		return CacheDescriptionMessage{err}
	}
}

// QueryCachedCardAttachmentsSync reads a card's cached attachments directly
// (no tea.Cmd indirection), in Trello's own pos order. It's a fast local
// SQLite read, so the description screen calls it synchronously at
// construction time — before its first render — so the attachments panel is
// already there (and its height already reserved) instead of popping in a
// beat later once the live fetch lands. Only the fields the panel needs are
// cached; the raw bytes are still downloaded on demand.
func QueryCachedCardAttachmentsSync(cardID string) ([]*trello.Attachment, error) {
	rows, err := db.Query(
		"SELECT id, name, url, mime_type, pos FROM card_attachments_cache WHERE card_id = ? ORDER BY pos",
		cardID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var atts []*trello.Attachment
	for rows.Next() {
		var a trello.Attachment
		if err := rows.Scan(&a.ID, &a.Name, &a.URL, &a.MimeType, &a.Pos); err != nil {
			return nil, err
		}
		atts = append(atts, &a)
	}
	return atts, rows.Err()
}

type CacheCardAttachmentsMessage struct {
	Err error
}

// CacheCardAttachments replaces a card's cached attachments with the freshly
// fetched set, so the next cold open of its description screen can show them
// immediately — the same live/cache split the description body uses.
func CacheCardAttachments(cardID string, atts []*trello.Attachment) tea.Cmd {
	return func() tea.Msg {
		tx, err := db.BeginTx()
		if err != nil {
			return CacheCardAttachmentsMessage{err}
		}
		defer tx.Rollback()

		if _, err := tx.Exec("DELETE FROM card_attachments_cache WHERE card_id = ?", cardID); err != nil {
			return CacheCardAttachmentsMessage{err}
		}

		for _, a := range atts {
			if a == nil {
				continue
			}
			if _, err := tx.Exec(
				"INSERT INTO card_attachments_cache (card_id, id, name, url, mime_type, pos) VALUES (?, ?, ?, ?, ?, ?)",
				cardID, a.ID, a.Name, a.URL, a.MimeType, a.Pos,
			); err != nil {
				return CacheCardAttachmentsMessage{err}
			}
		}

		if err := tx.Commit(); err != nil {
			return CacheCardAttachmentsMessage{err}
		}
		return CacheCardAttachmentsMessage{nil}
	}
}

// DeleteCachedCardSync removes a single card's row from the local cache
// directly (no tea.Cmd indirection). Callers that mutate a card without a
// full re-fetch afterward (e.g. an instant/optimistic archive) call this so
// the next cached render doesn't briefly show the stale row.
func DeleteCachedCardSync(cardID string) error {
	_, err := db.ExecuteQuery("DELETE FROM cards_cache WHERE id = ?", cardID)
	return err
}

// QueryCachedArchivedCardsSync reads cached archived cards directly (no
// tea.Cmd indirection), most recently archived first. It's a fast local
// SQLite read, so the archived screen calls it synchronously at
// construction time — before its first render — instead of dispatching it
// as an async command and showing an empty first frame.
func QueryCachedArchivedCardsSync(boardId string) ([]*trello.Card, error) {
	rows, err := db.Query(
		"SELECT id, name, list_name, archived_at FROM archived_cards_cache WHERE board_id = ? ORDER BY archived_at DESC",
		boardId,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cards []*trello.Card
	for rows.Next() {
		var c trello.Card
		var listName string
		var archivedAt *time.Time
		if err := rows.Scan(&c.ID, &c.Name, &listName, &archivedAt); err != nil {
			return nil, err
		}
		c.List = &trello.List{Name: listName}
		c.DateLastActivity = archivedAt
		cards = append(cards, &c)
	}
	return cards, rows.Err()
}

type CacheArchivedCardsMessage struct {
	Err error
}

// CacheArchivedCards persists the board's archived cards locally so the next
// cold open of the archived screen can show them immediately instead of
// waiting on a live fetch — the same live/cache split every other screen
// uses.
func CacheArchivedCards(boardId string, cards []*trello.Card) tea.Cmd {
	return func() tea.Msg {
		tx, err := db.BeginTx()
		if err != nil {
			return CacheArchivedCardsMessage{err}
		}
		defer tx.Rollback()

		if _, err := tx.Exec("DELETE FROM archived_cards_cache WHERE board_id = ?", boardId); err != nil {
			return CacheArchivedCardsMessage{err}
		}

		for _, card := range cards {
			listName := ""
			if card.List != nil {
				listName = card.List.Name
			}
			query := "INSERT INTO archived_cards_cache (id, name, list_name, board_id, archived_at) VALUES (?, ?, ?, ?, ?)"
			if _, err := tx.Exec(query, card.ID, card.Name, listName, boardId, card.DateLastActivity); err != nil {
				return CacheArchivedCardsMessage{err}
			}
		}

		if err := tx.Commit(); err != nil {
			return CacheArchivedCardsMessage{err}
		}
		return CacheArchivedCardsMessage{nil}
	}
}

type CacheCardsMessage struct {
	Err error
}

func CacheCards(cards []*trello.Card) tea.Cmd {
	return func() tea.Msg {
		currentBoardId, getCurrentBoardErr := config.GetCurrentBoardId()
		if getCurrentBoardErr != nil {
			return CacheCardsMessage{getCurrentBoardErr}
		}

		// Snapshot existing resolved mirror card data before overwriting, so we
		// never replace resolved names/dates with raw URL data.
		type cachedCard struct {
			name            string
			due             *time.Time
			dueComplete     int
			description     string
			attachmentCount int
		}
		cachedMirrors := make(map[string]cachedCard)
		rows, err := db.Query("SELECT id, name, due, due_complete, description, attachment_count FROM cards_cache WHERE board_id = ?", currentBoardId)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, name string
				var due *time.Time
				var dueComplete *int
				var desc *string
				var attachmentCount *int
				if rows.Scan(&id, &name, &due, &dueComplete, &desc, &attachmentCount) == nil {
					dc := 0
					if dueComplete != nil {
						dc = *dueComplete
					}
					d := ""
					if desc != nil {
						d = *desc
					}
					ac := 0
					if attachmentCount != nil {
						ac = *attachmentCount
					}
					cachedMirrors[id] = cachedCard{name: name, due: due, dueComplete: dc, description: d, attachmentCount: ac}
				}
			}
		}

		tx, err := db.BeginTx()
		if err != nil {
			return CacheCardsMessage{err}
		}
		defer tx.Rollback()

		if _, err := tx.Exec("DELETE FROM cards_cache WHERE board_id = ?", currentBoardId); err != nil {
			return CacheCardsMessage{err}
		}

		for i, card := range cards {
			name := card.Name
			due := card.Due
			var dueComplete int
			if card.DueComplete {
				dueComplete = 1
			}
			description := card.Desc
			attachmentCount := card.Badges.Attachments

			// Preserve previously cached data
			if cached, ok := cachedMirrors[card.ID]; ok {
				// If the name is still a URL, preserve the resolved
				// name/due/description/attachment count — an unresolved mirror
				// card's own fields are the placeholder stub's, not the real
				// card's.
				if trelloURLRegexp.MatchString(name) {
					name = cached.name
					due = cached.due
					dueComplete = cached.dueComplete
					description = cached.description
					attachmentCount = cached.attachmentCount
				}
			}

			query := "INSERT INTO cards_cache (id, name, list_name, board_id, order_index, pos, due, due_complete, description, attachment_count) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
			if _, err := tx.Exec(query, card.ID, name, card.List.Name, currentBoardId, i, card.Pos, due, dueComplete, description, attachmentCount); err != nil {
				return CacheCardsMessage{Err: err}
			}
		}

		if err := tx.Commit(); err != nil {
			return CacheCardsMessage{err}
		}

		return CacheCardsMessage{nil}
	}
}
