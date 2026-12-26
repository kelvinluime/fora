package archived

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/reflow/truncate"

	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/styles"
)

type archivedCardItem struct {
	id         string
	title      string
	listName   string // list the card was in before being archived
	archivedAt *time.Time
}

func (i archivedCardItem) Title() string       { return i.title }
func (i archivedCardItem) Description() string { return i.listName }
func (i archivedCardItem) FilterValue() string { return i.title }

// removeItemByID returns items with the card matching id removed.
func removeItemByID(items []list.Item, id string) []list.Item {
	result := make([]list.Item, 0, len(items))
	for _, item := range items {
		if ai, ok := item.(archivedCardItem); ok && ai.id == id {
			continue
		}
		result = append(result, item)
	}
	return result
}

func cardsToItems(cards []*trello.Card) []list.Item {
	items := make([]list.Item, 0, len(cards))
	for _, c := range cards {
		listName := ""
		if c.List != nil {
			listName = c.List.Name
		}
		items = append(items, archivedCardItem{
			id:         c.ID,
			title:      c.Name,
			listName:   listName,
			archivedAt: c.DateLastActivity,
		})
	}
	// Most-recently-archived first, so revealing a prefix of this slice
	// (see revealedCount) always reveals the newest cards first, matching
	// Trello's own archived-items panel.
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i].(archivedCardItem), items[j].(archivedCardItem)
		if a.archivedAt == nil {
			return false
		}
		if b.archivedAt == nil {
			return true
		}
		return a.archivedAt.After(*b.archivedAt)
	})
	return items
}

// archiveBucket returns which recency group an item belongs to, matching
// Trello's own archived-items grouping.
func archiveBucket(archivedAt *time.Time, now time.Time) string {
	if archivedAt == nil {
		return "Older"
	}
	days := now.Sub(*archivedAt).Hours() / 24
	switch {
	case days <= 7:
		return "Past 7 days"
	case days <= 14:
		return "Past 14 days"
	default:
		return "Older"
	}
}

var bucketOrder = []string{"Past 7 days", "Past 14 days", "Older"}

type archivedScreenModel struct {
	list              list.Model
	delegateKeys      *delegateKeyMap
	spinner           spinner.Model
	isFetching        bool
	hasCachedCards    bool
	currentBoardTitle string
	statusMsg         string
	statusMsgGen      int
	width             int
	height            int

	// allItems is the full, sorted (most-recent-first) set of archived
	// cards; m.list holds only a prefix of it (revealedCount items) so the
	// screen behaves like Trello's own archived panel — recent buckets up
	// front, older cards loaded in as the user scrolls toward the bottom —
	// rather than dumping potentially thousands of cards in at once.
	// While filtering, m.list holds all of allItems instead, so search
	// isn't limited to whatever's been revealed so far.
	allItems      []list.Item
	revealedCount int
	filterActive  bool
}

// loadMoreBatch is how many more cards get revealed each time the cursor
// nears the end of what's currently shown. loadMoreThreshold is how close
// to that end (in items) triggers it.
const loadMoreBatch = 100
const loadMoreThreshold = 5

// initialRevealCount returns how many of items (sorted most-recently-
// archived first) to reveal up front: every "Past 7 days" / "Past 14 days"
// card, plus enough "Older" ones to fill the screen — matching Trello's own
// archived panel, which reveals more only as you scroll toward the bottom.
func initialRevealCount(items []list.Item, avail int) int {
	now := time.Now()
	count := 0
	for _, it := range items {
		ai, ok := it.(archivedCardItem)
		if !ok {
			continue
		}
		if archiveBucket(ai.archivedAt, now) == "Older" && count >= avail {
			break
		}
		count++
	}
	return count
}

// clearArchivedStatusMsg clears the status banner after its display
// timeout, unless a newer message has since replaced it (guarded by
// generation number).
type clearArchivedStatusMsg struct{ gen int }

// setStatusMsg sets the status banner text and returns a command that
// clears it after a short delay.
func (m *archivedScreenModel) setStatusMsg(text string) tea.Cmd {
	m.statusMsgGen++
	gen := m.statusMsgGen
	m.statusMsg = text
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		return clearArchivedStatusMsg{gen: gen}
	})
}

// setAllItems installs a freshly-sorted full item set, revealing only an
// initial page up front (or everything, mid-filter).
func (m *archivedScreenModel) setAllItems(items []list.Item) tea.Cmd {
	m.allItems = items
	m.revealedCount = initialRevealCount(items, availHeight(m.height, false))
	if m.filterActive {
		return m.list.SetItems(items)
	}
	return m.list.SetItems(items[:m.revealedCount])
}

// revealMore extends the revealed prefix by another batch, called when the
// cursor nears the end of what's currently shown.
func (m *archivedScreenModel) revealMore() {
	next := m.revealedCount + loadMoreBatch
	if next > len(m.allItems) {
		next = len(m.allItems)
	}
	m.revealedCount = next
	m.list.SetItems(m.allItems[:m.revealedCount])
}

func NewArchivedScreen() archivedScreenModel {
	delegateKeys := newDelegateKeyMap()
	l := list.New(make([]list.Item, 0), newItemDelegate(), 0, 0)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.SetFilteringEnabled(true)
	l.Styles.FilterPrompt = styles.DMutedStyle
	l.Styles.FilterCursor = styles.DBrandStyle
	l.FilterInput.PromptStyle = styles.DMutedStyle
	l.FilterInput.TextStyle = styles.DTextStyle
	l.FilterInput.Cursor.Style = lipgloss.NewStyle().Foreground(styles.DsignBrand)
	// bubbles' default and unsorted filters both use fuzzy subsequence
	// matching, which (a) re-sorts by score, scrambling the recency order
	// View() otherwise renders archived cards in, and (b) can match titles
	// that don't actually contain the typed text at all (see
	// common.SubstringFilter). Match literal substrings, unsorted.
	l.Filter = common.SubstringFilter

	s := spinner.New(spinner.WithSpinner(spinner.Line))

	m := archivedScreenModel{
		list:         l,
		delegateKeys: delegateKeys,
		spinner:      s,
		isFetching:   true,
	}

	// Synchronous terminal size read (same syscall tea.WindowSize() uses
	// internally) so the screen lays out correctly on its very first render
	// instead of using a zero size for one frame until the async
	// WindowSizeMsg arrives. Read before the cache load below since the
	// initial reveal page size depends on the available height.
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		m.width = w
		m.height = h
		m.list.SetSize(w, availHeight(h, false))
	}

	// Synchronous local reads (SQLite, sub-millisecond) so the screen shows
	// real content — cached archived cards and the board title — on its
	// very first render instead of a blank frame while this same data would
	// otherwise load asynchronously.
	if title, err := cache.QueryCachedBoardTitleSync(); err == nil {
		m.currentBoardTitle = title
	}
	if currentBoardId, err := config.GetCurrentBoardId(); err == nil {
		if cards, err := cache.QueryCachedArchivedCardsSync(currentBoardId); err == nil && len(cards) > 0 {
			m.hasCachedCards = true
			m.setAllItems(cardsToItems(cards))
		}
	}

	return m
}

// availHeight is the space left for the item list after the header (2
// lines: title + thick rule), a thin rule (1), the status line (1), and the
// footer (thin rule + key bar, 2 lines) — 6 lines total. Undercounting this
// by even one overflows the terminal height on any board with enough
// archived cards to fill the screen, scrolling the header out of view.
func availHeight(height int, filtering bool) int {
	h := height - 6
	if filtering {
		h--
	}
	if h < 1 {
		h = 1
	}
	return h
}

func (m archivedScreenModel) Init() tea.Cmd {
	return tea.Batch(tea.WindowSize(), m.spinner.Tick, fetchArchivedCards())
}

func (m archivedScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetSize(msg.Width, availHeight(msg.Height, m.list.FilterState() == list.Filtering))
	case systray.SystrayMsg:
		if _, ok := msg.Data.(systray.QuitMessage); ok {
			return m, tea.Quit
		}
	case clearArchivedStatusMsg:
		if msg.gen == m.statusMsgGen {
			m.statusMsg = ""
		}
	case tea.KeyMsg:
		if m.list.FilterState() != list.Filtering {
			switch {
			case key.Matches(msg, m.delegateKeys.back):
				return tui.RootScreen.PopScreen()
			case key.Matches(msg, m.delegateKeys.restore):
				item, ok := m.list.SelectedItem().(archivedCardItem)
				if !ok {
					return m, nil
				}
				// Remove locally right away so it feels instant; the API
				// call runs in the background (the header spinner reflects
				// it syncing, same as the cards screen) and reverts via
				// refetch if it fails.
				m.allItems = removeItemByID(m.allItems, item.id)
				if m.revealedCount > len(m.allItems) {
					m.revealedCount = len(m.allItems)
				}
				visible := m.allItems[:m.revealedCount]
				if m.filterActive {
					visible = m.allItems
				}
				setCmd := m.list.SetItems(visible)
				m.isFetching = true
				return m, tea.Batch(setCmd, restoreCard(item.id, item.title))
			}
		}
	case spinner.TickMsg:
		// Always forward, regardless of isFetching, so the tick chain never
		// dies — View() only renders the spinner while isFetching is true,
		// but the chain must keep running so it's ready to render again the
		// next time isFetching flips back to true (e.g. on restore).
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case fetchArchivedCardsMessage:
		m.isFetching = false
		if msg.err != nil {
			if m.hasCachedCards {
				break
			}
			cmds = append(cmds, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error())))
			return m, tea.Batch(cmds...)
		}
		cmds = append(cmds, m.setAllItems(cardsToItems(msg.cards)))
		if currentBoardId, err := config.GetCurrentBoardId(); err == nil {
			cmds = append(cmds, cache.CacheArchivedCards(currentBoardId, msg.cards))
		}
	case restoreCardMessage:
		if msg.err != nil {
			// Revert: refetch so the card reappears if the restore failed.
			m.isFetching = true
			cmds = append(cmds, m.setStatusMsg(styles.ErrorStatusMessageStyle("Restore failed: "+msg.err.Error())))
			cmds = append(cmds, fetchArchivedCards())
			return m, tea.Batch(cmds...)
		}
		m.isFetching = false
		cmds = append(cmds, m.setStatusMsg(styles.StatusMessageStyle("Restored \""+msg.title+"\"")))
	}

	newList, cmd := m.list.Update(msg)
	m.list = newList
	cmds = append(cmds, cmd)

	// While filtering, search must see the full history, not just what's
	// been revealed so far — swap the whole set in and out around the
	// filter session. Otherwise, reveal more of the tail once the cursor
	// nears the end of what's currently shown, same as scrolling to the
	// bottom of Trello's own archived panel.
	filtering := m.list.FilterState() != list.Unfiltered
	switch {
	case filtering && !m.filterActive:
		m.filterActive = true
		cmds = append(cmds, m.list.SetItems(m.allItems))
	case !filtering && m.filterActive:
		m.filterActive = false
		cmds = append(cmds, m.list.SetItems(m.allItems[:m.revealedCount]))
	case !filtering && m.revealedCount < len(m.allItems) && m.list.Index() >= len(m.list.Items())-loadMoreThreshold:
		m.revealMore()
	}

	return m, tea.Batch(cmds...)
}

func (m archivedScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	height := m.height
	if height <= 0 {
		height = 24
	}

	if len(m.list.Items()) == 0 && m.isFetching {
		var sb strings.Builder
		sb.WriteString(common.Header("archived", "", width))
		sb.WriteString("\n\n")
		sb.WriteString(fmt.Sprintf(" %s Loading archived cards...\n", m.spinner.View()))
		return common.RenderFrame(sb.String(), width, height)
	}

	var sb strings.Builder
	spinnerSlot := "  "
	if m.isFetching {
		spinnerSlot = " " + m.spinner.View()
	}
	boardLabel := common.BoardCrumbFor(m.currentBoardTitle) + spinnerSlot
	rightHeader := boardLabel
	if timerStr := common.ActiveTimerStr(); timerStr != "" {
		rightHeader = timerStr + " " + boardLabel
	}
	sb.WriteString(common.Header("archived", rightHeader, width))
	sb.WriteString("\n")

	isFiltering := m.list.FilterState() == list.Filtering
	if isFiltering {
		sb.WriteString(" ")
		sb.WriteString(m.list.FilterInput.View())
		sb.WriteString("\n")
	}
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	sb.WriteString(" " + m.statusMsg + "\n")

	items := m.list.VisibleItems()
	selectedIdx := m.list.Index()
	avail := availHeight(height, isFiltering)

	// Group into recency buckets (Past 7 days / Past 14 days / Older),
	// matching Trello's own archived-items panel — and giving each bucket a
	// count, so it's obvious at a glance how much more is there beyond
	// what fits on screen.
	now := time.Now()
	groupMap := map[string][]struct {
		item archivedCardItem
		idx  int
	}{}
	for i, li := range items {
		ai, ok := li.(archivedCardItem)
		if !ok {
			continue
		}
		grp := archiveBucket(ai.archivedAt, now)
		groupMap[grp] = append(groupMap[grp], struct {
			item archivedCardItem
			idx  int
		}{ai, i})
	}

	var lines []string
	selectedDisplayLine := 0
	first := true
	for _, grp := range bucketOrder {
		grpItems := groupMap[grp]
		if len(grpItems) == 0 {
			continue
		}
		if !first {
			lines = append(lines, "")
		}
		first = false
		countStr := styles.DMutedStyle.Render(fmt.Sprintf("%d", len(grpItems)))
		lines = append(lines, " "+styles.DMutedStyle.Render(strings.ToUpper(grp))+" "+countStr)
		for _, entry := range grpItems {
			if entry.idx == selectedIdx {
				selectedDisplayLine = len(lines)
			}
			lines = append(lines, renderArchivedLine(entry.item, entry.idx == selectedIdx, width))
		}
	}
	if len(lines) == 0 {
		lines = append(lines, " "+styles.DMutedStyle.Render("No archived cards"))
	}

	scrollTop := 0
	if len(lines) > avail {
		scrollTop = selectedDisplayLine - avail/3
		if scrollTop < 0 {
			scrollTop = 0
		}
		maxScroll := len(lines) - avail
		if scrollTop > maxScroll {
			scrollTop = maxScroll
		}
	}
	visible := lines[scrollTop:]
	if len(visible) > avail {
		visible = visible[:avail]
	}
	for _, line := range visible {
		if lipgloss.Width(line) > width {
			line = truncate.String(line, uint(width))
		}
		sb.WriteString(line + "\n")
	}

	content := sb.String()
	contentLines := strings.Count(content, "\n")
	filler := height - contentLines - 2 // 2 = thinRule + keyBar
	if filler > 0 {
		sb.WriteString(strings.Repeat("\n", filler))
	}
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	sb.WriteString(common.KeyBar("r", "restore", "b", "back"))

	return common.RenderFrame(sb.String(), width, height)
}

func renderArchivedLine(item archivedCardItem, isSelected bool, width int) string {
	const prefixWidth = 3 // "   " or " ▌ "

	var suffix string
	if item.archivedAt != nil {
		suffix += " " + styles.DMutedStyle.Render(item.archivedAt.Local().Format("Jan 2"))
	}
	if item.listName != "" {
		suffix += " " + styles.DMutedStyle.Render("("+item.listName+")")
	}

	titleText := item.title
	maxTitle := width - prefixWidth - lipgloss.Width(suffix) - 1
	if maxTitle < 1 {
		maxTitle = 1
	}
	runes := []rune(titleText)
	if len(runes) > maxTitle {
		titleText = string(runes[:maxTitle-1]) + "…"
	}

	if isSelected {
		prefix := " " + styles.DBrandBold.Render("▌") + " "
		return prefix + styles.DTextBold.Render(titleText) + suffix
	}
	return "   " + styles.DMutedStyle.Render(titleText) + suffix
}
