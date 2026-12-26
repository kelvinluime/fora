package local_test

import (
	"os"
	"testing"

	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/local"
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

// TestMoveCardToListPositionsForDescendingSort reproduces a bug where a
// card moved between lists appeared at the opposite end of the target list
// than intended once the board was reloaded. This app's own rendering
// (select_task.sortCardsByList) sorts a list's cards by pos DESCENDING —
// newest first — not Trello's own ascending order. So a card meant to land
// at this app's front needs the highest pos in the target list, and one
// meant for the app's end needs the lowest — atEnd=true must produce a pos
// lower than every existing card, and atEnd=false must produce one higher.
func TestMoveCardToListPositionsForDescendingSort(t *testing.T) {
	withTempHome(t, func() {
		board, err := local.CreateBoard("Test Board")
		if err != nil {
			t.Fatalf("CreateBoard: %v", err)
		}
		lists, err := local.GetLists(board.ID)
		if err != nil {
			t.Fatalf("GetLists: %v", err)
		}
		var doingID, doneID string
		for _, l := range lists {
			switch l.Name {
			case "Doing":
				doingID = l.ID
			case "Done":
				doneID = l.ID
			}
		}

		moving, err := local.AddCard(board.ID, doingID, "Moving", 0, false)
		if err != nil {
			t.Fatalf("AddCard(moving): %v", err)
		}
		existing1, err := local.AddCard(board.ID, doneID, "Existing 1", 0, false)
		if err != nil {
			t.Fatalf("AddCard(existing1): %v", err)
		}
		existing2, err := local.AddCard(board.ID, doneID, "Existing 2", 0, false)
		if err != nil {
			t.Fatalf("AddCard(existing2): %v", err)
		}

		posOf := func(cardID string) float64 {
			t.Helper()
			rows, err := db.Query("SELECT pos FROM local_cards WHERE id = ?", cardID)
			if err != nil {
				t.Fatalf("query pos for %s: %v", cardID, err)
			}
			defer rows.Close()
			var pos float64
			if rows.Next() {
				if err := rows.Scan(&pos); err != nil {
					t.Fatalf("scan pos for %s: %v", cardID, err)
				}
			}
			return pos
		}
		maxExistingPos := existing1.Pos
		if existing2.Pos > maxExistingPos {
			maxExistingPos = existing2.Pos
		}
		minExistingPos := existing1.Pos
		if existing2.Pos < minExistingPos {
			minExistingPos = existing2.Pos
		}

		if err := local.MoveCardToList(moving.ID, doneID, false); err != nil {
			t.Fatalf("MoveCardToList(atEnd=false): %v", err)
		}
		if got := posOf(moving.ID); got <= maxExistingPos {
			t.Fatalf("atEnd=false: expected a pos higher than every existing card (%v) to sort first under descending order, got %v", maxExistingPos, got)
		}

		if err := local.MoveCardToList(moving.ID, doneID, true); err != nil {
			t.Fatalf("MoveCardToList(atEnd=true): %v", err)
		}
		if got := posOf(moving.ID); got >= minExistingPos {
			t.Fatalf("atEnd=true: expected a pos lower than every existing card (%v) to sort last under descending order, got %v", minExistingPos, got)
		}
	})
}
