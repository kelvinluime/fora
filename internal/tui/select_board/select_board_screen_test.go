package select_board

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/api/trello"
)

// TestHelpOverlayToggles locks in that "?" opens the full keymap overlay on the
// boards screen and any key closes it — the footer bar carries only the core
// actions, matching every other screen's "?" help.
func TestHelpOverlayToggles(t *testing.T) {
	m := NewSelectBoardScreen()
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(SelectBoardScreenModel)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = updated.(SelectBoardScreenModel)
	if !m.showHelp {
		t.Fatal("expected showHelp after pressing ?")
	}

	v := m.View()
	for _, want := range []string{"star / unstar", "archive board", "hide / show", "close"} {
		if !strings.Contains(v, want) {
			t.Fatalf("expected help overlay to list %q, got:\n%s", want, v)
		}
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updated.(SelectBoardScreenModel)
	if m.showHelp {
		t.Fatal("expected any key to close the help overlay")
	}
}

// TestKeyBarStaysPinnedToBottomWhenListIsShort reproduces the bug where the
// key bar floated up directly below a short (e.g. filtered-down) list
// instead of staying pinned to the bottom of the terminal.
func TestKeyBarStaysPinnedToBottomWhenListIsShort(t *testing.T) {
	m := NewSelectBoardScreen()
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(SelectBoardScreenModel)
	m.boardsList.SetItems([]list.Item{
		boardsListItem{id: "1", title: "Alpha", workspace: "Main", starred: true},
	})

	out := m.View()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != m.height {
		t.Fatalf("expected rendered frame to have exactly %d lines, got %d:\n%s", m.height, len(lines), out)
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, "help") {
		t.Fatalf("expected key bar pinned to the last line for a short list, got: %q", last)
	}
}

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

// Regression test: starring the very first board (no other starred boards yet)
// must place it at the front of the list, since "Starred" always renders as the
// first section. A naive "append at end of group" fallback would instead put it
// last, since no other "Starred" member exists yet to anchor the insertion.
func TestRepositionBoardItem_FirstStarPlacedFirst(t *testing.T) {
	items := []list.Item{
		boardsListItem{id: "1", title: "Alpha", workspace: "Main"},
		boardsListItem{id: "2", title: "Beta", workspace: "Main"},
		boardsListItem{id: "3", title: "Gamma", workspace: "Main"},
	}

	newItems, newIdx := repositionBoardItem(items, "2", func(bi boardsListItem) boardsListItem {
		bi.starred = true
		return bi
	})

	if newIdx != 0 {
		t.Fatalf("expected newly-starred board to be at index 0, got %d", newIdx)
	}
	bi, ok := newItems[0].(boardsListItem)
	if !ok || bi.id != "2" {
		t.Fatalf("expected board 2 at index 0, got %+v", newItems[0])
	}
	if len(newItems) != 3 {
		t.Fatalf("expected 3 items, got %d", len(newItems))
	}
}

func TestRepositionBoardItem_JoinsExistingGroup(t *testing.T) {
	items := []list.Item{
		boardsListItem{id: "1", title: "Alpha", starred: true, workspace: "Main"},
		boardsListItem{id: "2", title: "Beta", workspace: "Main"},
		boardsListItem{id: "3", title: "Gamma", workspace: "Main"},
	}

	newItems, newIdx := repositionBoardItem(items, "3", func(bi boardsListItem) boardsListItem {
		bi.starred = true
		return bi
	})

	// Joins the front of the existing Starred group (index 0), not the end —
	// same "newest first" convention used elsewhere in the app.
	if newIdx != 0 {
		t.Fatalf("expected newly-starred board to join the front of the Starred group at index 0, got %d", newIdx)
	}
	bi, ok := newItems[0].(boardsListItem)
	if !ok || bi.id != "3" {
		t.Fatalf("expected board 3 at index 0, got %+v", newItems[0])
	}
	// The pre-existing starred board should still be in the group, just pushed down.
	bi1, ok := newItems[1].(boardsListItem)
	if !ok || bi1.id != "1" {
		t.Fatalf("expected board 1 pushed to index 1, got %+v", newItems[1])
	}
}

// TestInsertBoardItem_JoinsWorkspaceGroup locks in that a freshly created
// board lands next to the other boards in its workspace group rather than at
// index 0 — a new (unstarred) board jammed at the top dropped into the
// Starred region and desynced on-screen order from the physical order the
// board list navigates by.
func TestInsertBoardItem_JoinsWorkspaceGroup(t *testing.T) {
	items := []list.Item{
		boardsListItem{id: "1", title: "Starred one", starred: true, workspace: "Acme"},
		boardsListItem{id: "2", title: "Acme A", workspace: "Acme"},
		boardsListItem{id: "3", title: "Acme B", workspace: "Acme"},
		boardsListItem{id: "4", title: "Personal A", workspace: "Personal"},
	}

	newItems, newIdx := insertBoardItem(items, boardsListItem{id: "5", title: "Acme C", workspace: "Acme"})

	if newIdx != 1 {
		t.Fatalf("expected the new Acme board to join the front of the Acme group at index 1, got %d", newIdx)
	}
	if bi := newItems[newIdx].(boardsListItem); bi.id != "5" {
		t.Fatalf("expected board 5 at index %d, got %+v", newIdx, newItems[newIdx])
	}
	// Starred board stays first; nothing was displaced out of order.
	if bi := newItems[0].(boardsListItem); bi.id != "1" {
		t.Fatalf("expected the starred board to stay at index 0, got %+v", newItems[0])
	}
	if len(newItems) != 5 {
		t.Fatalf("expected 5 items, got %d", len(newItems))
	}
}

// TestInsertBoardItem_NewGroupGoesToEnd locks in that a board whose workspace
// group has no members yet is appended rather than inserted mid-list.
func TestInsertBoardItem_NewGroupGoesToEnd(t *testing.T) {
	items := []list.Item{
		boardsListItem{id: "1", title: "Acme A", workspace: "Acme"},
		boardsListItem{id: "2", title: "Acme B", workspace: "Acme"},
	}

	newItems, newIdx := insertBoardItem(items, boardsListItem{id: "3", title: "Solo", workspace: "Personal"})

	if newIdx != 2 {
		t.Fatalf("expected the first board of a new group at the end (index 2), got %d", newIdx)
	}
	if bi := newItems[2].(boardsListItem); bi.id != "3" {
		t.Fatalf("expected board 3 at index 2, got %+v", newItems[2])
	}
}

// TestRenderBoardLineMarksActiveTimerBoard verifies the board with a
// running/paused timer (see config.GetActiveTimerBoardId) is marked, and
// that a board without one isn't — mirroring the same in-place marker
// convention the cards screen uses for the timed card itself.
func TestRenderBoardLineMarksActiveTimerBoard(t *testing.T) {
	item := boardsListItem{id: "board1", title: "Project X"}

	marked := renderBoardLine(item, false, true, 80)
	if !strings.Contains(marked, "⏱") {
		t.Fatalf("expected the timer marker on the active-timer board's row, got: %q", marked)
	}

	unmarked := renderBoardLine(item, false, false, 80)
	if strings.Contains(unmarked, "⏱") {
		t.Fatalf("did not expect the timer marker on a board with no active timer, got: %q", unmarked)
	}
}

// TestFilterPreservesBoardOrder reproduces applying a search filter
// scrambling the starred/workspace order into fuzzy-match-score order
// instead. The list must match without re-sorting.
func TestFilterPreservesBoardOrder(t *testing.T) {
	m := NewSelectBoardScreen()

	targets := []string{"xyz banana", "abc xerox", "xerox apple"}
	ranks := m.boardsList.Filter("x", targets)

	if len(ranks) != len(targets) {
		t.Fatalf("expected all %d targets to match, got %d: %#v", len(targets), len(ranks), ranks)
	}
	for i, r := range ranks {
		if r.Index != i {
			t.Fatalf("expected filtered results in original order [0,1,2], got index %d at position %d (full: %#v)", r.Index, i, ranks)
		}
	}
}
