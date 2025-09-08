package select_board

import (
	"testing"

	"github.com/kelvinluime/focora/internal/api/trello"
)

func TestSortBoards(t *testing.T) {
	b1 := &trello.Board{ID: "1", Starred: false}
	b2 := &trello.Board{ID: "2", Starred: true}
	b3 := &trello.Board{ID: "3", Starred: false}
	boards := []*trello.Board{b1, b2, b3}

	sorted := sortBoards(boards)
	if len(sorted) != 3 {
		t.Fatalf("expected 3 boards, got %d", len(sorted))
	}

	if sorted[0] != b2 {
		t.Errorf("expected starred board first, got %s", sorted[0].ID)
	}
	if sorted[1] != b1 || sorted[2] != b3 {
		t.Errorf("boards not sorted correctly")
	}
}
