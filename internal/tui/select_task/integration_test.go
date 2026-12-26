package select_task

import (
	"os"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/local"
)

func withTempHomeLocalMode(t *testing.T, fn func(boardID string)) {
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
	if err := config.SetLocalMode(true); err != nil {
		t.Fatalf("SetLocalMode: %v", err)
	}
	board, err := local.CreateBoard("Test Board")
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}
	if err := config.SetCurrentBoardId(board.ID); err != nil {
		t.Fatalf("SetCurrentBoardId: %v", err)
	}
	fn(board.ID)
}

// runCmd drains a tea.Cmd (and any tea.BatchMsg it produces) back into m via
// Update, following the same message loop bubbletea itself runs, so this
// exercises the exact production dispatch chain instead of hand-built
// messages.
func runCmd(t *testing.T, m taskScreenModel, cmd tea.Cmd) taskScreenModel {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if msg == nil {
		return m
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = runCmd(t, m, c)
		}
		return m
	}
	updated, nextCmd := m.Update(msg)
	m = updated.(taskScreenModel)
	return runCmd(t, m, nextCmd)
}

// TestNewCardEndToEndLandsBelowCursor reproduces the reported bug: create a
// card via the real 'n' keypress -> type -> enter flow (going through the
// actual addTask command and local.AddCard, not a hand-built message), then
// run the real confirming fetch, and check where the card ends up rendered.
func TestNewCardEndToEndLandsBelowCursor(t *testing.T) {
	withTempHomeLocalMode(t, func(boardID string) {
		lists, err := local.GetLists(boardID)
		if err != nil {
			t.Fatalf("GetLists: %v", err)
		}
		var doingID string
		for _, l := range lists {
			if l.Name == "Doing" {
				doingID = l.ID
			}
		}

		// Seed Doing with two cards: cursor will land on "Anchor card"
		// (created second, so it has the higher pos and displays on top).
		if _, err := local.AddCard(boardID, doingID, "Other card", 0, false); err != nil {
			t.Fatalf("AddCard(Other card): %v", err)
		}
		anchor, err := local.AddCard(boardID, doingID, "Anchor card", 0, false)
		if err != nil {
			t.Fatalf("AddCard(Anchor card): %v", err)
		}

		m := NewTaskScreen()
		m.width = 100
		m.height = 30

		// Real initial fetch, exactly as Init() would dispatch it.
		m = runCmd(t, m, fetchTrelloCards(m.requestGen))

		// Move the cursor onto the anchor card (the empty "To Do" list's
		// placeholder gets initial focus by default — not relevant here).
		if !selectItemByID(&m.tasksList, m.tasksList.Items(), anchor.ID) {
			t.Fatalf("could not select anchor card %q", anchor.ID)
		}
		selected, ok := m.tasksList.SelectedItem().(taskListItem)
		if !ok || selected.id != anchor.ID {
			t.Fatalf("expected cursor on anchor card %q, got %+v", anchor.ID, selected)
		}

		// Press 'n', type "test", press enter — the real key path.
		updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
		m = updated.(taskScreenModel)
		m = runCmd(t, m, cmd)
		if !m.isAddingTask {
			t.Fatalf("expected isAddingTask after 'n'")
		}
		if m.addTaskAnchorCardID != anchor.ID {
			t.Fatalf("expected anchor %q, got %q", anchor.ID, m.addTaskAnchorCardID)
		}

		for _, r := range "test" {
			updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			m = updated.(taskScreenModel)
			m = runCmd(t, m, cmd)
		}

		updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = updated.(taskScreenModel)
		// This runs addTask() for real -> local.AddCard with our computed
		// pos, producing the real addTaskMessage, which the handler in
		// Update() reacts to (optimistic insert + dispatches the real
		// confirming fetchTrelloCards).
		m = runCmd(t, m, cmd)

		items := m.tasksList.Items()
		idxOf := func(title string) int {
			for i, it := range items {
				if ti, ok := it.(taskListItem); ok && ti.title == title {
					return i
				}
			}
			return -1
		}
		testIdx := idxOf("test")
		anchorIdx := idxOf("Anchor card")
		t.Logf("final order:")
		for i, it := range items {
			if ti, ok := it.(taskListItem); ok {
				t.Logf("  [%d] %-30s list=%-6s pos=%v", i, ti.title, ti.description, ti.pos)
			}
		}
		if testIdx != anchorIdx+1 {
			t.Fatalf("expected 'test' immediately after anchor (anchorIdx=%d), got testIdx=%d", anchorIdx, testIdx)
		}
	})
}
