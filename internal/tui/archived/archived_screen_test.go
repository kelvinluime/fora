package archived

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/list"
)

// TestViewNeverExceedsHeight guards against the exact bug this was written
// for: with enough items to fully pack the screen, View()'s rendered output
// must never exceed the configured terminal height, or the header scrolls
// out of view.
func TestViewNeverExceedsHeight(t *testing.T) {
	m := NewArchivedScreen()
	m.width = 100
	m.height = 40
	m.isFetching = false
	m.currentBoardTitle = "Example Board"

	items := make([]list.Item, 0, 500)
	now := time.Now()
	for i := 0; i < 500; i++ {
		archivedAt := now.AddDate(0, 0, -i)
		items = append(items, archivedCardItem{
			id:         string(rune('a' + i%26)),
			title:      "card",
			listName:   "Done",
			archivedAt: &archivedAt,
		})
	}
	m.list.SetItems(items)
	m.list.SetSize(m.width, availHeight(m.height, false))

	out := m.View()
	lines := strings.Count(out, "\n") + 1
	if lines > m.height {
		t.Errorf("View() rendered %d lines, want <= %d (height); header would scroll out of view", lines, m.height)
	}
}

// TestFilterPreservesRecencyOrder reproduces applying a search filter
// scrambling the most-recently-archived-first order into fuzzy-match-score
// order instead. The list must match without re-sorting.
func TestFilterPreservesRecencyOrder(t *testing.T) {
	m := NewArchivedScreen()

	targets := []string{"xyz banana", "abc xerox", "xerox apple"}
	ranks := m.list.Filter("x", targets)

	if len(ranks) != len(targets) {
		t.Fatalf("expected all %d targets to match, got %d: %#v", len(targets), len(ranks), ranks)
	}
	for i, r := range ranks {
		if r.Index != i {
			t.Fatalf("expected filtered results in original order [0,1,2], got index %d at position %d (full: %#v)", r.Index, i, ranks)
		}
	}
}
