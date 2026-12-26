package cache_test

import (
	"os"
	"testing"

	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/db"
)

func withTempHome(t *testing.T, fn func()) {
	t.Helper()
	oldHome := os.Getenv("HOME")
	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)
	defer func() {
		os.Setenv("HOME", oldHome)
		db.ResetPool()
	}()
	os.MkdirAll(tmpDir+"/.fora", 0755)
	db.ResetPool()
	if err := db.CreateTablesIfNotExist(); err != nil {
		t.Fatalf("CreateTablesIfNotExist: %v", err)
	}
	fn()
}

// TestBoardTitleCacheMigrationDeduplicatesExistingRows reproduces
// board_title_cache growing without bound: before the unique index existed,
// every CacheBoardTitle call was a plain INSERT, so an install
// could accumulate thousands of duplicate rows for the same board. Simulates that
// pre-migration schema (a table with no unique constraint, already holding
// duplicate rows) directly, then runs CreateTablesIfNotExist — as happens
// on every app start — and verifies it collapses down to one row per
// board, keeping the most recently written title, without erroring out
// trying to add a unique index over data that already violates it.
func TestBoardTitleCacheMigrationDeduplicatesExistingRows(t *testing.T) {
	oldHome := os.Getenv("HOME")
	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)
	defer func() {
		os.Setenv("HOME", oldHome)
		db.ResetPool()
	}()
	os.MkdirAll(tmpDir+"/.fora", 0755)
	db.ResetPool()

	// Pre-migration schema: no unique constraint on id, and already
	// holding the kind of duplicate rows that accumulated in practice.
	if _, err := db.ExecuteQuery(`CREATE TABLE board_title_cache (id text NOT NULL, title text NOT NULL)`); err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	for _, title := range []string{"Old Name", "Newer Name", "Latest Name"} {
		if _, err := db.ExecuteQuery("INSERT INTO board_title_cache (id, title) VALUES (?, ?)", "board1", title); err != nil {
			t.Fatalf("insert %q: %v", title, err)
		}
	}
	if _, err := db.ExecuteQuery("INSERT INTO board_title_cache (id, title) VALUES (?, ?)", "board2", "Other Board"); err != nil {
		t.Fatalf("insert other board: %v", err)
	}

	// The migration runs every time CreateTablesIfNotExist does (every app
	// start against a real, already-populated database).
	if err := db.CreateTablesIfNotExist(); err != nil {
		t.Fatalf("CreateTablesIfNotExist: %v", err)
	}

	rows, err := db.Query("SELECT id, title FROM board_title_cache ORDER BY id")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()

	got := map[string]string{}
	count := 0
	for rows.Next() {
		var id, title string
		if err := rows.Scan(&id, &title); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[id] = title
		count++
	}
	if count != 2 {
		t.Fatalf("expected exactly 2 rows (one per board) after dedup, got %d: %#v", count, got)
	}
	if got["board1"] != "Latest Name" {
		t.Fatalf("expected board1's most recently written title to survive, got %q", got["board1"])
	}
	if got["board2"] != "Other Board" {
		t.Fatalf("expected board2 unaffected, got %q", got["board2"])
	}
}

// TestCacheBoardTitleReplacesRatherThanAppends verifies CacheBoardTitle
// itself no longer accumulates a new row on every call.
func TestCacheBoardTitleReplacesRatherThanAppends(t *testing.T) {
	withTempHome(t, func() {
		if _, err := db.ExecuteQuery("INSERT INTO config (key, value) VALUES ('current_board_id', ?)", "board1"); err != nil {
			t.Fatalf("set current_board_id: %v", err)
		}

		for _, title := range []string{"First", "Second", "Third"} {
			cmd := cache.CacheBoardTitle(title)
			if msg := cmd(); msg != nil {
				if cm, ok := msg.(cache.CacheBoardTitleMessage); ok && cm.Err != nil {
					t.Fatalf("CacheBoardTitle(%q): %v", title, cm.Err)
				}
			}
		}

		rows, err := db.Query("SELECT COUNT(*) FROM board_title_cache WHERE id = ?", "board1")
		if err != nil {
			t.Fatalf("count query: %v", err)
		}
		var count int
		if rows.Next() {
			if err := rows.Scan(&count); err != nil {
				rows.Close()
				t.Fatalf("scan count: %v", err)
			}
		}
		// Closed explicitly (not deferred) — the pool has a single
		// connection (see db.getPool), so it must be released before the
		// next query below can proceed.
		rows.Close()
		if count != 1 {
			t.Fatalf("expected exactly 1 row after 3 CacheBoardTitle calls, got %d", count)
		}

		title, err := cache.QueryCachedBoardTitleSync()
		if err != nil {
			t.Fatalf("QueryCachedBoardTitleSync: %v", err)
		}
		if title != "Third" {
			t.Fatalf("expected the latest title %q, got %q", "Third", title)
		}
	})
}

// TestCacheCardAttachmentsRoundTrip locks in that a card's attachments
// survive a cache write + sync read in pos order, and that a second write
// replaces (not appends to) the first.
func TestCacheCardAttachmentsRoundTrip(t *testing.T) {
	withTempHome(t, func() {
		first := []*trello.Attachment{
			{ID: "a2", Name: "second.pdf", URL: "https://example.com/2", MimeType: "application/pdf", Pos: 2},
			{ID: "a1", Name: "first.eml", URL: "https://example.com/1", MimeType: "message/rfc822", Pos: 1},
		}
		if msg := cache.CacheCardAttachments("card1", first)(); msg != nil {
			if cm, ok := msg.(cache.CacheCardAttachmentsMessage); ok && cm.Err != nil {
				t.Fatalf("CacheCardAttachments: %v", cm.Err)
			}
		}

		got, err := cache.QueryCachedCardAttachmentsSync("card1")
		if err != nil {
			t.Fatalf("QueryCachedCardAttachmentsSync: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("expected 2 attachments, got %d", len(got))
		}
		// Ordered by pos, so first.eml (pos 1) comes back first.
		if got[0].Name != "first.eml" || got[1].Name != "second.pdf" {
			t.Fatalf("expected pos order [first.eml second.pdf], got [%s %s]", got[0].Name, got[1].Name)
		}
		if got[0].URL != "https://example.com/1" {
			t.Fatalf("URL not round-tripped: %q", got[0].URL)
		}

		// A second write replaces the set rather than appending.
		if msg := cache.CacheCardAttachments("card1", []*trello.Attachment{
			{ID: "a3", Name: "only.png", URL: "https://example.com/3", Pos: 1},
		})(); msg != nil {
			if cm, ok := msg.(cache.CacheCardAttachmentsMessage); ok && cm.Err != nil {
				t.Fatalf("CacheCardAttachments (replace): %v", cm.Err)
			}
		}
		got, err = cache.QueryCachedCardAttachmentsSync("card1")
		if err != nil {
			t.Fatalf("QueryCachedCardAttachmentsSync (after replace): %v", err)
		}
		if len(got) != 1 || got[0].Name != "only.png" {
			t.Fatalf("expected the set to be replaced with [only.png], got %d items", len(got))
		}
	})
}

// TestCacheCardsRoundTripsAttachmentCount locks in that a card's
// Badges.Attachments count survives CacheCards → the cards_cache row, so the
// cards screen's detail pane can show it from cache on a cold open.
func TestCacheCardsRoundTripsAttachmentCount(t *testing.T) {
	withTempHome(t, func() {
		if _, err := db.ExecuteQuery("INSERT INTO config (key, value) VALUES ('current_board_id', ?)", "board1"); err != nil {
			t.Fatalf("set current_board_id: %v", err)
		}

		withAtt := &trello.Card{ID: "c1", Name: "Has attachments", List: &trello.List{Name: "Doing"}}
		withAtt.Badges.Attachments = 4
		noAtt := &trello.Card{ID: "c2", Name: "None", List: &trello.List{Name: "Doing"}}

		if msg := cache.CacheCards([]*trello.Card{withAtt, noAtt})(); msg != nil {
			if cm, ok := msg.(cache.CacheCardsMessage); ok && cm.Err != nil {
				t.Fatalf("CacheCards: %v", cm.Err)
			}
		}

		counts := map[string]int{}
		rows, err := db.Query("SELECT id, attachment_count FROM cards_cache WHERE board_id = ?", "board1")
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		for rows.Next() {
			var id string
			var n int
			if err := rows.Scan(&id, &n); err != nil {
				rows.Close()
				t.Fatalf("scan: %v", err)
			}
			counts[id] = n
		}
		rows.Close()

		if counts["c1"] != 4 {
			t.Fatalf("expected c1 attachment_count 4, got %d", counts["c1"])
		}
		if counts["c2"] != 0 {
			t.Fatalf("expected c2 attachment_count 0, got %d", counts["c2"])
		}
	})
}
