package select_board

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/reflow/truncate"

	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/styles"
	"github.com/spf13/viper"
)

type SelectBoardScreenModel struct {
	boardsList             list.Model
	delegateKeys           *delegateKeyMap
	spinner                spinner.Model
	isFetchingTrelloBoards bool
	currentBoardTitle      string
	hasCachedBoards        bool
	isAddingBoard          bool
	boardInput             textinput.Model
	width                  int
	height                 int
	statusMsg              string
	statusMsgGen           int
	activeTimerBoardId     string // board with a running/paused timer, if any; marked in place like the cards screen does for the card itself
	showHelp               bool   // "?" toggles a full-screen keymap overlay; any key closes it
}

// clearBoardStatusMsg clears the status banner after its display timeout, unless a
// newer message has since replaced it (guarded by generation number).
type clearBoardStatusMsg struct{ gen int }

// setStatusMsg sets the status banner text and returns a command that clears it after
// a short delay. View() doesn't call list.Model's own View(), so bubbles' built-in
// NewStatusMessage/statusView mechanism is never rendered — this replaces it.
func (m *SelectBoardScreenModel) setStatusMsg(text string) tea.Cmd {
	m.statusMsgGen++
	gen := m.statusMsgGen
	m.statusMsg = text
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		return clearBoardStatusMsg{gen: gen}
	})
}

func NewSelectBoardScreen() SelectBoardScreenModel {
	var (
		delegateKeys       = newDelegateKeyMap()
		boardsListDelegate = newItemDelegate(delegateKeys)
		boardsList         = list.New(make([]list.Item, 0), boardsListDelegate, 0, 0)
		s                  = spinner.New(spinner.WithSpinner(spinner.Line))
		boardInput         = textinput.New()
	)

	boardsList.SetShowTitle(false)
	boardsList.SetShowHelp(false)
	boardsList.SetShowStatusBar(false)
	boardsList.Styles.PaginationStyle = boardsList.Styles.PaginationStyle.PaddingLeft(2)
	boardsList.Styles.FilterPrompt = styles.DMutedStyle
	boardsList.Styles.FilterCursor = styles.DBrandStyle
	boardsList.FilterInput.PromptStyle = styles.DMutedStyle
	boardsList.FilterInput.TextStyle = styles.DTextStyle
	boardsList.FilterInput.Cursor.Style = lipgloss.NewStyle().Foreground(styles.DsignBrand)
	boardsList.StatusMessageLifetime = 3 * time.Second
	// bubbles' default and unsorted filters both use fuzzy subsequence
	// matching, which (a) re-sorts by score, scrambling the starred/
	// workspace order View() otherwise renders boards in, and (b) can match
	// titles that don't actually contain the typed text at all (see
	// common.SubstringFilter). Match literal substrings, unsorted.
	boardsList.Filter = common.SubstringFilter

	boardInput.Prompt = "New board name: "

	m := SelectBoardScreenModel{
		boardsList:             boardsList,
		delegateKeys:           delegateKeys,
		spinner:                s,
		isFetchingTrelloBoards: true,
		currentBoardTitle:      "",
		boardInput:             boardInput,
	}

	// Synchronous local cache read (SQLite, sub-millisecond) so the screen
	// shows real content on its very first render instead of a blank frame
	// while this same data would otherwise load asynchronously.
	if title, err := cache.QueryCachedBoardTitleSync(); err == nil {
		m.currentBoardTitle = title
	}
	m.activeTimerBoardId = config.GetActiveTimerBoardId()
	localMode, _ := config.GetLocalMode()
	if !localMode {
		if boards, err := queryCachedBoardsSync(); err == nil && len(boards) > 0 {
			m.hasCachedBoards = true
			sorted := sortBoardsByWorkspace(boards, localMode)
			newItems := make([]list.Item, 0, len(sorted))
			for _, board := range sorted {
				newItems = append(newItems, boardsListItem{
					id:            board.ID,
					title:         board.Name,
					originalTitle: board.Name,
					workspace:     boardWorkspaceGroup(board.Organization.DisplayName, localMode),
					starred:       board.Starred,
				})
			}
			m.boardsList.SetItems(newItems)
		}
	}

	// Synchronous terminal size read (same syscall tea.WindowSize() uses
	// internally) so the screen lays out correctly on its very first render
	// instead of using a zero/default size for one frame until the async
	// WindowSizeMsg arrives — otherwise the cached content set above renders
	// into a near-zero viewport and looks truncated/garbled for that frame.
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		m.width = w
		m.height = h
		listHeight := h - 6 // header(2) + "\n"(1) + thinRule(1) + "\n"(1) + keyBar(1)
		if listHeight < 1 {
			listHeight = 1
		}
		m.boardsList.SetSize(w, listHeight)
	}

	return m
}

func (m SelectBoardScreenModel) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0)
	cmds = append(cmds, cache.QueryCachedBoardTitle())
	cmds = append(cmds, fetchTrelloBoards())
	cmds = append(cmds, m.spinner.Tick)
	cmds = append(cmds, tea.WindowSize())
	return tea.Batch(cmds...)
}

func (m SelectBoardScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		listHeight := msg.Height - 6 // header(2) + "\n"(1) + thinRule(1) + "\n"(1) + keyBar(1)
		if listHeight < 1 {
			listHeight = 1
		}
		m.boardsList.SetSize(msg.Width, listHeight)
	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		}

	case clearBoardStatusMsg:
		if msg.gen == m.statusMsgGen {
			m.statusMsg = ""
		}

	case session.TickMsg:
		// Global session advanced/changed — re-render the header timer.
		return m, nil

	case tea.KeyMsg:
		// Handle board name input
		if m.boardInput.Focused() {
			switch msg.Type {
			case tea.KeyEsc:
				m.isAddingBoard = false
				m.boardInput.Blur()
				return m, nil
			case tea.KeyCtrlC:
				return m, tea.Quit
			case tea.KeyEnter:
				m.isAddingBoard = false
				m.boardInput.Blur()
				if m.boardInput.Value() != "" {
					localMode, _ := config.GetLocalMode()
					if localMode {
						return m, createLocalBoardCmd(m.boardInput.Value())
					}
					return m, createTrelloBoardCmd(m.boardInput.Value())
				}
				return m, nil
			}
			var cmd tea.Cmd
			m.boardInput, cmd = m.boardInput.Update(msg)
			return m, cmd
		}

		// Help overlay swallows every key; any key closes it (ctrl+c still quits).
		if m.showHelp {
			if msg.Type == tea.KeyCtrlC {
				return m, tea.Quit
			}
			m.showHelp = false
			return m, nil
		}

		// Don't match any of the keys below if we're actively filtering.
		if m.boardsList.FilterState() == list.Filtering {
			break
		}

		switch {
		case msg.String() == "?":
			m.showHelp = true
			return m, nil
		case key.Matches(msg, m.delegateKeys.back):
			return tui.RootScreen.PopScreen()
		case msg.String() == "i":
			common.ToggleHide()
			return m, nil
		case key.Matches(msg, m.delegateKeys.refresh):
			m.isFetchingTrelloBoards = true
			return m, fetchTrelloBoards()
		case key.Matches(msg, m.delegateKeys.newBoard):
			if !m.isAddingBoard {
				m.isAddingBoard = true
				m.boardInput.SetValue("")
				return m, m.boardInput.Focus()
			}
		case key.Matches(msg, m.delegateKeys.archiveBoard):
			if selected, ok := m.boardsList.SelectedItem().(boardsListItem); ok {
				remaining := make([]list.Item, 0, len(m.boardsList.Items()))
				for _, item := range m.boardsList.Items() {
					if b, ok := item.(boardsListItem); !ok || b.ID() != selected.ID() {
						remaining = append(remaining, item)
					}
				}
				cmds = append(cmds, m.boardsList.SetItems(remaining))
				cmds = append(cmds, archiveBoardCmd(selected.ID()))
				return m, tea.Batch(cmds...)
			}
		case key.Matches(msg, m.delegateKeys.star):
			if selected, ok := m.boardsList.SelectedItem().(boardsListItem); ok {
				return m, starBoardCmd(selected.ID(), selected.OriginalTitle(), selected.starred)
			}
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case cache.QueryCachedBoardTitleMessage:
		if msg.Err == nil {
			m.currentBoardTitle = msg.Title
		}

		cmds = append(cmds, getCurrentBoardTitle())

	case cache.CacheBoardTitleMessage:
		if msg.Err != nil {
			return m, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

	case fetchTrelloBoardsMessage:
		m.isFetchingTrelloBoards = false

		if msg.err != nil {
			if m.hasCachedBoards {
				break
			}
			switch msg.err.(type) {
			case viper.ConfigFileNotFoundError:
				return m, m.setStatusMsg(styles.ErrorStatusMessageStyle("Please create a config file in: ~/.fora/credential"))
			default:
				if strings.HasPrefix(msg.err.Error(), "HTTP request failure on ") {
					statusCode := strings.Split(msg.err.Error(), "\n")[1]
					if strings.Contains(statusCode, "401") {
						return m, m.setStatusMsg(styles.ErrorStatusMessageStyle("Please check your Trello API key and token in ~/.fora/credential"))
					} else {
						return m, m.setStatusMsg(styles.ErrorStatusMessageStyle("Unable to fetch boards: " + statusCode))
					}
				}
				return m, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error()))
			}
		}

		localMode, _ := config.GetLocalMode()
		boards := sortBoardsByWorkspace(msg.boards, localMode)
		newItems := make([]list.Item, 0, len(boards))

		for _, board := range boards {
			newItems = append(newItems, boardsListItem{
				id:            board.ID,
				title:         board.Name,
				originalTitle: board.Name,
				workspace:     boardWorkspaceGroup(board.Organization.DisplayName, localMode),
				starred:       board.Starred,
			})
		}

		cmds = append(cmds, m.boardsList.SetItems(newItems))
		if !localMode {
			cmds = append(cmds, cacheBoards(msg.boards))
		}

	case insertCurrentBoardIdToConfigTableMessage:
		m.boardsList.StopSpinner()
		if msg.err != nil {
			return m, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.currentBoardTitle = msg.boardTitle
	case getCurrentBoardTitleMessage:
		if msg.err == nil {
			m.currentBoardTitle = msg.title
			cmds = append(cmds, cache.CacheBoardTitle(msg.title))
		}

	case cacheBoardsMessage:
		if msg.err != nil {
			return m, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.boardsList.StopSpinner()
	case createLocalBoardMessage:
		if msg.err != nil {
			return m, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}
		newItem := boardsListItem{
			id:            msg.board.ID,
			title:         msg.board.Name,
			originalTitle: msg.board.Name,
			workspace:     boardWorkspaceGroup("", true),
		}
		newItems, newIdx := insertBoardItem(m.boardsList.Items(), newItem)
		cmds = append(cmds, m.boardsList.SetItems(newItems))
		if newIdx >= 0 {
			m.boardsList.Select(newIdx)
		}
		return m, tea.Batch(append(cmds, m.setStatusMsg(styles.StatusMessageStyle("Board \""+msg.board.Name+"\" created")))...)

	case createTrelloBoardMessage:
		if msg.err != nil {
			return m, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}
		newItem := boardsListItem{
			id:            msg.board.ID,
			title:         msg.board.Name,
			originalTitle: msg.board.Name,
			workspace:     boardWorkspaceGroup(msg.board.Organization.DisplayName, false),
			starred:       msg.board.Starred,
		}
		newItems, newIdx := insertBoardItem(m.boardsList.Items(), newItem)
		cmds = append(cmds, m.boardsList.SetItems(newItems))
		if newIdx >= 0 {
			m.boardsList.Select(newIdx)
		}
		return m, tea.Batch(append(cmds, m.setStatusMsg(styles.StatusMessageStyle("Board \""+msg.board.Name+"\" created")))...)

	case archiveBoardMessage:
		if msg.err != nil {
			// Re-fetch to restore the list to a consistent state
			cmds = append(cmds, fetchTrelloBoards())
			return m, tea.Batch(append(cmds, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error())))...)
		}
		return m, m.setStatusMsg(styles.StatusMessageStyle("Board archived"))

	case starBoardMessage:
		if msg.err != nil {
			return m, m.setStatusMsg(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		newItems, newIdx := repositionBoardItem(m.boardsList.Items(), msg.boardID, func(bi boardsListItem) boardsListItem {
			bi.starred = msg.starred
			return bi
		})
		cmds = append(cmds, m.boardsList.SetItems(newItems))
		if newIdx >= 0 {
			m.boardsList.Select(newIdx)
		}

		action := "Starred"
		if !msg.starred {
			action = "Unstarred"
		}
		cmds = append(cmds, m.setStatusMsg(styles.StatusMessageStyle(action+" \""+msg.originalTitle+"\"")))
	}

	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	cmds = append(cmds, cmd)

	newBoardsListModel, cmd := m.boardsList.Update(msg)
	m.boardsList = newBoardsListModel
	cmds = append(cmds, cmd)

	return m, tea.Batch(cmds...)
}

func sortBoards(boards []*trello.Board) []*trello.Board {
	starredBoards := make([]*trello.Board, 0)
	otherBoards := make([]*trello.Board, 0)

	for _, board := range boards {
		if board.Starred {
			starredBoards = append(starredBoards, board)
		} else {
			otherBoards = append(otherBoards, board)
		}
	}

	return append(starredBoards, otherBoards...)
}

// sortBoardsByWorkspace sorts boards (starred first, via sortBoards) and then
// stable-sorts each partition by display group so boards in the same group are
// physically contiguous. View() groups boards for display regardless of their
// physical order, so without this, keyboard navigation (which moves by physical
// index) can jump into an unrelated group that only looks adjacent on screen.
func sortBoardsByWorkspace(boards []*trello.Board, localMode bool) []*trello.Board {
	sorted := sortBoards(boards)

	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Starred != sorted[j].Starred {
			return sorted[i].Starred
		}
		gi := boardWorkspaceGroup(sorted[i].Organization.DisplayName, localMode)
		gj := boardWorkspaceGroup(sorted[j].Organization.DisplayName, localMode)
		return gi < gj
	})

	return sorted
}

// boardWorkspaceGroup returns the section a board is grouped under: "Local" for
// local-mode boards, "Personal" for boards with no Trello organization, or the
// organization's display name otherwise. Starred boards are grouped separately
// (see View), regardless of this value.
func boardWorkspaceGroup(orgDisplayName string, localMode bool) string {
	if localMode {
		return "Local"
	}
	if orgDisplayName == "" {
		return "Personal"
	}
	return orgDisplayName
}

func boardDisplayGroup(bi boardsListItem) string {
	if bi.starred {
		return "Starred"
	}
	return bi.workspace
}

// repositionBoardItem applies mutate to the board with the given id and moves it
// next to the other boards already in its (possibly new) display group, so
// toggling its star doesn't drag that group's on-screen position to the board's
// old index. Returns the updated items and the moved board's new index (-1 if
// not found).
func repositionBoardItem(items []list.Item, id string, mutate func(boardsListItem) boardsListItem) ([]list.Item, int) {
	var moved boardsListItem
	found := false
	remaining := make([]list.Item, 0, len(items))
	for _, item := range items {
		if bi, ok := item.(boardsListItem); ok && bi.id == id {
			moved = mutate(bi)
			found = true
			continue
		}
		remaining = append(remaining, item)
	}
	if !found {
		return items, -1
	}

	return placeBoardInGroup(remaining, moved)
}

// insertBoardItem places a brand-new board next to the other boards already in
// its display group, so a freshly created board lands where it belongs rather
// than jammed at index 0 (which drops an unstarred board into the Starred
// region and desyncs on-screen order from the physical order View navigates
// by). Returns the updated items and the new board's index.
func insertBoardItem(items []list.Item, newItem boardsListItem) ([]list.Item, int) {
	return placeBoardInGroup(items, newItem)
}

// placeBoardInGroup inserts board at the front of its display group within
// remaining (which must not already contain it), or at the end when the group
// has no members yet — except "Starred", which always renders first.
func placeBoardInGroup(remaining []list.Item, board boardsListItem) ([]list.Item, int) {
	targetGroup := boardDisplayGroup(board)
	insertAt := len(remaining)
	if targetGroup == "Starred" {
		insertAt = 0
	}
	for i, item := range remaining {
		if bi, ok := item.(boardsListItem); ok && strings.EqualFold(boardDisplayGroup(bi), targetGroup) {
			insertAt = i
			break
		}
	}

	result := make([]list.Item, 0, len(remaining)+1)
	result = append(result, remaining[:insertAt]...)
	result = append(result, board)
	result = append(result, remaining[insertAt:]...)
	return result, insertAt
}

func (m SelectBoardScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}

	if m.showHelp {
		return m.helpView(width)
	}

	if m.boardInput.Focused() {
		var sb strings.Builder
		sb.WriteString(common.Header("boards", "", width))
		sb.WriteString("\n\n ")
		sb.WriteString(m.boardInput.View())
		sb.WriteString("\n")

		content := sb.String()
		contentLines := strings.Count(content, "\n")
		filler := m.height - contentLines - 2 // 2 = thinRule + keyBar
		if filler > 0 {
			sb.WriteString(strings.Repeat("\n", filler))
		}
		sb.WriteString(common.ThinRule(width))
		sb.WriteString("\n")
		sb.WriteString(common.KeyBar("esc", "cancel", "enter", "save"))

		return common.RenderFrame(sb.String(), width, m.height)
	}

	// Loading state: only reachable when there are no cached boards yet
	// (first-ever open), since the constructor already loads cached content
	// synchronously otherwise. Render a plain loading placeholder instead of
	// the list layout below, which would otherwise show a blank body and key
	// bar indistinguishable from having no boards at all.
	if len(m.boardsList.Items()) == 0 && m.isFetchingTrelloBoards {
		var sb strings.Builder
		sb.WriteString(common.Header("boards", "", width))
		sb.WriteString("\n\n")
		sb.WriteString(fmt.Sprintf(" %s Loading boards...\n", m.spinner.View()))
		return common.RenderFrame(sb.String(), width, m.height)
	}

	var sb strings.Builder

	// Header — always reserve 2 chars for spinner slot so board title never shifts
	spinnerSlot := "  "
	if m.isFetchingTrelloBoards {
		spinnerSlot = " " + m.spinner.View()
	}
	currentLabel := ""
	if m.currentBoardTitle != "" {
		currentLabel = common.BoardCrumbFor(m.currentBoardTitle) + spinnerSlot
	} else if m.isFetchingTrelloBoards {
		currentLabel = styles.DMutedStyle.Render("loading...") + spinnerSlot
	}
	timerStr := common.ActiveTimerStr()
	if timerStr != "" && currentLabel != "" {
		currentLabel = timerStr + " " + currentLabel
	} else if timerStr != "" {
		currentLabel = timerStr
	}
	sb.WriteString(common.Header("boards", currentLabel, width))
	sb.WriteString("\n")

	// Show filter input when in filtering mode.
	isFiltering := m.boardsList.FilterState() == list.Filtering
	if isFiltering {
		sb.WriteString(" ")
		sb.WriteString(m.boardsList.FilterInput.View())
		sb.WriteString("\n")
	}

	// Divider separating the header/filter area from the list, matching the cards
	// screen's structural header divider (there it's the left/right split's "┬" line;
	// here, without a detail pane, it's a plain full-width rule). Header zone above
	// this line is identical to cards — no extra lines added here.
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")

	// Status banner (select/star/archive/new-board confirmations and errors).
	// list.Model's own NewStatusMessage is never rendered since we don't call its View().
	// Fixed (not part of the scrollable list below) so it stays visible regardless of
	// scroll position, and always reserved (blank when empty) so the list doesn't shift
	// up and down as messages appear and clear. Sits where cards has its own blank
	// spacer line below the divider, so the two screens still match line-for-line.
	sb.WriteString(" " + m.statusMsg + "\n")

	// Use VisibleItems so filtering is respected
	items := m.boardsList.VisibleItems()
	selectedIdx := m.boardsList.Index()

	// Build group-ordered display: "Starred" first, then one section per workspace
	groupOrder := []string{}
	groupMap := map[string][]struct {
		item boardsListItem
		idx  int
	}{}
	for i, li := range items {
		bi, ok := li.(boardsListItem)
		if !ok {
			continue
		}
		grp := boardDisplayGroup(bi)
		if _, seen := groupMap[grp]; !seen {
			groupOrder = append(groupOrder, grp)
		}
		groupMap[grp] = append(groupMap[grp], struct {
			item boardsListItem
			idx  int
		}{bi, i})
	}

	// Available height for list content: m.height minus whatever's already
	// been written to sb (header, rule, filter box, status banner, header
	// divider) minus what's still to come (ThinRule + KeyBar). Measuring
	// what's actually in sb, rather than hardcoding those line counts,
	// keeps this from drifting out of sync with the code above — see the
	// cards screen's identical fix for the bug this avoids.
	preLines := strings.Count(sb.String(), "\n")
	availHeight := m.height - preLines - 2 // 2 = ThinRule + KeyBar
	if availHeight < 1 {
		availHeight = 1
	}

	// Build left column content, tracking the display line of the selected item.
	// No leading blank line here — the fixed status banner above already provides it.
	var leftLines []string
	selectedDisplayLine := 0

	for gi, grpName := range groupOrder {
		if gi > 0 {
			leftLines = append(leftLines, "")
		}
		grpItems := groupMap[grpName]
		countStr := styles.DMutedStyle.Render(fmt.Sprintf("%d", len(grpItems)))
		header := " " + styles.DMutedStyle.Render(strings.ToUpper(grpName)) + " " + countStr
		leftLines = append(leftLines, header)

		for _, entry := range grpItems {
			if entry.idx == selectedIdx {
				selectedDisplayLine = len(leftLines)
			}
			isSelected := entry.idx == selectedIdx
			isActiveTimer := m.activeTimerBoardId != "" && entry.item.id == m.activeTimerBoardId
			line := renderBoardLine(entry.item, isSelected, isActiveTimer, width)
			leftLines = append(leftLines, line)
		}
	}

	// Compute scroll offset so selected item stays visible
	scrollTop := 0
	if len(leftLines) > availHeight {
		scrollTop = selectedDisplayLine - availHeight/3
		if scrollTop < 0 {
			scrollTop = 0
		}
		maxScroll := len(leftLines) - availHeight
		if scrollTop > maxScroll {
			scrollTop = maxScroll
		}
	}

	// Clip to viewport
	visibleLines := leftLines[scrollTop:]
	if len(visibleLines) > availHeight {
		visibleLines = visibleLines[:availHeight]
	}
	for _, line := range visibleLines {
		if lipgloss.Width(line) > width {
			line = truncate.String(line, uint(width))
		}
		sb.WriteString(line + "\n")
	}
	// Pad up to availHeight so the key bar stays pinned to the bottom of the
	// terminal even when the (possibly filtered) list is shorter than the
	// viewport, rather than floating up directly below it.
	if len(visibleLines) < availHeight {
		sb.WriteString(strings.Repeat("\n", availHeight-len(visibleLines)))
	}

	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	// Core actions only; session controls, hide, archive, refresh and back all
	// live in the "?" overlay so the bar matches every other screen.
	sb.WriteString(common.KeyBar("enter", "select", "s", "star", "n", "new", "?", "help"))

	return common.RenderFrame(sb.String(), width, m.height)
}

// helpView renders the full boards-screen keymap, shown while showHelp is set
// and dismissed by any key (handled in Update). The footer bar only carries the
// core actions, so everything else is discoverable here.
func (m SelectBoardScreenModel) helpView(width int) string {
	sections := []common.HelpSection{
		{Title: "Navigation", Rows: [][2]string{
			{"↑ ↓", "move"},
			{"/", "filter boards"},
			{"enter", "select"},
			{"b", "back"},
		}},
		{Title: "Boards", Rows: [][2]string{
			{"s", "star / unstar"},
			{"n", "new board"},
			{"c", "archive board"},
			{"r", "refresh"},
		}},
		{Title: "Session", Rows: [][2]string{
			{"i", "hide / show"},
		}},
	}
	return common.HelpOverlay("Boards", sections, width, m.height)
}

func renderBoardLine(item boardsListItem, isSelected, isActiveTimer bool, width int) string {
	const prefixWidth = 3 // "   " or " ▌ "

	// Mark the board with a running/paused timer in place, same convention
	// as the cards screen uses for the timed card itself.
	timerMark := ""
	timerMarkWidth := 0
	if isActiveTimer {
		timerMark = styles.DBrandStyle.Render("⏱ ")
		timerMarkWidth = 2
	}

	titleText := item.title
	maxTitle := width - prefixWidth - timerMarkWidth - 1
	if maxTitle < 1 {
		maxTitle = 1
	}
	runes := []rune(titleText)
	if len(runes) > maxTitle {
		titleText = string(runes[:maxTitle-1]) + "…"
	}

	if isSelected {
		prefix := " " + styles.DBrandBold.Render("▌") + " "
		return prefix + timerMark + styles.DTextBold.Render(titleText)
	}

	return "   " + timerMark + styles.DMutedStyle.Render(titleText)
}
