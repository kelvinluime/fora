package select_task

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/root"
	"github.com/muesli/reflow/truncate"
)

// TestMain initializes tui.RootScreen so code paths that call
// PushScreen/PopScreen/PublishMessage (e.g. starting a timer) don't panic.
func TestMain(m *testing.M) {
	systrayCh := make(chan systray.SystrayMsg, 256)
	go func() {
		for range systrayCh {
		}
	}()
	tui.RootScreen = root.NewRootScreen(noopModel{}, systrayCh)
	os.Exit(m.Run())
}

type noopModel struct{}

func (noopModel) Init() tea.Cmd                       { return nil }
func (noopModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return noopModel{}, nil }
func (noopModel) View() string                        { return "" }

func TestPrepend(t *testing.T) {
	original := []int{3, 4}
	result := Prepend(original, 1, 2)
	expected := []int{1, 2, 3, 4}
	if len(result) != len(expected) {
		t.Fatalf("expected length %d, got %d", len(expected), len(result))
	}
	for i, v := range expected {
		if result[i] != v {
			t.Errorf("expected %d at index %d, got %d", v, i, result[i])
		}
	}
}

func TestTaskShortcutBindings(t *testing.T) {
	keys := newDelegateKeyMap()
	space := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	i := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}}

	if !key.Matches(space, keys.choose) {
		t.Fatal("expected space to start / switch the session")
	}
	if !key.Matches(enter, keys.description) {
		t.Fatal("expected enter to open the task description")
	}
	if !key.Matches(i, keys.hideNames) {
		t.Fatal("expected i to toggle hide/show")
	}
	if key.Matches(enter, keys.choose) {
		t.Fatal("did not expect enter to start the session")
	}
	if key.Matches(space, keys.description) {
		t.Fatal("did not expect space to open the description")
	}
}

// The cards screen no longer carries session controls: the clock doesn't count
// here, so space / r / s must not reach the controller. Only the timer screen
// and the active card's notes drive the session.
func TestCardsScreenHasNoSessionControls(t *testing.T) {
	d := newItemDelegate(newDelegateKeyMap())
	for _, b := range d.ShortHelpFunc() {
		desc := b.Help().Desc
		if strings.Contains(desc, "pause") || strings.Contains(desc, "reset") ||
			strings.Contains(desc, "skip") {
			t.Errorf("cards screen still advertises a session control: %q", desc)
		}
	}
}

// findOpenDescription runs a Cmd (recursing through tea.BatchMsg) and
// returns the openDescriptionMessage it produces, if any.
func findOpenDescription(cmd tea.Cmd) (openDescriptionMessage, bool) {
	if cmd == nil {
		return openDescriptionMessage{}, false
	}
	switch mm := cmd().(type) {
	case openDescriptionMessage:
		return mm, true
	case tea.BatchMsg:
		for _, c := range mm {
			if od, ok := findOpenDescription(c); ok {
				return od, true
			}
		}
	}
	return openDescriptionMessage{}, false
}

// TestDescriptionKeyOpensHighlightedCard verifies pressing enter opens the
// description for the card actually highlighted, not one shifted by paging.
// This screen previously used "d" for description, which collided with
// bubbles/list's default "d" = NextPage binding (list's own NextPage handler
// ran first, moving the cursor before the delegate read the selection) — now
// that description is on enter, which bubbles/list doesn't bind to anything
// in the default (non-filtering) keymap, there's no such collision.
func TestDescriptionKeyOpensHighlightedCard(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing"}

	var items []list.Item
	for i := 0; i < 25; i++ {
		items = append(items, taskListItem{
			id:          fmt.Sprintf("card%02d", i),
			title:       fmt.Sprintf("Task %02d", i),
			description: "Doing",
		})
	}
	m.tasksList.SetItems(items)
	m.tasksList.Select(0)

	// A viewport small enough that the list keeps several internal pages.
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = updated.(taskScreenModel)

	// Move the cursor well past the first page.
	for i := 0; i < 12; i++ {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		m = updated.(taskScreenModel)
	}

	want, ok := m.tasksList.SelectedItem().(taskListItem)
	if !ok {
		t.Fatal("expected a card to be selected after navigating")
	}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(taskScreenModel)

	od, ok := findOpenDescription(cmd)
	if !ok {
		t.Fatal("expected pressing enter to emit an openDescriptionMessage")
	}
	if od.itemID != want.id {
		t.Fatalf("enter opened description for %q, want the highlighted card %q", od.itemID, want.id)
	}
	if got := m.tasksList.Index(); got != 12 {
		t.Fatalf("pressing enter moved the cursor to index %d, want it left at 12", got)
	}
}

// TestStaleFetchDoesNotClobberNewerMove reproduces the bug where moving a
// card right after the initial screen load could get reverted: the initial
// full fetch (dispatched from Init) and the move's own full fetch race, and
// if the initial fetch's response arrives second, it overwrites the screen
// with the card's pre-move list. Each fetch/move dispatch is stamped with a
// monotonically increasing requestGen, and a response should be dropped if a
// newer request has been dispatched since.
func TestStaleFetchDoesNotClobberNewerMove(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}

	// Simulates the initial load's fetch (gen 1) still being in flight when
	// the move (gen 2) is dispatched and resolves first.
	m.requestGen = 2

	moved, _ := m.Update(moveTaskRightMessage{
		gen:      2,
		listName: "Done",
		cards: []*trello.Card{
			{ID: "card1", Name: "Task", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = moved.(taskScreenModel)

	assertCard1List(t, m, "Done")

	// The stale initial-load fetch (gen 1) now resolves, reflecting the
	// pre-move board state. It must be ignored.
	stale, _ := m.Update(fetchTrelloCardsMessage{
		gen: 1,
		cards: []*trello.Card{
			{ID: "card1", Name: "Task", List: &trello.List{Name: "Doing"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = stale.(taskScreenModel)

	assertCard1List(t, m, "Done")
}

// TestFastMoveBumpsRequestGen reproduces the bug where moving a card while
// the screen is still loading left it stuck at the top: once boardListOrder
// is known, moveRight/moveLeft take the "fast path" (moveCardToList), which
// patches only the moved card in place and never itself refetches the
// board. If that fast path doesn't bump requestGen, a full fetch still in
// flight from the initial load (same, now-stale gen) can land afterward and
// overwrite the board back to the pre-move state.
func TestFastMoveBumpsRequestGen(t *testing.T) {
	m := NewTaskScreen()
	m.requestGen = 1 // simulates the initial-load fetch dispatched at gen 1, still in flight
	m.boardListOrder = []string{"Doing", "Done"}
	m.listNameToID = map[string]string{"Doing": "list-doing", "Done": "list-done"}
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task", description: "Doing"},
	})
	m.tasksList.Select(0)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'.'}})
	m = updated.(taskScreenModel)

	if m.requestGen == 1 {
		t.Fatal("expected the fast-path move to bump requestGen so a stale concurrent fetch gets dropped")
	}

	// The stale initial-load fetch (gen 1) resolves after the move was
	// dispatched. It reflects the pre-move board and must be ignored.
	stale, _ := m.Update(fetchTrelloCardsMessage{
		gen: 1,
		cards: []*trello.Card{
			{ID: "card1", Name: "Task", List: &trello.List{Name: "Doing"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = stale.(taskScreenModel)

	// The fast move's own success response arrives.
	moved, _ := m.Update(moveCardMessage{cardID: "card1", listName: "Done"})
	m = moved.(taskScreenModel)

	assertCard1List(t, m, "Done")
}

// TestMoveConfirmFollowsManualCursorMove reproduces the bug where moving a
// card, then quickly moving the cursor elsewhere before that move's
// background confirmation lands, snapped the cursor back onto the moved
// card once the confirmation arrived — instead of staying put wherever the
// user had since navigated to.
func TestMoveConfirmFollowsManualCursorMove(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.listNameToID = map[string]string{"Doing": "list-doing", "Done": "list-done"}
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		taskListItem{id: "card2", title: "Task 2", description: "Doing"},
	})
	m.tasksList.Select(0) // card1

	// Move card1 right (fast path — target list already known, so this
	// resolves via moveCardToList/moveCardMessage rather than a full
	// refetch).
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'.'}})
	m = updated.(taskScreenModel)

	// Before that move's confirmation lands, the user quickly moves the
	// cursor onto card2 (still in Doing).
	for i, it := range m.tasksList.Items() {
		if ti, ok := it.(taskListItem); ok && ti.id == "card2" {
			m.tasksList.Select(i)
		}
	}
	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != "card2" {
		t.Fatalf("setup: expected card2 selected before the confirmation lands, got %#v", m.tasksList.SelectedItem())
	}

	// The move's confirmation now arrives.
	resolved, _ := m.Update(moveCardMessage{cardID: "card1", listName: "Done", gen: m.requestGen})
	m = resolved.(taskScreenModel)

	selected, ok := m.tasksList.SelectedItem().(taskListItem)
	if !ok || selected.id != "card2" {
		t.Fatalf("expected selection to stay on card2 (where the user navigated to), got %#v", m.tasksList.SelectedItem())
	}
}

// TestSlowMoveSelectsMovedCard reproduces the "screen doesn't follow" bug:
// while the screen is still loading, boardListOrder isn't known yet, so a
// move takes the "slow path" (moveTaskRight/moveTaskLeft), which rebuilds
// the entire item list from a fresh fetch via cardsToItems. That re-sort
// puts the moved card at a different flat index than before, but the list's
// cursor index was never updated to follow it — so the highlighted/selected
// item silently became whatever card ended up at the old index (typically
// back at the top, in Doing) instead of the card that was actually moved.
func TestSlowMoveSelectsMovedCard(t *testing.T) {
	m := NewTaskScreen()
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		taskListItem{id: "card2", title: "Task 2", description: "Doing"},
	})
	m.tasksList.Select(0) // card1 selected

	resolved, _ := m.Update(moveTaskRightMessage{
		gen:      0,
		cardID:   "card1",
		listName: "Done",
		cards: []*trello.Card{
			{ID: "card2", Name: "Task 2", List: &trello.List{Name: "Doing"}},
			{ID: "card1", Name: "Task 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	selected, ok := m.tasksList.SelectedItem().(taskListItem)
	if !ok || selected.id != "card1" {
		t.Fatalf("expected selection to follow card1 into Done, got %#v", m.tasksList.SelectedItem())
	}
}

// TestBuildDetailLinesWrapsLongTitle reproduces the bug where a card title
// longer than the preview panel width was truncated with an ellipsis instead
// of wrapping, hiding part of the title the preview panel exists to show.
func TestBuildDetailLinesWrapsLongTitle(t *testing.T) {
	item := taskListItem{
		title: "This is a deliberately long example card title used to verify that the preview panel wraps instead of truncating it",
	}
	width := 40

	lines := buildDetailLines(item, width)

	if len(lines) < 2 {
		t.Fatalf("expected the title to wrap across multiple lines, got %d line(s): %#v", len(lines), lines)
	}
	for _, l := range lines[:2] {
		if strings.Contains(l, "…") {
			t.Fatalf("expected wrapped title lines, got truncated line: %q", l)
		}
	}
}

// TestBuildDetailLinesShowsAttachmentCount locks in that the preview pane
// surfaces a card's attachment count (from card.Badges.Attachments) and
// omits the indicator entirely when there are none.
func TestBuildDetailLinesShowsAttachmentCount(t *testing.T) {
	many := strings.Join(buildDetailLines(taskListItem{title: "Card", description: "Doing", attachmentCount: 3}, 60), "\n")
	if !strings.Contains(many, "3 attachments") {
		t.Fatalf("expected the preview to show the attachment count, got:\n%s", many)
	}

	one := strings.Join(buildDetailLines(taskListItem{title: "Card", description: "Doing", attachmentCount: 1}, 60), "\n")
	if !strings.Contains(one, "1 attachment") || strings.Contains(one, "1 attachments") {
		t.Fatalf("expected singular 'attachment' for a count of 1, got:\n%s", one)
	}

	none := strings.Join(buildDetailLines(taskListItem{title: "Card", description: "Doing"}, 60), "\n")
	if strings.Contains(none, "attachment") {
		t.Fatalf("expected no attachment indicator when the count is zero, got:\n%s", none)
	}
}

// TestWrapTextWrapsLongTokenInsteadOfTruncating reproduces a long single
// token (a URL, typically) getting cut short with an ellipsis instead of
// staying fully readable across multiple lines — losing the tail of a URL
// makes it useless even as plain, non-clickable text.
func TestWrapTextWrapsLongTokenInsteadOfTruncating(t *testing.T) {
	token := "https://example.com/a-long-section-name/a-long-example-article-title/"
	width := 20

	lines := wrapText(token, width, false)

	joined := strings.Join(lines, "")
	if strings.Contains(joined, "…") {
		t.Fatalf("expected no truncation ellipsis, got: %#v", lines)
	}
	if joined != token {
		t.Fatalf("expected the full token preserved across wrapped lines, got %q, want %q", joined, token)
	}
	for _, l := range lines {
		if len([]rune(l)) > width {
			t.Fatalf("expected every wrapped line to fit within width %d, got %q (%d runes)", width, l, len([]rune(l)))
		}
	}
}

// TestBuildDetailLinesCleansMarkdownLinks reproduces the cards-screen detail
// preview showing raw "[text](url "title")" markdown syntax — wrapped
// mid-link, since wrapText has no idea it's one atomic unit — instead of the
// clean, clickable rendering the description screen gives the same text.
func TestBuildDetailLinesCleansMarkdownLinks(t *testing.T) {
	item := taskListItem{
		title: "Card",
		desc:  `[https://example.com/some/very/long/path/that/would/wrap](https://example.com/some/very/long/path/that/would/wrap "title")`,
	}

	lines := buildDetailLines(item, 40)

	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "](") || strings.Contains(joined, `"title"`) {
		t.Fatalf("expected raw markdown link syntax to be cleaned, got: %q", joined)
	}
	if !strings.Contains(joined, "example.com") {
		t.Fatalf("expected the URL's display text to still be present, got: %q", joined)
	}
}

// TestBuildDetailLinesHyperlinksShortURL verifies a URL that fits on one
// wrapped line is rendered as a clickable OSC 8 hyperlink targeting the full
// URL, with trailing sentence punctuation left outside the link.
func TestBuildDetailLinesHyperlinksShortURL(t *testing.T) {
	item := taskListItem{
		title: "Card",
		desc:  "See https://example.com/path.",
	}

	lines := buildDetailLines(item, 40)
	joined := strings.Join(lines, "\n")

	want := "\x1b]8;;https://example.com/path\x1b\\https://example.com/path\x1b]8;;\x1b\\"
	if !strings.Contains(joined, want) {
		t.Fatalf("expected a hyperlink targeting the full URL, got: %q", joined)
	}
	if !strings.Contains(joined, oscHyperlinkClose+".") {
		t.Fatalf("expected the sentence-ending period outside the hyperlink, got: %q", joined)
	}
}

// TestBuildDetailLinesHyperlinksLongURLAcrossWrap reproduces a previously
// reported bug: a URL long enough to wrap across multiple lines in this
// pane was never clickable at all, and this pane's rows go through
// truncate.String() as a terminal-desync safety net, whose ANSI parser
// mishandles OSC 8 sequences (see truncateOSC8Safe) — so naively hyperlinking
// here risked a corrupted, dangling escape sequence rather than no link.
// This verifies every wrapped line of the URL ends up hyperlinked (each
// line gets its own open/close pair — see
// TestWrapTextLongURLHyperlinkNeverSpansALine for why it isn't one pair
// spanning every line), and that stripping the markers recovers the exact
// original URL.
func TestBuildDetailLinesHyperlinksLongURLAcrossWrap(t *testing.T) {
	url := "https://example.com/some/very/long/path/that/will/not/fit/on/one/narrow/line"
	item := taskListItem{
		title: "Card",
		desc:  "See " + url + " for details",
	}

	lines := buildDetailLines(item, 40)
	joined := strings.Join(lines, "\n")

	// Each wrapped line opens its own hyperlink (tagged with a shared id —
	// see oscHyperlinkOpenWithID) rather than one pair spanning every line,
	// so check for the URL as an OSC 8 target rather than one exact open
	// sequence.
	if !strings.Contains(joined, ";"+url+"\x1b\\") {
		t.Fatalf("expected an OSC 8 open naming the full, unwrapped url %q, got: %q", url, joined)
	}
	if !strings.Contains(joined, oscHyperlinkClose) {
		t.Fatalf("expected a matching OSC 8 close, got: %q", joined)
	}
	// Stripping the OSC 8 markers and all whitespace/newlines (wrapping
	// inserts line breaks, not real characters) must recover exactly the
	// original URL, with no bytes lost or duplicated — e.g. no
	// wrap-continuation artifact leaking into the visible text, the same
	// class of bug fixed for the description screen.
	stripped := strings.ReplaceAll(joined, oscHyperlinkClose, "")
	stripped = strings.ReplaceAll(stripped, oscHyperlinkOpen(url), "")
	squash := func(s string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", "")), "")
	}
	if !strings.Contains(squash(stripped), squash(url)) {
		t.Fatalf("expected the visible text to still contain the full, unbroken url once OSC 8 markers are removed, got: %q", squash(stripped))
	}
}

// TestWrapTextLongURLHyperlinkNeverSpansALine reproduces a real, reported
// bug: a hyperlink opened on one wrapped line and only closed several lines
// later stayed "open" from the terminal's point of view across the
// intervening newlines. In the single-column description screen that's
// harmless (nothing else is on those lines), but this pane's rows interleave
// each right-column line with independent, unrelated left-column content —
// so the still-open hyperlink swept an unrelated card title into the link
// too, rendering it visibly underlined. Every wrapped line must be
// independently balanced: any OSC 8 open on a line must be closed before
// that line's own newline.
func TestWrapTextLongURLHyperlinkNeverSpansALine(t *testing.T) {
	url := "https://example.com/a-long-section-name/a-long-example-article-title/"
	lines := wrapText(url, 40, true)

	if len(lines) < 2 {
		t.Fatalf("setup: expected the url to wrap across multiple lines, got %d: %#v", len(lines), lines)
	}
	for i, line := range lines {
		// Every OSC 8 sequence (open or close) starts with oscHyperlinkPrefix;
		// each open is tagged with a group id now (see
		// oscHyperlinkOpenWithID), so count total occurrences of the shared
		// prefix and subtract the (exact-match) closes to get the opens.
		closes := strings.Count(line, oscHyperlinkClose)
		opens := strings.Count(line, oscHyperlinkPrefix) - closes
		if opens != closes {
			t.Fatalf("line %d is not self-contained: %d open(s) vs %d close(s) — a hyperlink left open past this line's newline would sweep unrelated content on the next physical row into the link: %q", i, opens, closes, line)
		}
	}
}

// idParamRe extracts an OSC 8 open sequence's id parameter, e.g. "fora-hl-1"
// from "\x1b]8;id=fora-hl-1;https://...\x1b\\".
var idParamRe = regexp.MustCompile(`\x1b\]8;id=([^;]+);`)

// TestWrapTextLongURLHyperlinkLinesShareGroupID verifies every wrapped
// line's OSC 8 open is tagged with the same id parameter. Terminals that
// implement OSC 8's optional id grouping treat same-id spans as one logical
// link, highlighting every line together on hover — even though (see
// TestWrapTextLongURLHyperlinkNeverSpansALine) each is independently opened
// and closed to avoid sweeping in unrelated content.
func TestWrapTextLongURLHyperlinkLinesShareGroupID(t *testing.T) {
	url := "https://example.com/a-long-section-name/a-long-example-article-title/"
	lines := wrapText(url, 40, true)

	if len(lines) < 2 {
		t.Fatalf("setup: expected the url to wrap across multiple lines, got %d: %#v", len(lines), lines)
	}
	var firstID string
	for i, line := range lines {
		m := idParamRe.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("line %d has no OSC 8 id parameter: %q", i, line)
		}
		if firstID == "" {
			firstID = m[1]
			continue
		}
		if m[1] != firstID {
			t.Fatalf("line %d has id %q, want %q (every wrapped line of the same URL must share one group id)", i, m[1], firstID)
		}
	}
}

// TestFetchResolvingAfterCursorMoveKeepsSelection reproduces the bug where
// moving the cursor away from the Doing list right after the cache-loaded
// initial render, then having the initial live fetch resolve, could silently
// snap the selection back to a different card. SetItems() preserves the
// cursor's numeric index, not the card it pointed at, so if the live fetch's
// item order differs at all from the cached order (a card added/removed
// remotely, Pos drift, etc.), the same index can land on a different card
// after the swap — which looks just like the selection jumping back to Doing.
func TestFetchResolvingAfterCursorMoveKeepsSelection(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.initialFocusApplied = true // cache-loaded focus already applied, as in the real constructor
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "doing1", title: "Doing 1", description: "Doing"},
		taskListItem{id: "doing2", title: "Doing 2", description: "Doing"},
		taskListItem{id: "done1", title: "Done 1", description: "Done"},
	})
	m.tasksList.Select(2) // user moved the cursor to done1 before the fetch resolved

	// The live fetch resolves with a new card inserted ahead of doing1,
	// shifting every later card's index by one relative to the cached list.
	resolved, _ := m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing0", Name: "Doing 0", List: &trello.List{Name: "Doing"}},
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "doing2", Name: "Doing 2", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	selected, ok := m.tasksList.SelectedItem().(taskListItem)
	if !ok || selected.id != "done1" {
		t.Fatalf("expected selection to stay on done1, got %#v", m.tasksList.SelectedItem())
	}
}

// addCard drives the real "add a card" path on m: it inserts the optimistic
// temp row the Enter handler creates, then resolves addTask's API call with
// the real card. It returns the model with the confirming fetch dispatched
// and the cursor on the new card, exactly as the app leaves it.
func addCard(t *testing.T, m taskScreenModel, cardID, title, listName string) taskScreenModel {
	t.Helper()
	tempID := "__pending_" + cardID
	m.pendingNewCardTempID = tempID
	m.addTaskListName = listName
	insertAt := insertIndexFor(m.tasksList.Items(), m.addTaskAnchorCardID, listName)
	m.tasksList.InsertItem(insertAt, taskListItem{id: tempID, title: title, description: listName})
	m.restoreSelection(listName, tempID)

	updated, _ := m.Update(addTaskMessage{
		card: &trello.Card{ID: cardID, Name: title, List: &trello.List{Name: listName}},
	})
	m = updated.(taskScreenModel)
	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != cardID {
		t.Fatalf("setup: expected the new card selected after the add confirmed, got %#v", m.tasksList.SelectedItem())
	}
	return m
}

// selectCardByID moves the cursor onto cardID, as a j/k keypress would.
func selectCardByID(t *testing.T, m *taskScreenModel, cardID string) {
	t.Helper()
	for i, it := range m.tasksList.Items() {
		if ti, ok := it.(taskListItem); ok && ti.id == cardID {
			m.tasksList.Select(i)
			return
		}
	}
	t.Fatalf("setup: no item with id %q to select", cardID)
}

// TestAddCardConfirmFollowsManualCursorMove reproduces the reported bug: the
// cursor jumped back to a just-added card once it saved. Adding a card
// dispatched a confirming fetch that re-selected the new card
// unconditionally, yanking the cursor back from wherever the user had
// navigated to while that fetch was still in flight.
func TestAddCardConfirmFollowsManualCursorMove(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.initialFocusApplied = true
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "doing1", title: "Doing 1", description: "Doing"},
		taskListItem{id: "done1", title: "Done 1", description: "Done"},
	})
	m = addCard(t, m, "new1", "New Task", "Doing")

	selectCardByID(t, &m, "done1") // user moves the cursor while the fetch is in flight

	resolved, _ := m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "new1", Name: "New Task", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != "done1" {
		t.Fatalf("expected selection to stay on done1 (where the user navigated to), got %#v", m.tasksList.SelectedItem())
	}

	// A second fetch must not yank it back either.
	resolved, _ = m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "new1", Name: "New Task", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != "done1" {
		t.Fatalf("expected a later fetch to leave the cursor on done1, got %#v", m.tasksList.SelectedItem())
	}
}

// TestAddCardConfirmKeepsCursorOnNewCard covers the other half: with the
// cursor left on the card just added, the confirming fetch's re-sort must
// keep it there rather than leaving the cursor at a numeric index that now
// points at a different card.
func TestAddCardConfirmKeepsCursorOnNewCard(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.initialFocusApplied = true
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "doing1", title: "Doing 1", description: "Doing"},
		taskListItem{id: "done1", title: "Done 1", description: "Done"},
	})
	m = addCard(t, m, "new1", "New Task", "Doing")

	// The fetch resolves with another card added remotely ahead of it,
	// shifting the new card's index.
	resolved, _ := m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing0", Name: "Doing 0", List: &trello.List{Name: "Doing"}},
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "new1", Name: "New Task", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != "new1" {
		t.Fatalf("expected selection to follow the newly added card, got %#v", m.tasksList.SelectedItem())
	}
}

// TestAddCardConfirmKeepsCursorOnEmptyListPlaceholder covers the cursor
// being parked on an empty list's "+ add a card" row when the add's
// confirming fetch lands. A placeholder has no card ID to anchor to, only
// its list name — it must still stay put rather than jumping to the card
// that was just added.
func TestAddCardConfirmKeepsCursorOnEmptyListPlaceholder(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.initialFocusApplied = true
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "doing1", title: "Doing 1", description: "Doing"},
		emptyListPlaceholder("Done"),
	})
	m = addCard(t, m, "new1", "New Task", "Doing")

	selectCardByID(t, &m, "") // the Done placeholder

	resolved, _ := m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "new1", Name: "New Task", List: &trello.List{Name: "Doing"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	selected, ok := m.tasksList.SelectedItem().(taskListItem)
	if !ok || selected.id != "" || selected.description != "Done" {
		t.Fatalf("expected selection to stay on the Done empty-list placeholder, got %#v", m.tasksList.SelectedItem())
	}
}

// TestAddCardConfirmKeepsCursorInListWhenResponseLacksNewCard covers the
// confirming fetch racing the create: Trello reads are not read-after-write
// consistent, so the response can still omit the card just made. The cursor
// must fall back to that card's list rather than snapping to the top of the
// whole board.
func TestAddCardConfirmKeepsCursorInListWhenResponseLacksNewCard(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.initialFocusApplied = true
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "doing1", title: "Doing 1", description: "Doing"},
		taskListItem{id: "done1", title: "Done 1", description: "Done"},
	})
	m = addCard(t, m, "new1", "New Task", "Done")

	resolved, _ := m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	selected, ok := m.tasksList.SelectedItem().(taskListItem)
	if !ok || selected.description != "Done" {
		t.Fatalf("expected the cursor to stay in Done (the new card's list), got %#v", m.tasksList.SelectedItem())
	}
}

// TestColdOpenAddDoesNotRestoreStaleCachedCursor covers opening a board with
// no cached cards — so the constructor never applied the cached cursor and
// initialFocusApplied is still false — then adding a card and moving the
// cursor before the first real fetch lands. The stale position from the last
// session must not outrank where the user actually is.
func TestColdOpenAddDoesNotRestoreStaleCachedCursor(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.initialFocusApplied = false // no cached cards, so focus was never applied
	m.cachedCursorListName = "Doing"
	m.cachedCursorCardID = "stale1" // where the cursor sat last session
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "stale1", title: "Stale 1", description: "Doing"},
		taskListItem{id: "done1", title: "Done 1", description: "Done"},
	})
	m = addCard(t, m, "new1", "New Task", "Doing")

	selectCardByID(t, &m, "done1")

	resolved, _ := m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "stale1", Name: "Stale 1", List: &trello.List{Name: "Doing"}},
			{ID: "new1", Name: "New Task", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != "done1" {
		t.Fatalf("expected selection to stay on done1, not the cached position, got %#v", m.tasksList.SelectedItem())
	}
	if !m.initialFocusApplied {
		t.Fatal("expected initialFocusApplied to latch once real items landed, so a later fetch cannot re-apply the cached position")
	}
}

// TestFirstFetchAppliesCachedCursorPosition covers the genuine cold open:
// nothing on screen to follow, so the first real fetch restores the (list,
// card) read from cache at construction — and latches the flag so no later
// fetch re-applies it on top of the user's own navigation.
func TestFirstFetchAppliesCachedCursorPosition(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.initialFocusApplied = false       // cold open, cache-loaded focus not yet applied
	m.tasksList.SetItems([]list.Item{}) // and no cached cards, so nothing is on screen yet
	m.cachedCursorListName = "Done"
	m.cachedCursorCardID = "done1"

	resolved, _ := m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != "done1" {
		t.Fatalf("expected the cached cursor position to be restored, got %#v", m.tasksList.SelectedItem())
	}
	if !m.initialFocusApplied {
		t.Fatal("expected initialFocusApplied to be set so a later fetch does not re-apply the cached position")
	}

	// The user navigates away; a later fetch must leave them there.
	selectCardByID(t, &m, "doing1")
	resolved, _ = m.Update(fetchTrelloCardsMessage{
		gen: m.requestGen,
		cards: []*trello.Card{
			{ID: "doing1", Name: "Doing 1", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done 1", List: &trello.List{Name: "Done"}},
		},
		lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
	})
	m = resolved.(taskScreenModel)

	if selected, ok := m.tasksList.SelectedItem().(taskListItem); !ok || selected.id != "doing1" {
		t.Fatalf("expected a later fetch to leave the cursor on doing1, got %#v", m.tasksList.SelectedItem())
	}
}

// TestCardsToItemsAddsPlaceholderForEmptyList reproduces the gap where an
// empty list had no selectable row at all: the cursor could never land on
// it, so there was no way to target it with 'n' without first moving a card
// there. cardsToItems should insert a placeholder for any board list with no
// cards, in its correct board-order position.
func TestCardsToItemsAddsPlaceholderForEmptyList(t *testing.T) {
	cards := []*trello.Card{
		{ID: "card1", Name: "Task 1", List: &trello.List{Name: "Doing"}},
	}
	boardListOrder := []string{"To Do", "Doing", "Done"}

	items := cardsToItems(cards, boardListOrder)

	want := []string{"To Do:", "Doing:card1", "Done:"}
	if len(items) != len(want) {
		t.Fatalf("got %d items, want %d: %#v", len(items), len(want), items)
	}
	for i, it := range items {
		ti, ok := it.(taskListItem)
		if !ok {
			t.Fatalf("item %d: unexpected type %#v", i, it)
		}
		got := ti.description + ":" + ti.id
		if got != want[i] {
			t.Fatalf("item %d: got %q, want %q", i, got, want[i])
		}
	}
}

// TestUpdateItemListNameManagesPlaceholders reproduces the bug where moving
// the only card out of a list left that list with no selectable row (no
// placeholder was reinserted), while the destination list — which had a
// placeholder since it started empty — ended up showing both the stale
// placeholder and the newly arrived real card under the same header.
func TestUpdateItemListNameManagesPlaceholders(t *testing.T) {
	boardListOrder := []string{"Doing", "Done"}
	items := []list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		emptyListPlaceholder("Done"),
	}

	result := updateItemListName(items, "card1", "Done", boardListOrder, false)

	var foundDoingPlaceholder, foundDoneCard, foundDonePlaceholder bool
	for _, it := range result {
		ti := it.(taskListItem)
		switch {
		case ti.description == "Doing" && ti.id == "":
			foundDoingPlaceholder = true
		case ti.description == "Done" && ti.id == "card1":
			foundDoneCard = true
		case ti.description == "Done" && ti.id == "":
			foundDonePlaceholder = true
		}
	}
	if !foundDoingPlaceholder {
		t.Errorf("expected Doing to get an empty-list placeholder after losing its only card: %#v", result)
	}
	if !foundDoneCard {
		t.Errorf("expected card1 to have moved into Done: %#v", result)
	}
	if foundDonePlaceholder {
		t.Errorf("expected Done's stale placeholder to be removed now that it has a real card: %#v", result)
	}
}

// TestUpdateItemListNamePlacesAtFrontOrBack locks in that moving a card
// into a list with existing cards lands it at the front when atEnd is
// false (moving right, to the next list — surfaces it immediately) and at
// the back when atEnd is true (moving left, to the previous list — sent
// back behind what's already there, not cutting in front of it).
func TestUpdateItemListNamePlacesAtFrontOrBack(t *testing.T) {
	boardListOrder := []string{"Doing", "Done"}
	items := []list.Item{
		taskListItem{id: "moving", title: "Moving", description: "Doing"},
		taskListItem{id: "existing1", title: "Existing 1", description: "Done"},
		taskListItem{id: "existing2", title: "Existing 2", description: "Done"},
	}

	idsInDone := func(result []list.Item) []string {
		var ids []string
		for _, it := range result {
			ti := it.(taskListItem)
			if ti.description == "Done" {
				ids = append(ids, ti.id)
			}
		}
		return ids
	}

	front := updateItemListName(items, "moving", "Done", boardListOrder, false)
	wantFront := []string{"moving", "existing1", "existing2"}
	if got := idsInDone(front); !reflect.DeepEqual(got, wantFront) {
		t.Fatalf("atEnd=false: expected %v, got %v", wantFront, got)
	}

	back := updateItemListName(items, "moving", "Done", boardListOrder, true)
	wantBack := []string{"existing1", "existing2", "moving"}
	if got := idsInDone(back); !reflect.DeepEqual(got, wantBack) {
		t.Fatalf("atEnd=true: expected %v, got %v", wantBack, got)
	}
}

// TestUpdateItemListNameAnchorsWhenTargetListIsEmptyOfOtherItems reproduces
// a card ending up stranded at the very end of the entire board — past
// every later list, not just its own — after being re-processed a second
// time (e.g. the confirmation handler re-running updateItemListName on an
// already-optimistically-moved item) once it's the *only* item in its
// target list. Removing that one item to "move" it again leaves nothing in
// the target list to anchor the insertion point against, so the old
// fallback (insertAt := len(remaining), i.e. the very end) placed it after
// every other list's cards instead of just after its own list's (empty)
// slot.
func TestUpdateItemListNameAnchorsWhenTargetListIsEmptyOfOtherItems(t *testing.T) {
	boardListOrder := []string{"To Do", "Doing", "Done"}
	items := []list.Item{
		taskListItem{id: "todo1", title: "Todo 1", description: "To Do"},
		taskListItem{id: "moving", title: "Moving", description: "Doing"}, // the only card in Doing
		taskListItem{id: "done1", title: "Done 1", description: "Done"},
	}

	// Re-processing the move (as the confirmation handler does) with
	// "moving" already the sole occupant of "Doing".
	result := updateItemListName(items, "moving", "Doing", boardListOrder, false)

	var order []string
	for _, it := range result {
		order = append(order, it.(taskListItem).id)
	}
	want := []string{"todo1", "moving", "done1"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("expected %v (moving still between To Do and Done), got %v", want, order)
	}
}

// TestMoveConfirmDoesNotStrandSoleCardInTargetList is the end-to-end version
// of TestUpdateItemListNameAnchorsWhenTargetListIsEmptyOfOtherItems: move a
// card into an empty list (the fast path's optimistic update correctly
// places it there), then let the move's background confirmation land —
// which re-runs updateItemListName on an array where the moved card is
// already the sole occupant of its target list. Cursoring down from the
// list before it must land on the moved card, not skip past it into the
// list after.
func TestMoveConfirmDoesNotStrandSoleCardInTargetList(t *testing.T) {
	m := NewTaskScreen()
	m.width = 100
	m.height = 40
	m.tasksList.SetSize(m.width, m.height)
	m.boardListOrder = []string{"To Do", "Doing", "Done"}
	m.listNameToID = map[string]string{"To Do": "list-todo", "Doing": "list-doing", "Done": "list-done"}

	items := []list.Item{
		taskListItem{id: "todo1", title: "Todo 1", description: "To Do"},
		taskListItem{id: "moving", title: "Moving", description: "To Do"},
		emptyListPlaceholder("Doing"),
		taskListItem{id: "done1", title: "Done 1", description: "Done"},
	}
	m.tasksList.SetItems(items)
	if !selectItemByID(&m.tasksList, items, "moving") {
		t.Fatalf("setup: expected to find \"moving\" in initial items")
	}

	// Move it right (fast path — target list already known).
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'.'}})
	m = updated.(taskScreenModel)
	gen := m.requestGen

	// The move's background confirmation lands.
	resolved, _ := m.Update(moveCardMessage{cardID: "moving", listName: "Doing", atEnd: false, gen: gen})
	m = resolved.(taskScreenModel)

	if !selectItemByID(&m.tasksList, m.tasksList.Items(), "todo1") {
		t.Fatalf("setup: expected to find todo1 after the confirmation")
	}
	downed, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = downed.(taskScreenModel)

	selected, ok := m.tasksList.SelectedItem().(taskListItem)
	if !ok || selected.id != "moving" {
		t.Fatalf("expected cursoring down from todo1 to land on the moved card, got %#v", m.tasksList.SelectedItem())
	}
}

// TestRemoveItemByIDAddsPlaceholderWhenListEmptied reproduces the bug where
// archiving the last card in a list left it with no selectable row until the
// next full board fetch happened to reconcile it.
func TestRemoveItemByIDAddsPlaceholderWhenListEmptied(t *testing.T) {
	boardListOrder := []string{"Doing", "Done"}
	items := []list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		taskListItem{id: "card2", title: "Task 2", description: "Done"},
	}

	result := removeItemByID(items, "card1", boardListOrder)

	foundPlaceholder := false
	for _, it := range result {
		ti := it.(taskListItem)
		if ti.id == "card1" {
			t.Fatalf("expected card1 to be removed: %#v", result)
		}
		if ti.description == "Doing" && ti.id == "" {
			foundPlaceholder = true
		}
	}
	if !foundPlaceholder {
		t.Errorf("expected Doing to get an empty-list placeholder after archiving its only card: %#v", result)
	}
}

// TestAddTaskTargetsEmptyListPlaceholder verifies the cursor can rest on an
// empty list's placeholder row and that pressing 'n' from there targets that
// list directly, which is the whole point of adding the placeholder.
func TestAddTaskTargetsEmptyListPlaceholder(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		emptyListPlaceholder("Done"),
	})
	m.tasksList.Select(1) // the Done placeholder

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(taskScreenModel)

	if m.addTaskListName != "Done" {
		t.Fatalf("expected new task to target Done, got %q", m.addTaskListName)
	}
}

// TestEnterOnEmptyListPlaceholderStartsAddTask verifies pressing space while
// the cursor rests on a list's "+ add a card" row opens the new-card input
// for that list (same as "n"), and that space on a real card does not.
func TestEnterOnEmptyListPlaceholderStartsAddTask(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing", "Done"}
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		emptyListPlaceholder("Done"),
	})

	// Space on the real card must not start the add flow.
	m.tasksList.Select(0)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(taskScreenModel)
	if m.isAddingTask {
		t.Fatal("space on a real card should not start the add-task flow")
	}

	// Space on the placeholder opens the input, targeting that list.
	m.tasksList.Select(1)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(taskScreenModel)
	if !m.isAddingTask {
		t.Fatal("expected space on the '+ add a card' row to start the add-task flow")
	}
	if m.addTaskListName != "Done" {
		t.Fatalf("expected the new task to target Done, got %q", m.addTaskListName)
	}
	if !m.taskInput.Focused() {
		t.Fatal("expected the task title input to be focused")
	}
}

// TestRestoreCursorSelectionPrefersCard verifies the generic (list, card)
// cursor-memory restore used at initial load: when the remembered card still
// exists, select it — regardless of which list it's now in, so a card moved
// since the last session is still found.
func TestRestoreCursorSelectionPrefersCard(t *testing.T) {
	tasksList := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	items := []list.Item{
		taskListItem{id: "card1", description: "Doing"},
		taskListItem{id: "card2", description: "Done"},
	}
	tasksList.SetItems(items)

	restoreCursorSelection(&tasksList, items, "Doing", "card2")

	selected, ok := tasksList.SelectedItem().(taskListItem)
	if !ok || selected.id != "card2" {
		t.Fatalf("expected card2 selected, got %#v", tasksList.SelectedItem())
	}
}

// TestRestoreCursorSelectionFallsBackToListWhenCardGone reproduces the case
// where the remembered card was since archived/moved elsewhere: the cursor
// should land on the remembered list's first row instead (a real card or its
// empty-list placeholder), not silently stay wherever the list defaults to.
func TestRestoreCursorSelectionFallsBackToListWhenCardGone(t *testing.T) {
	tasksList := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	items := []list.Item{
		taskListItem{id: "card1", description: "Doing"},
		emptyListPlaceholder("Done"),
	}
	tasksList.SetItems(items)

	restoreCursorSelection(&tasksList, items, "Done", "gone-card")

	selected, ok := tasksList.SelectedItem().(taskListItem)
	if !ok || selected.description != "Done" {
		t.Fatalf("expected Done's row selected, got %#v", tasksList.SelectedItem())
	}
}

// TestRestoreCursorSelectionFallsBackToFirstItem reproduces first-ever-open
// (nothing cached yet) and the case where both the remembered list and card
// are gone (e.g. the list was deleted): the cursor should land on whatever
// is first overall rather than an unset/undefined selection.
func TestRestoreCursorSelectionFallsBackToFirstItem(t *testing.T) {
	tasksList := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	items := []list.Item{
		taskListItem{id: "card1", description: "Backlog"},
		taskListItem{id: "card2", description: "Done"},
	}
	tasksList.SetItems(items)

	restoreCursorSelection(&tasksList, items, "", "")

	if tasksList.Index() != 0 {
		t.Fatalf("expected index 0 selected, got %d", tasksList.Index())
	}
}

// TestGetListPositionHasNoNameBasedGuessing reproduces the app being generic
// about list names: before this, an unrecognized board order fell back to a
// hardcoded map of common English Kanban names ("doing", "done", ...), so a
// custom-named list (e.g. "Zeta") sorted after a conventionally-named one
// even though neither's real position was known yet. Both must now resolve
// to the same fallback position — no name is treated as more "special" than
// another.
func TestGetListPositionHasNoNameBasedGuessing(t *testing.T) {
	empty := map[string]int{}
	conventional := getListPosition("doing", empty)
	custom := getListPosition("zeta", empty)

	if conventional != custom {
		t.Fatalf("expected equal fallback positions for unknown lists regardless of name, got doing=%d zeta=%d", conventional, custom)
	}
}

// TestStartTimerKeepsCursorOnPinnedCard reproduces the bug where starting a
// timer on a card that wasn't already at the front of its list's block moved
// it there (pinActiveCard) without updating the cursor to follow. Since
// PushScreen stores this exact model — cursor and all — popping back from
// the timer screen surfaced whatever card slid into the old index instead of
// the one actually being timed.
func TestStartTimerMarksCardInPlaceWithoutReordering(t *testing.T) {
	// enterCardMessage writes active_timer_card_id/active_timer_board_id
	// through the real config package — without this isolation, running
	// this test writes garbage ("card2") into the developer's actual
	// ~/.fora database, corrupting whatever card their real active-timer
	// marker was pointing at.
	withTempHome(t, func() {
		m := NewTaskScreen()
		m.width = 100
		m.height = 40
		m.boardListOrder = []string{"Doing"}
		m.tasksList.SetItems([]list.Item{
			taskListItem{id: "card1", title: "Task 1", description: "Doing"},
			taskListItem{id: "card2", title: "Task 2", description: "Doing"},
		})
		m.tasksList.Select(1) // card2, not at the front of its block

		// PushScreen switches to the timer screen, so Update()'s own return
		// value is that timer screen, not this one. Pop straight back to
		// retrieve the taskScreenModel exactly as it was stored on the nav
		// stack, which is what the user actually sees on returning from the
		// timer screen.
		_, _ = m.Update(enterCardMessage{itemID: "card2", itemTitle: "Task 2"})
		popped, _ := tui.RootScreen.PopScreen()
		m, ok := popped.(taskScreenModel)
		if !ok {
			t.Fatalf("expected taskScreenModel back on the nav stack, got %#v", popped)
		}

		// Item order must be untouched — the active-timer card is marked where
		// it already sits, not moved to the front of its list.
		wantOrder := []string{"card1", "card2"}
		for i, id := range wantOrder {
			ti, ok := m.tasksList.Items()[i].(taskListItem)
			if !ok || ti.id != id {
				t.Fatalf("expected order %v unchanged, got %#v", wantOrder, m.tasksList.Items())
			}
		}
		if m.activeTimerCardID != "card2" {
			t.Fatalf("expected activeTimerCardID to be card2, got %q", m.activeTimerCardID)
		}

		// The rendered row for card2 (not card1) carries the timer marker.
		lines := strings.Split(m.View(), "\n")
		var card1Line, card2Line string
		for _, l := range lines {
			if strings.Contains(l, "Task 1") {
				card1Line = l
			}
			if strings.Contains(l, "Task 2") {
				card2Line = l
			}
		}
		if strings.Contains(card1Line, "⏱") {
			t.Fatalf("did not expect the timer marker on card1's row: %q", card1Line)
		}
		if !strings.Contains(card2Line, "⏱") {
			t.Fatalf("expected the timer marker on card2's row: %q", card2Line)
		}
	})
}

// TestEnterCardStartsCountingImmediately locks in that pressing space on a
// card begins the countdown right away, rather than landing on the timer
// screen paused and waiting for a second space press there.
func TestEnterCardStartsCountingImmediately(t *testing.T) {
	withTempHome(t, func() {
		m := NewTaskScreen()
		m.boardListOrder = []string{"Doing"}
		m.tasksList.SetItems([]list.Item{
			taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		})

		_, _ = m.Update(enterCardMessage{itemID: "card1", itemTitle: "Task 1"})

		if got := session.Default.Snapshot(); got.Paused {
			t.Fatal("expected the session to be running (not paused) after entering the card")
		}
	})
}

// TestSelectionSurvivesFetchAfterReturningFromTimer reproduces the cursor
// highlight (and detail-pane preview) vanishing a moment after returning
// from the timer screen — once the live re-fetch that Init() always
// dispatches resolves. It exercises the exact same sequence a real session
// does: select a card, start its timer (pushing this screen onto the nav
// stack), pop back, then feed in the fetchTrelloCardsMessage that Init()'s
// own fetchTrelloCards() Cmd produces.
func TestSelectionSurvivesFetchAfterReturningFromTimer(t *testing.T) {
	withTempHome(t, func() {
		m := NewTaskScreen()
		m.width = 100
		m.height = 40
		m.boardListOrder = []string{"To Do", "Doing", "Done", "Notes"}
		m.initialFocusApplied = true

		cards := []*trello.Card{
			{ID: "doing1", Name: "Doing Task 1", List: &trello.List{Name: "Doing"}},
			{ID: "done1", Name: "Done Task 1", List: &trello.List{Name: "Done"}},
			{ID: "done2", Name: "Done Task 2", List: &trello.List{Name: "Done"}},
			{ID: "done3", Name: "Done Task 3", List: &trello.List{Name: "Done"}},
			{ID: "done4", Name: "Done Task 4", List: &trello.List{Name: "Done"}},
			{ID: "done5", Name: "Done Task 5", List: &trello.List{Name: "Done"}},
		}
		lists := []*trello.List{{Name: "To Do"}, {Name: "Doing"}, {Name: "Done"}, {Name: "Notes"}}

		initialItems := cardsToItems(cards, m.boardListOrder)
		m.tasksList.SetItems(initialItems)
		if !selectItemByID(&m.tasksList, initialItems, "done1") {
			t.Fatalf("setup: expected to find done1 in initial items")
		}

		_, _ = m.Update(enterCardMessage{itemID: "done1", itemTitle: "Done Task 1"})
		popped, _ := tui.RootScreen.PopScreen()
		m, ok := popped.(taskScreenModel)
		if !ok {
			t.Fatalf("expected taskScreenModel back on the nav stack, got %#v", popped)
		}

		// The re-fetch every Init() dispatches, as happens on returning to
		// this screen from the timer screen. Same cards/lists come back —
		// nothing on the board actually changed.
		updated, cmd := m.Update(fetchTrelloCardsMessage{
			gen:   m.requestGen,
			cards: cards,
			lists: lists,
		})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)

		selected, ok := m.tasksList.SelectedItem().(taskListItem)
		if !ok || selected.id != "done1" {
			t.Fatalf("expected selection to stay on done1 after the re-fetch, got %#v (Index=%d, len(VisibleItems)=%d)",
				m.tasksList.SelectedItem(), m.tasksList.Index(), len(m.tasksList.VisibleItems()))
		}

		lines := strings.Split(m.View(), "\n")
		var done1Line string
		for _, l := range lines {
			if strings.Contains(l, "Done Task 1") {
				done1Line = l
			}
		}
		if !strings.Contains(done1Line, "▌") {
			t.Fatalf("expected done1's row to still carry the selection marker, got %q", done1Line)
		}
	})
}

// TestFetchFallsBackWhenSelectedCardIsGone reproduces the cursor highlight
// vanishing entirely — no row anywhere carries the selection marker — when
// a live re-fetch's response no longer contains the previously-selected
// card (e.g. it was moved or archived from another client while this
// screen sat idle on the timer screen). The old code called bare
// selectItemByID for this case, which does nothing when the ID isn't
// found, leaving the list's internal cursor/page bookkeeping pointed at
// whatever numeric index it was at before SetItems() replaced the items —
// no longer guaranteed to land on anything. Falling back to
// restoreCursorSelection (list, then first-overall) keeps the cursor valid
// and visible.
func TestFetchFallsBackWhenSelectedCardIsGone(t *testing.T) {
	withTempHome(t, func() {
		m := NewTaskScreen()
		m.width = 100
		m.height = 40
		// A real, generously-sized terminal (as opposed to this test's
		// default zero-size list) is what actually triggers the bug: with
		// everything fitting on a single page, bubbles' list.Model tracks
		// the cursor as a flat "page 0, cursor N" pair that SetItems()'s
		// own pagination recompute does nothing to clamp back into range
		// when N itself is now out of bounds (its page-clamp only helps
		// when the page number itself needs to change).
		m.tasksList.SetSize(m.width, m.height)
		m.boardListOrder = []string{"Doing"}
		m.initialFocusApplied = true

		// 6 cards, cursor on the last one (index 5). Bare selectItemByID
		// leaves the cursor's numeric index untouched when it can't find
		// the ID, so the reproduction needs the post-fetch item count to
		// shrink past that index for the bug (a fully out-of-range,
		// entirely invisible cursor) to show up — landing on a different
		// but still in-bounds card wouldn't reproduce "the marker vanishes
		// entirely" the way it was reported.
		initialCards := []*trello.Card{
			{ID: "card0", Name: "Card 0", List: &trello.List{Name: "Doing"}},
			{ID: "card1", Name: "Card 1", List: &trello.List{Name: "Doing"}},
			{ID: "card2", Name: "Card 2", List: &trello.List{Name: "Doing"}},
			{ID: "card3", Name: "Card 3", List: &trello.List{Name: "Doing"}},
			{ID: "card4", Name: "Card 4", List: &trello.List{Name: "Doing"}},
			{ID: "card5", Name: "Card 5", List: &trello.List{Name: "Doing"}},
		}
		initialItems := cardsToItems(initialCards, m.boardListOrder)
		m.tasksList.SetItems(initialItems)
		if !selectItemByID(&m.tasksList, initialItems, "card5") {
			t.Fatalf("setup: expected to find card5 in initial items")
		}

		// The re-fetch that lands after returning from the timer screen —
		// card5 (and everything else except card0) is gone, moved or
		// archived from elsewhere while this screen sat idle.
		updated, cmd := m.Update(fetchTrelloCardsMessage{
			gen: m.requestGen,
			cards: []*trello.Card{
				{ID: "card0", Name: "Card 0", List: &trello.List{Name: "Doing"}},
			},
			lists: []*trello.List{{Name: "Doing"}},
		})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)

		if !strings.Contains(m.View(), "▌ ") {
			t.Fatalf("expected some row to still carry the selection marker after card5 disappeared, got:\n%s", m.View())
		}
	})
}

// TestViewHidesPreviewForEmptyListPlaceholder reproduces showing a detail
// preview of the "+ add a card" placeholder itself (as if it were a real
// card) when the cursor rests on an empty list in the wide/split layout.
func TestViewHidesPreviewForEmptyListPlaceholder(t *testing.T) {
	m := NewTaskScreen()
	m.width = 100
	m.height = 40
	m.boardListOrder = []string{"Doing", "Done"}
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
		emptyListPlaceholder("Done"),
	})
	m.tasksList.Select(1) // the Done placeholder

	out := m.View()

	if strings.Contains(out, "+ add a card") == false {
		t.Fatalf("expected the placeholder row itself to still render, got: %s", out)
	}
	// The placeholder's own label must not additionally appear rendered as
	// bold detail-pane title text (buildDetailLines' first line style).
	if strings.Count(out, "add a card") > 1 {
		t.Fatalf("expected the placeholder label to appear only once (the list row), not also previewed in the detail pane: %s", out)
	}
}

// TestKeyBarStaysPinnedToBottomWhenListIsShort reproduces the bug where the
// key bar floated up directly below a short (e.g. filtered-down) list
// instead of staying pinned to the bottom of the terminal, in both the
// single-column and split-pane (showDetail) layouts.
func TestKeyBarStaysPinnedToBottomWhenListIsShort(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
	}{
		{"single-column", 60},
		{"split-pane", 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewTaskScreen()
			m.width = tc.width
			m.height = 40
			m.boardListOrder = []string{"Doing"}
			m.tasksList.SetItems([]list.Item{
				taskListItem{id: "card1", title: "Task 1", description: "Doing"},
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
		})
	}
}

// TestFilterPreservesBoardOrder reproduces the bug where applying a search
// filter and then moving the cursor showed cards sorted by fuzzy match
// score (bubbles' default filter) instead of the board/list order View()
// otherwise renders them in. The list must match without re-sorting, so
// View()'s grouping still buckets filtered cards in their original,
// board-sorted relative order.
func TestFilterPreservesBoardOrder(t *testing.T) {
	m := NewTaskScreen()

	// A fuzzy-score sort (bubbles' default) would rank these differently
	// from their original index order — "xerox" appears earlier in targets
	// 1 and 2 than in target 0, so a relevance sort would surface them
	// first. SubstringFilter must keep them in original index order instead.
	targets := []string{"xyz banana", "abc xerox", "xerox apple"}
	ranks := m.tasksList.Filter("x", targets)

	if len(ranks) != len(targets) {
		t.Fatalf("expected all %d targets to match, got %d: %#v", len(targets), len(ranks), ranks)
	}
	for i, r := range ranks {
		if r.Index != i {
			t.Fatalf("expected filtered results in original order [0,1,2], got index %d at position %d (full: %#v)", r.Index, i, ranks)
		}
	}
}

// TestFilterMatchesOnlyLiteralSubstring reproduces filtering on "widget"
// surfacing titles that don't actually contain that word at all — e.g. "raw
// idea generating extra tools" fuzzy-matches "widget" because its letters
// (w, i, d, g, e, t) each appear somewhere in that sentence in order, just
// scattered across unrelated words ("ra-w", "-i-dea", "i-d-ea", "-g-
// enerating", "g-e-nerating", "genera-t-ing"). SubstringFilter must require
// the literal, contiguous (case-insensitive) substring.
func TestFilterMatchesOnlyLiteralSubstring(t *testing.T) {
	m := NewTaskScreen()

	targets := []string{
		"Widget Setup Guide",
		"raw idea generating extra tools",
		"Configure Widget",
	}
	ranks := m.tasksList.Filter("widget", targets)

	if len(ranks) != 2 {
		t.Fatalf("expected only the 2 titles literally containing \"widget\" to match, got %d: %#v", len(ranks), ranks)
	}
	for _, r := range ranks {
		if r.Index == 1 {
			t.Fatalf("did not expect the unrelated fuzzy-only title (no literal \"widget\" substring) to match: %#v", ranks)
		}
	}
}

// TestTypingWhileFilteringUpdatesFilterInput is a diagnostic for a reported
// bug where the 'e' key specifically appeared not to type into an active
// filter. 'e' also happens to be the renameTask shortcut, so this checks
// whether the FilterState()==Filtering guard actually keeps every
// alphabetic key — 'e' included — routed to the filter input instead of
// being intercepted as a shortcut.
func TestTypingWhileFilteringUpdatesFilterInput(t *testing.T) {
	m := NewTaskScreen()
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
	})

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = updated.(taskScreenModel)
	if cmd != nil {
		if msg := cmd(); msg != nil {
			u2, _ := m.Update(msg)
			m = u2.(taskScreenModel)
		}
	}
	if m.tasksList.FilterState() != list.Filtering {
		t.Fatalf("expected Filtering state after '/', got %v", m.tasksList.FilterState())
	}

	for _, r := range "le" {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = updated.(taskScreenModel)
	}

	if got := m.tasksList.FilterInput.Value(); got != "le" {
		t.Fatalf("expected filter input %q, got %q (state=%v)", "le", got, m.tasksList.FilterState())
	}
}

// drainCmd feeds a Cmd's resulting list.FilterMatchesMsg back into Update
// (recursing through tea.BatchMsg to find it), so the list's own async
// filterItems Cmd — fired while typing a filter query — actually lands
// before a test inspects VisibleItems(). Other message types (e.g. the
// filter input's cursor-blink Cmd) are deliberately ignored rather than
// followed, since blink perpetually reschedules itself and would recurse
// forever.
func drainCmd(m taskScreenModel, cmd tea.Cmd) taskScreenModel {
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch mm := msg.(type) {
	case tea.BatchMsg:
		for _, c := range mm {
			m = drainCmd(m, c)
		}
	case list.FilterMatchesMsg:
		updated, _ := m.Update(mm)
		m = updated.(taskScreenModel)
	}
	return m
}

// TestStartTimerPreservesAppliedFilter locks in that filtering the cards
// list, applying the filter (Enter), then starting a timer on a filtered
// result and returning from the timer screen keeps the filter applied —
// e.g. so a user working through several filtered cards one at a time
// doesn't have to retype the same search after each timer.
func TestStartTimerPreservesAppliedFilter(t *testing.T) {
	// enterCardMessage writes real config (active_timer_card_id etc.) —
	// see the isolation note on TestStartTimerMarksCardInPlaceWithoutReordering.
	withTempHome(t, func() {
		m := NewTaskScreen()
		m.width = 100
		m.height = 40
		m.boardListOrder = []string{"Doing", "Done"}
		m.tasksList.SetItems([]list.Item{
			taskListItem{id: "card1", title: "Task 1", description: "Doing"},
			taskListItem{id: "card2", title: "Task 2", description: "Done"},
		})

		updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)

		for _, r := range "Task 2" {
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			m = updated.(taskScreenModel)
			m = drainCmd(m, cmd)
		}

		updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)
		if m.tasksList.FilterState() != list.FilterApplied {
			t.Fatalf("expected FilterApplied after enter, got %v", m.tasksList.FilterState())
		}
		if len(m.tasksList.VisibleItems()) != 1 {
			t.Fatalf("expected filter to narrow to 1 item, got %d", len(m.tasksList.VisibleItems()))
		}

		_, _ = m.Update(enterCardMessage{itemID: "card2", itemTitle: "Task 2"})
		popped, _ := tui.RootScreen.PopScreen()
		m, ok := popped.(taskScreenModel)
		if !ok {
			t.Fatalf("expected taskScreenModel back on the nav stack, got %#v", popped)
		}

		if m.tasksList.FilterState() != list.FilterApplied {
			t.Fatalf("expected filter still applied after returning from the timer screen, got %v", m.tasksList.FilterState())
		}
		if len(m.tasksList.VisibleItems()) != 1 {
			t.Fatalf("expected filter to still narrow to 1 item, got %d: %#v", len(m.tasksList.VisibleItems()), m.tasksList.VisibleItems())
		}
	})
}

// withTempHome redirects HOME (and resets the shared db pool) for the
// duration of fn, so a test that drains a Cmd batch containing real cache
// writes (cache.CacheCards etc.) never touches the developer's actual
// ~/.fora database. Mirrors internal/config/config_test.go's helper.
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
	// These tests simulate a user already on a board with cards, so give the
	// fresh DB a current board — otherwise NewTaskScreen renders its
	// "no board selected" state and ignores input.
	if _, err := db.ExecuteQuery("INSERT INTO config (key, value) VALUES ('current_board_id', ?)", "test-board"); err != nil {
		t.Fatalf("seed current_board_id: %v", err)
	}
	fn()
}

// TestNoBoardSelectedShowsPickerPrompt reproduces landing on the cards screen
// with no current board for the active mode (fresh install, or just toggled
// local mode without picking a local board): render the "pick a board" state
// and ignore card input, rather than a blank list or an endless spinner.
func TestNoBoardSelectedShowsPickerPrompt(t *testing.T) {
	oldHome := os.Getenv("HOME")
	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)
	defer func() { os.Setenv("HOME", oldHome); db.ResetPool() }()
	os.MkdirAll(tmpDir+"/.fora", 0755)
	db.ResetPool()
	if err := db.CreateTablesIfNotExist(); err != nil {
		t.Fatalf("CreateTablesIfNotExist: %v", err)
	}
	// Deliberately no current_board_id row.

	m := NewTaskScreen()
	if !m.noBoardSelected {
		t.Fatal("expected noBoardSelected when config has no current board")
	}

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(taskScreenModel)

	v := m.View()
	if !strings.Contains(v, "No board selected") {
		t.Fatalf("expected the pick-a-board prompt, got:\n%s", v)
	}

	// Card keys do nothing in this state; back still works.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(taskScreenModel)
	if m.isAddingTask {
		t.Fatal("'n' should be inert on the no-board screen")
	}
}

// TestFetchWithAppliedFilterRepopulatesFilteredItems reproduces returning
// from the timer screen (or any other pushed screen) with a filter still
// applied showing every list as if it had no cards at all. Returning
// triggers taskScreenModel's Init(), which always re-fetches cards and
// swaps them in via tasksList.SetItems() — SetItems() clears the list's
// internal filtered-items cache immediately and returns a Cmd that must be
// run to recompute which of the new items match the still-applied filter
// text. The fetchTrelloCardsMessage handler used to discard that Cmd, so
// filteredItems stayed empty until the user edited the filter again, and
// VisibleItems() (what View() renders from) returned nothing for every
// group in the meantime.
func TestFetchWithAppliedFilterRepopulatesFilteredItems(t *testing.T) {
	withTempHome(t, func() {
		m := NewTaskScreen()
		m.boardListOrder = []string{"Doing", "Done"}
		m.initialFocusApplied = true
		m.tasksList.SetItems([]list.Item{
			taskListItem{id: "card1", title: "Task 1", description: "Doing"},
			taskListItem{id: "card2", title: "Task 2", description: "Done"},
		})

		updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)
		for _, r := range "Task 2" {
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			m = updated.(taskScreenModel)
			m = drainCmd(m, cmd)
		}
		updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)
		if m.tasksList.FilterState() != list.FilterApplied {
			t.Fatalf("expected FilterApplied after enter, got %v", m.tasksList.FilterState())
		}

		// The re-fetch every Init() dispatches, as happens on returning to
		// this screen from the timer screen.
		updatedModel, cmd := m.Update(fetchTrelloCardsMessage{
			gen: m.requestGen,
			cards: []*trello.Card{
				{ID: "card1", Name: "Task 1", List: &trello.List{Name: "Doing"}},
				{ID: "card2", Name: "Task 2", List: &trello.List{Name: "Done"}},
			},
			lists: []*trello.List{{Name: "Doing"}, {Name: "Done"}},
		})
		m = updatedModel.(taskScreenModel)
		m = drainCmd(m, cmd)

		if len(m.tasksList.VisibleItems()) != 1 {
			t.Fatalf("expected the filter to still match card2 after the re-fetch, got %d visible items: %#v", len(m.tasksList.VisibleItems()), m.tasksList.VisibleItems())
		}
	})
}

// TestFetchWithAppliedFilterKeepsCorrectSelection reproduces the cursor
// marker vanishing (or landing on the wrong row) after returning from the
// timer screen with a filter still applied, even when nothing on the board
// actually changed. selectItemByID/restoreCursorSelection compute the
// card's index within the freshly-fetched, UNFILTERED items slice (which
// includes empty-list placeholders — cardsToItems always inserts one per
// empty board list), then call tasksList.Select(i) — but Select()'s i is
// only meaningful as an index into VisibleItems(), and placeholders never
// match a filter (taskListItem.FilterValue() returns "" for them), so
// VisibleItems() while filtered excludes them. Any placeholder ahead of
// the target card in board order shifts its real filtered position behind
// where Select(i) actually points, landing the cursor on the wrong row or,
// once i runs past the (shorter) filtered list, on no row at all.
func TestFetchWithAppliedFilterKeepsCorrectSelection(t *testing.T) {
	withTempHome(t, func() {
		m := NewTaskScreen()
		m.width = 100
		m.height = 40
		m.tasksList.SetSize(m.width, m.height)
		// "To Do" has no cards, so cardsToItems inserts a placeholder for
		// it ahead of "Doing"/"Done" in board order — the placeholder that
		// desyncs the full-items index from the filtered-items index.
		m.boardListOrder = []string{"To Do", "Doing", "Done"}
		m.initialFocusApplied = true

		cards := []*trello.Card{
			{ID: "card1", Name: "Task 1", List: &trello.List{Name: "Doing"}},
			{ID: "card2", Name: "Task 2", List: &trello.List{Name: "Done"}},
		}
		lists := []*trello.List{{Name: "To Do"}, {Name: "Doing"}, {Name: "Done"}}

		initialItems := cardsToItems(cards, m.boardListOrder)
		m.tasksList.SetItems(initialItems)
		if !selectItemByID(&m.tasksList, initialItems, "card2") {
			t.Fatalf("setup: expected to find card2 in initial items")
		}

		// Filter down to "Task 2" and apply it (Enter), as if searching
		// for this card before starting its timer.
		updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)
		for _, r := range "Task 2" {
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			m = updated.(taskScreenModel)
			m = drainCmd(m, cmd)
		}
		updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = updated.(taskScreenModel)
		m = drainCmd(m, cmd)
		if m.tasksList.FilterState() != list.FilterApplied {
			t.Fatalf("expected FilterApplied after enter, got %v", m.tasksList.FilterState())
		}

		_, _ = m.Update(enterCardMessage{itemID: "card2", itemTitle: "Task 2"})
		popped, _ := tui.RootScreen.PopScreen()
		m, ok := popped.(taskScreenModel)
		if !ok {
			t.Fatalf("expected taskScreenModel back on the nav stack, got %#v", popped)
		}

		// The re-fetch every Init() dispatches on returning — same cards,
		// nothing on the board actually changed.
		updatedModel, cmd := m.Update(fetchTrelloCardsMessage{
			gen:   m.requestGen,
			cards: cards,
			lists: lists,
		})
		m = updatedModel.(taskScreenModel)

		// Checked before draining cmd at all: the re-filter must already be
		// resolved by the time this Update() call returns, not just
		// eventually once some further message is fed back in. Without
		// that, View() briefly renders every group as empty (0 cards) for
		// one real frame between this call returning and a later
		// list.FilterMatchesMsg landing.
		if len(m.tasksList.VisibleItems()) != 1 {
			t.Fatalf("expected the filter already resolved synchronously (no flash of an empty list), got %d visible items: %#v",
				len(m.tasksList.VisibleItems()), m.tasksList.VisibleItems())
		}

		m = drainCmd(m, cmd)

		selected, ok := m.tasksList.SelectedItem().(taskListItem)
		if !ok || selected.id != "card2" {
			t.Fatalf("expected selection to stay on card2 after the re-fetch, got %#v (Index=%d, len(VisibleItems)=%d)",
				m.tasksList.SelectedItem(), m.tasksList.Index(), len(m.tasksList.VisibleItems()))
		}
		if !strings.Contains(m.View(), "▌ ") {
			t.Fatalf("expected some row to still carry the selection marker, got:\n%s", m.View())
		}
	})
}

// TestTruncateOSC8SafeFallsBackForPlainANSI verifies output identical to
// truncate.String for input with no OSC 8 sequence — every pre-existing
// truncate.String call site's behavior must stay unchanged.
func TestTruncateOSC8SafeFallsBackForPlainANSI(t *testing.T) {
	s := "\x1b[38;5;9mHello, World!\x1b[0m"
	want := truncate.String(s, 5)
	got := truncateOSC8Safe(s, 5)
	if got != want {
		t.Fatalf("truncateOSC8Safe(%q, 5) = %q, want %q (truncate.String's own output)", s, got, want)
	}
}

// TestTruncateOSC8SafePreservesUnclosedLinkWhenCut reproduces the actual
// corruption bug: plain truncate.String misreads the first letter of
// "https" inside an OSC 8 URI as the escape sequence's terminator, then
// mangles everything after it. This verifies the hyperlink's open sequence
// survives byte-for-byte, the output is properly closed even though the cut
// landed mid-link, and the visible width respects the requested limit.
func TestTruncateOSC8SafePreservesUnclosedLinkWhenCut(t *testing.T) {
	url := "https://example.com/a-fairly-long-path"
	link := oscHyperlinkOpen(url) + url + oscHyperlinkClose + " trailing text past the cutoff"

	got := truncateOSC8Safe(link, 10)

	if !strings.Contains(got, oscHyperlinkOpen(url)) {
		t.Fatalf("truncateOSC8Safe corrupted the OSC 8 open sequence, got: %q", got)
	}
	if !strings.HasSuffix(got, oscHyperlinkClose) {
		t.Fatalf("expected the cut-off hyperlink to be explicitly closed so the terminal doesn't stay in link mode, got: %q", got)
	}
	if w := lipgloss.Width(got); w > 10 {
		t.Fatalf("expected visible width <= 10, got %d: %q", w, got)
	}
}

// TestTruncateOSC8SafeHandlesIDTaggedOpen verifies the id-tagged open form
// (oscHyperlinkOpenWithID) gets the same careful treatment as a plain open —
// it must not be mistaken for something without an OSC 8 sequence (which
// would fall back to the unsafe truncate.String) and a cut mid-link must
// still be explicitly closed.
func TestTruncateOSC8SafeHandlesIDTaggedOpen(t *testing.T) {
	url := "https://example.com/a-fairly-long-path"
	link := oscHyperlinkOpenWithID(url, "fora-hl-1") + url + oscHyperlinkClose + " trailing text past the cutoff"

	got := truncateOSC8Safe(link, 10)

	if !strings.Contains(got, oscHyperlinkOpenWithID(url, "fora-hl-1")) {
		t.Fatalf("truncateOSC8Safe corrupted the id-tagged OSC 8 open sequence, got: %q", got)
	}
	if !strings.HasSuffix(got, oscHyperlinkClose) {
		t.Fatalf("expected the cut-off hyperlink to be explicitly closed, got: %q", got)
	}
	if w := lipgloss.Width(got); w > 10 {
		t.Fatalf("expected visible width <= 10, got %d: %q", w, got)
	}
}

// TestTruncateOSC8SafeClosesDanglingSGROnCut verifies the pre-existing
// SGR-reset behavior (matching truncate.String's own ResetAnsi) survives
// alongside the new OSC 8 handling, for a row that mixes both.
func TestTruncateOSC8SafeClosesDanglingSGROnCut(t *testing.T) {
	url := "https://example.com/path"
	s := "\x1b[38;5;9m" + oscHyperlinkOpen(url) + url + oscHyperlinkClose + " more colored text\x1b[0m"

	got := truncateOSC8Safe(s, 10)

	if !strings.HasSuffix(got, "\x1b[0m") {
		t.Fatalf("expected a trailing SGR reset after cutting off mid-color, got: %q", got)
	}
}

// TestHelpOverlayToggles locks in that "?" opens the full keymap overlay and
// any key closes it — the cards footer bar only lists the core card actions,
// so the overlay is the one place the rest of the keys are discoverable.
func TestHelpOverlayToggles(t *testing.T) {
	withTempHome(t, func() {
		m := NewTaskScreen()
		updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m = updated.(taskScreenModel)

		// Footer bar stays short: the trimmed-out actions are not hinted there.
		bar := strings.Split(m.View(), "\n")
		joined := strings.Join(bar, "\n")
		for _, gone := range []string{"archived", "rename", "reset", "skip"} {
			if strings.Contains(joined, gone) {
				t.Fatalf("expected %q trimmed from the cards footer bar, got:\n%s", gone, joined)
			}
		}

		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		m = updated.(taskScreenModel)
		if !m.showHelp {
			t.Fatal("expected showHelp after pressing ?")
		}
		v := m.View()
		for _, want := range []string{"view archived", "edit title", "filter cards", "close"} {
			if !strings.Contains(v, want) {
				t.Fatalf("expected help overlay to list %q, got:\n%s", want, v)
			}
		}

		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		m = updated.(taskScreenModel)
		if m.showHelp {
			t.Fatal("expected any key to close the help overlay")
		}
	})
}

func assertCard1List(t *testing.T, m taskScreenModel, want string) {
	t.Helper()
	for _, li := range m.tasksList.Items() {
		if ti, ok := li.(taskListItem); ok && ti.id == "card1" {
			if ti.description != want {
				t.Fatalf("expected card1 to be in %q, got %q", want, ti.description)
			}
			return
		}
	}
	t.Fatalf("card1 not found in items: %#v", m.tasksList.Items())
}

// TestInlineInputScrollsToKeepTypedTextVisible verifies a new-card title
// longer than the list column scrolls horizontally so the end being typed
// stays on screen, instead of running past the column and getting clipped.
func TestInlineInputScrollsToKeepTypedTextVisible(t *testing.T) {
	m := NewTaskScreen()
	m.boardListOrder = []string{"Doing"}
	m.tasksList.SetItems([]list.Item{
		taskListItem{id: "card1", title: "Task 1", description: "Doing"},
	})
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = sized.(taskScreenModel)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = updated.(taskScreenModel)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("a", 80) + "TAIL")})
	m = updated.(taskScreenModel)

	if !strings.Contains(m.View(), "TAIL") {
		t.Fatalf("expected the end of the typed title to be visible, got:\n%s", m.View())
	}
}
