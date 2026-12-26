package select_task

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	runewidth "github.com/mattn/go-runewidth"
	"github.com/muesli/reflow/truncate"
	"github.com/muesli/termenv"

	"github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/commands"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/archived"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/internal/tui/description"
	"github.com/kelvinluime/fora/internal/tui/timer"
	"github.com/kelvinluime/fora/styles"
	"github.com/spf13/viper"
)

type taskListItem struct {
	id              string
	title           string
	description     string // Trello list name (e.g. "DOING")
	desc            string // card description body
	due             *time.Time
	dueComplete     bool
	attachmentCount int     // card.Badges.Attachments — shown in the detail pane
	pos             float64 // Trello card position, used to place a new card right after the cursor (see findAdjacentCardPos)
}

func (i taskListItem) ID() string {
	return i.id
}

func (i taskListItem) Title() string {
	return i.title
}

func (i taskListItem) Description() string {
	desc := i.description

	// Add due date if present
	if i.due != nil {
		dueStr := formatDueDate(i.due, i.dueComplete)
		desc = desc + " • " + dueStr
	}

	return desc
}

func (i taskListItem) FilterValue() string {
	if i.id == "" {
		// Empty-list placeholder — not real content, so it should never
		// match a search filter.
		return ""
	}
	return i.title
}

// formatDueDate formats a due date with color coding based on status
func formatDueDate(due *time.Time, dueComplete bool) string {
	if due == nil {
		return ""
	}

	now := time.Now()
	// Convert UTC time from Trello API to local timezone
	dueTime := due.Local()

	// Format the date
	var dateStr string
	if dueTime.Year() == now.Year() && dueTime.Month() == now.Month() && dueTime.Day() == now.Day() {
		dateStr = "Today"
	} else if dueTime.Year() == now.Year() && dueTime.Month() == now.Month() && dueTime.Day() == now.Day()+1 {
		dateStr = "Tomorrow"
	} else if dueTime.Before(now.AddDate(0, 0, 7)) && dueTime.After(now) {
		dateStr = dueTime.Format("Mon Jan 2")
	} else {
		dateStr = dueTime.Format("Jan 2, 2006")
	}

	// Add time if it's set (not just a date)
	if dueTime.Hour() != 0 || dueTime.Minute() != 0 {
		dateStr += " " + dueTime.Format("3:04 PM")
	}

	// Color code based on status
	if dueComplete {
		return styles.SuccessStyle.Render("✓ " + dateStr)
	} else if dueTime.Before(now) {
		return styles.ErrorStyle.Render("⚠ " + dateStr)
	} else if dueTime.Before(now.AddDate(0, 0, 1)) {
		return styles.WarningStyle.Render("⏰ " + dateStr)
	}

	return styles.SubtleStyle.Render("📅 " + dateStr)
}

type taskScreenModel struct {
	tasksList             list.Model
	delegateKeys          *delegateKeyMap
	spinner               spinner.Model
	isFetchingTrelloCards bool
	currentBoardTitle     string
	currentBoardId        string
	isAddingTask          bool
	addTaskListName       string // list to add the new task to; the list the cursor was on when 'n' was pressed
	addTaskAnchorCardID   string // card the cursor was on when 'n' was pressed, so the new card can be positioned right after it (see findAdjacentCardPos); empty if the cursor was on the empty-list placeholder
	pendingNewCardTempID  string // id of the optimistic placeholder row inserted at submission time, reconciled with the real card (or removed) once addTask's API call confirms
	isRenamingTask        bool
	renamingCardID        string
	taskInput             textinput.Model
	width                 int
	height                int
	hasCachedCards        bool
	listNameToID          map[string]string
	boardListOrder        []string // list names in true Trello board order
	activeTimerCardID     string
	requestGen            int // bumped on every card-mutating dispatch; guards against a
	// still-in-flight, now-stale full card fetch overwriting a more recent move/action
	initialFocusApplied  bool   // set once the first real fetch has restored the cursor position
	cachedCursorListName string // last-known cursor (list, card), read once from cache at construction
	cachedCursorCardID   string // and used to restore the cursor generically, without assuming any list name
	lastSelectedIdx      int    // tracks cursor.Index() changes so a moved selection gets persisted
	noBoardSelected      bool   // no current board for this mode — render the "pick a board" state, don't fetch
	showHelp             bool   // "?" toggles a full-screen keymap overlay; any key closes it
}

func NewTaskScreen() taskScreenModel {
	var (
		delegateKeys      = newDelegateKeyMap()
		tasksListDelegate = newItemDelegate(delegateKeys)
		tasksList         = list.New(make([]list.Item, 0), tasksListDelegate, 0, 0)
		s                 = spinner.New(spinner.WithSpinner(spinner.Line))
		taskInput         = textinput.New()
	)

	tasksList.Title = "cards"
	tasksList.Styles.TitleBar = tasksList.Styles.TitleBar.PaddingLeft(0)
	tasksList.Paginator.ActiveDot = tasksList.Paginator.ActiveDot
	tasksList.Styles.PaginationStyle = tasksList.Styles.PaginationStyle.PaddingLeft(0)
	tasksList.Styles.HelpStyle = tasksList.Styles.HelpStyle.PaddingLeft(0)
	tasksList.SetShowStatusBar(false)
	tasksList.Styles.FilterPrompt = styles.DMutedStyle
	tasksList.Styles.FilterCursor = styles.DBrandStyle
	tasksList.FilterInput.PromptStyle = styles.DMutedStyle
	tasksList.FilterInput.TextStyle = styles.DTextStyle
	tasksList.FilterInput.Cursor.Style = lipgloss.NewStyle().Foreground(styles.DsignBrand)
	tasksList.StatusMessageLifetime = 2 * time.Second
	// bubbles' default and unsorted filters both use fuzzy subsequence
	// matching, which (a) re-sorts by score, scrambling the board/list
	// order View() otherwise renders cards in, and (b) can match titles
	// that don't actually contain the typed text at all (see
	// common.SubstringFilter). Match literal substrings, unsorted, so
	// filtered cards stay grouped and ordered exactly as they are
	// unfiltered.
	tasksList.Filter = common.SubstringFilter

	// No prompt label — the input is rendered in place of/below a card row
	// (see renderInlineInputLine), where the row's own position already
	// conveys whether it's a new card or an edit.
	taskInput.Prompt = ""
	taskInput.TextStyle = styles.DTextBold
	taskInput.Cursor.Style = lipgloss.NewStyle().Foreground(styles.DsignBrand)

	m := taskScreenModel{
		tasksList:             tasksList,
		delegateKeys:          delegateKeys,
		spinner:               s,
		isFetchingTrelloCards: true,
		currentBoardTitle:     "",
		isAddingTask:          false,
		taskInput:             taskInput,
		activeTimerCardID:     config.GetActiveTimerCardID(),
		lastSelectedIdx:       -1,
	}

	// Synchronous terminal size read (same syscall tea.WindowSize() uses
	// internally) so the screen lays out correctly on its very first render
	// instead of using a zero/default size for one frame until the async
	// WindowSizeMsg arrives — otherwise the cached content set below renders
	// into a near-zero viewport and looks truncated/garbled for that frame.
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		hFrame, vFrame := styles.AppStyle.GetFrameSize()
		m.width = w
		m.height = h
		const headerLines = 2
		m.tasksList.SetSize(w-hFrame, h-vFrame-headerLines)
		m.taskInput.Width = inlineInputWidth(w)
	}

	// No board picked for the active mode (fresh install, or just toggled
	// local mode and never chose a local board): show the "pick a board"
	// state and skip the fetch entirely, rather than fetching cards for an
	// empty id and stranding the user on a spinner or a blank list.
	if id, err := config.GetCurrentBoardId(); err == nil && id == "" {
		m.noBoardSelected = true
		m.isFetchingTrelloCards = false
		return m
	}

	// Synchronous local cache reads (SQLite, sub-millisecond) so the screen
	// shows real content on its very first render instead of a blank frame
	// while this same data would otherwise load asynchronously.
	if title, err := cache.QueryCachedBoardTitleSync(); err == nil {
		m.currentBoardTitle = title
	}
	if names, err := cache.QueryCachedBoardListOrderSync(); err == nil && len(names) > 0 {
		m.boardListOrder = names
	}
	if listName, cardID, err := cache.QueryCachedCursorPositionSync(); err == nil {
		m.cachedCursorListName = listName
		m.cachedCursorCardID = cardID
	}
	if cards, err := queryCachedCardsSync(); err == nil && len(cards) > 0 {
		m.hasCachedCards = true
		newItems := cardsToItems(cards, m.boardListOrder)
		m.tasksList.SetItems(newItems)
		restoreCursorSelection(&m.tasksList, newItems, m.cachedCursorListName, m.cachedCursorCardID)
		m.lastSelectedIdx = m.tasksList.Index()
		// Focus has already been applied from cache; the live fetch handler
		// must not redo it later and clobber any cursor movement the user
		// makes in the meantime while that fetch is still in flight.
		m.initialFocusApplied = true
	}

	return m
}

func (m taskScreenModel) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0)
	cmds = append(cmds, tea.WindowSize())
	cmds = append(cmds, tea.SetWindowTitle("Fora"))
	if m.noBoardSelected {
		// Nothing to fetch or spin on — just the "pick a board" screen.
		return tea.Batch(cmds...)
	}
	cmds = append(cmds, m.tasksList.NewStatusMessage(""))
	cmds = append(cmds, cache.QueryCachedBoardTitle())
	cmds = append(cmds, m.spinner.Tick)
	cmds = append(cmds, fetchTrelloCards(m.requestGen))
	return tea.Batch(cmds...)
}

func (m taskScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h, v := styles.AppStyle.GetFrameSize()
		m.width = msg.Width
		m.height = msg.Height
		headerLines := 2 // board title + blank line
		m.tasksList.SetSize(m.width-h, m.height-v-headerLines)
		m.taskInput.Width = inlineInputWidth(m.width)

	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		}

	case tea.MouseMsg:
		// bubbles/list has no built-in wheel handling, so step the cursor
		// ourselves rather than let the terminal's own key-translation fire.
		const wheelStep = 3
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			for i := 0; i < wheelStep; i++ {
				m.tasksList.CursorUp()
			}
		case tea.MouseButtonWheelDown:
			for i := 0; i < wheelStep; i++ {
				m.tasksList.CursorDown()
			}
		}

	case tea.KeyMsg:
		// Help overlay swallows every key; any key closes it (ctrl+c still quits).
		if m.showHelp {
			if msg.Type == tea.KeyCtrlC {
				return m, tea.Quit
			}
			m.showHelp = false
			return m, nil
		}

		// "Pick a board" state: only back and quit do anything.
		if m.noBoardSelected {
			switch {
			case msg.Type == tea.KeyCtrlC:
				return m, tea.Quit
			case key.Matches(msg, m.delegateKeys.back):
				return tui.RootScreen.PopScreen()
			}
			return m, nil
		}

		// When filtering allow the list component to handle key events
		if m.tasksList.FilterState() == list.Filtering {
			break
		}

		if m.taskInput.Focused() {
			switch msg.Type {
			case tea.KeyEsc:
				m.isAddingTask = false
				m.isRenamingTask = false
				m.renamingCardID = ""
				m.taskInput.Blur()
				return m, nil
			case tea.KeyCtrlC:
				return m, tea.Quit
			case tea.KeyEnter:
				value := m.taskInput.Value()
				if m.isRenamingTask {
					cardID := m.renamingCardID
					m.isRenamingTask = false
					m.renamingCardID = ""
					m.taskInput.Blur()
					if value != "" {
						// Apply the new title locally right away, matching
						// the optimistic-update pattern used elsewhere in
						// this file (move, archive) — otherwise the row
						// flashes back to its old title for a moment while
						// renameTask's API call is still in flight.
						setItemsSync(&m.tasksList, updateItemTitle(m.tasksList.Items(), cardID, value))
						return m, renameTask(cardID, value)
					}
					return m, nil
				}
				m.isAddingTask = false
				m.taskInput.Blur()
				if value != "" {
					pos, hasPos := findAdjacentCardPos(m.tasksList.Items(), m.addTaskAnchorCardID)
					// Insert a temporary row right away, at the same spot the
					// real card will land — otherwise the row simply
					// vanishes (the input closes, but nothing replaces it)
					// for the entire round-trip until addTask's API call
					// confirms. Reconciled with the real card, or removed,
					// in the addTaskMessage handler below.
					tempID := fmt.Sprintf("__pending_%d", time.Now().UnixNano())
					m.pendingNewCardTempID = tempID
					insertAt := insertIndexFor(m.tasksList.Items(), m.addTaskAnchorCardID, m.addTaskListName)
					m.tasksList.InsertItem(insertAt, taskListItem{
						id:          tempID,
						title:       value,
						description: m.addTaskListName,
					})
					setItemsSync(&m.tasksList, normalizeEmptyListPlaceholders(m.tasksList.Items(), m.boardListOrder))
					m.restoreSelection(m.addTaskListName, tempID)
					return m, addTask(value, m.addTaskListName, pos, hasPos)
				}
				return m, nil
			}

			var cmd tea.Cmd
			m.taskInput, cmd = m.taskInput.Update(msg)
			return m, cmd
		}

		switch {
		case key.Matches(msg, m.delegateKeys.back):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.delegateKeys.help):
			m.showHelp = true
			return m, nil
		case key.Matches(msg, m.delegateKeys.choose):
			// Space on the "+ add a card" placeholder starts adding a card to
			// that list, same as pressing "n". For a real card, don't return —
			// fall through to the list delegate, which starts/switches the
			// session.
			if ti, ok := m.tasksList.SelectedItem().(taskListItem); ok && ti.id == "" && !m.isAddingTask {
				return m, m.beginAddTask(ti.description, "")
			}
		case key.Matches(msg, m.delegateKeys.moveLeft):
			item := m.tasksList.SelectedItem()
			if item == nil {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}

			taskItem, ok := item.(taskListItem)
			if !ok {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected item is not a task"))
			}

			if taskItem.id == "" {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected task has no ID"))
			}

			prevListName, _ := getAdjacentListNames(m.boardListOrder, taskItem.description)
			targetListID := m.listNameToID[prevListName]
			if prevListName == "" || targetListID == "" {
				m.isFetchingTrelloCards = true
				m.requestGen++
				return m, moveTaskLeft(taskItem.id, m.requestGen)
			}

			// A full-board fetch may still be in flight from initial load (or a
			// prior action); bump requestGen so its stale response gets dropped
			// instead of landing after this move and reverting it.
			m.requestGen++

			// Move the card locally right away so it feels instant; the API call
			// runs in the background (spinner reflects it syncing) and reverts
			// via refetch if it fails.
			m.isFetchingTrelloCards = true
			newItems := updateItemListName(m.tasksList.Items(), taskItem.id, prevListName, m.boardListOrder, true)
			setItemsSync(&m.tasksList, newItems)
			m.restoreSelection(prevListName, taskItem.id)

			return m, tea.Batch(
				m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Moved to: "+prevListName)),
				moveCardToList(taskItem.id, targetListID, prevListName, true, m.requestGen),
			)
		case key.Matches(msg, m.delegateKeys.moveRight):
			item := m.tasksList.SelectedItem()
			if item == nil {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}

			taskItem, ok := item.(taskListItem)
			if !ok {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected item is not a task"))
			}

			if taskItem.id == "" {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected task has no ID"))
			}

			_, nextListName := getAdjacentListNames(m.boardListOrder, taskItem.description)
			targetListID := m.listNameToID[nextListName]
			if nextListName == "" || targetListID == "" {
				m.isFetchingTrelloCards = true
				m.requestGen++
				return m, moveTaskRight(taskItem.id, m.requestGen)
			}

			// A full-board fetch may still be in flight from initial load (or a
			// prior action); bump requestGen so its stale response gets dropped
			// instead of landing after this move and reverting it.
			m.requestGen++

			// Move the card locally right away so it feels instant; the API call
			// runs in the background (spinner reflects it syncing) and reverts
			// via refetch if it fails.
			m.isFetchingTrelloCards = true
			newItems := updateItemListName(m.tasksList.Items(), taskItem.id, nextListName, m.boardListOrder, false)
			setItemsSync(&m.tasksList, newItems)
			m.restoreSelection(nextListName, taskItem.id)

			return m, tea.Batch(
				m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Moved to: "+nextListName)),
				moveCardToList(taskItem.id, targetListID, nextListName, false, m.requestGen),
			)
		case key.Matches(msg, m.delegateKeys.addTask):
			if m.isAddingTask {
				return m, nil
			}
			// Add to the list the cursor is currently on, right after the
			// card it's on. If nothing's selected (the board's list order
			// isn't known yet), fall back to the first known list rather
			// than assuming any list name.
			listName := ""
			anchorCardID := ""
			if taskItem, ok := m.tasksList.SelectedItem().(taskListItem); ok {
				listName = taskItem.description
				anchorCardID = taskItem.id
			} else if len(m.boardListOrder) > 0 {
				listName = m.boardListOrder[0]
			}
			return m, m.beginAddTask(listName, anchorCardID)
		case key.Matches(msg, m.delegateKeys.renameTask):
			item := m.tasksList.SelectedItem()
			if item == nil {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}
			taskItem, ok := item.(taskListItem)
			if !ok {
				return m, nil
			}
			if taskItem.id == "" {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}
			m.isRenamingTask = true
			m.renamingCardID = taskItem.id
			m.taskInput.SetValue(taskItem.title)
			m.taskInput.CursorEnd()
			return m, m.taskInput.Focus()
		case key.Matches(msg, m.delegateKeys.archiveTask):
			item := m.tasksList.SelectedItem()
			if item == nil {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("No task selected"))
			}

			taskItem, ok := item.(taskListItem)
			if !ok {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected item is not a task"))
			}

			if taskItem.id == "" {
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Selected task has no ID"))
			}

			// Remove the card locally right away so it feels instant; the
			// API call runs in the background and reverts via refetch if it
			// fails.
			m.requestGen++
			m.isFetchingTrelloCards = true
			newItems := removeItemByID(m.tasksList.Items(), taskItem.id, m.boardListOrder)
			setItemsSync(&m.tasksList, newItems)
			if taskItem.id == m.activeTimerCardID {
				m.activeTimerCardID = ""
				config.SetActiveTimerCardID("")
				config.SetActiveTimerBoardId("")
			}

			return m, tea.Batch(
				m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Task archived")),
				archiveTask(taskItem.id, m.requestGen),
			)
		case key.Matches(msg, m.delegateKeys.viewArchived):
			return tui.RootScreen.PushScreen(m, archived.NewArchivedScreen())
		case key.Matches(msg, m.tasksList.KeyMap.PrevPage):
			m.jumpPage(-1)
			return m, m.cacheCursorIfMoved()
		case key.Matches(msg, m.tasksList.KeyMap.NextPage):
			m.jumpPage(1)
			return m, m.cacheCursorIfMoved()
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
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

	case fetchTrelloCardsMessage:
		if msg.gen != m.requestGen {
			// A newer card-mutating request has since been dispatched; this
			// response reflects state from before it and would clobber the
			// screen back to stale data (e.g. a card that's since moved).
			break
		}
		if msg.err != nil {
			m.isFetchingTrelloCards = false
			if m.hasCachedCards {
				break
			}
			switch msg.err.(type) {
			case viper.ConfigFileNotFoundError:
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Please create a config file in: ~/.fora/credential"))
			default:
				if strings.HasPrefix(msg.err.Error(), "HTTP request failure on ") {
					statusCode := strings.Split(msg.err.Error(), "\n")[1]
					if strings.Contains(statusCode, "401") {
						return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Please check your Trello API key and token in ~/.fora/credential"))
					} else {
						return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Unable to fetch boards: " + statusCode))
					}
				}
				return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
			}
		}

		// Capture the currently selected card's ID (and its list, as a
		// fallback anchor) before swapping in the freshly fetched items.
		// SetItems() preserves the cursor's numeric index, not the card it
		// pointed at — if the live order differs at all from the cached
		// order this response is replacing (a card added/removed remotely,
		// Pos precision drift, etc.), that index can silently land on a
		// different card after the swap, which can look just like the
		// selection snapping back to the top.
		selectedListName, selectedCardID := m.currentSelectionAnchor()

		cards := msg.cards
		m.isFetchingTrelloCards = false
		m.listNameToID = buildListNameToID(msg.lists)
		m.boardListOrder = boardListNames(msg.lists)
		newItems := cardsToItems(cards, m.boardListOrder)
		setItemsSync(&m.tasksList, newItems)
		switch {
		case selectedCardID != "" || selectedListName != "":
			// Follow wherever the cursor actually is (see moveCardMessage),
			// which includes a card added since this fetch was dispatched —
			// addTaskMessage already selected it. Re-anchoring by ID matters
			// because the previously-selected card may no longer exist in
			// this response (moved/archived from elsewhere while this screen
			// sat idle on the timer screen, or a just-created card the API
			// hasn't caught up on yet) — fall back to its list, then to the
			// first item overall, rather than leaving the cursor at a numeric
			// index that may no longer point at anything. A cursor parked on
			// an empty list's "+ add a card" placeholder has no ID, so it
			// anchors by list name alone and stays put the same way.
			m.restoreSelection(selectedListName, selectedCardID)
		case !m.initialFocusApplied:
			// Nothing on screen to follow, so this is a genuine cold open
			// with no cached cards: restore where the cursor was last
			// session. Anything already selected outranks that, or the
			// stale position would yank the cursor off wherever the user
			// has navigated to since.
			m.restoreSelection(m.cachedCursorListName, m.cachedCursorCardID)
		}
		// Real items have landed and the cursor is anchored, so the
		// cache-loaded position has had its one chance — a later fetch must
		// never re-apply it on top of the user's own navigation.
		m.initialFocusApplied = true
		m.lastSelectedIdx = m.tasksList.Index()
		cacheCmds := []tea.Cmd{
			cache.CacheCards(cards),
			cache.CacheBoardListOrder(m.boardListOrder),
		}
		if ti, ok := m.tasksList.SelectedItem().(taskListItem); ok {
			cacheCmds = append(cacheCmds, cache.CacheCursorPosition(ti.description, ti.id))
		}
		return m, tea.Batch(cacheCmds...)

	case enterCardMessage:
		// Space = make this card the active session, start counting down,
		// and open the timer. Start one if none is running; re-point the
		// running one otherwise — either way, Resume ensures the countdown
		// is already moving by the time the timer screen shows, rather than
		// landing paused and waiting for a second space press there.
		// The active-timer card is marked in place (renderTaskLine) rather
		// than reordered, so nothing else on the screen — cursor included —
		// needs to change here.
		snap := session.Default.Snapshot()
		if !snap.Running {
			session.Default.Start(msg.itemID, msg.itemTitle, m.currentBoardId, m.currentBoardTitle)
		} else if snap.CardID != msg.itemID {
			session.Default.SwitchCard(msg.itemID, msg.itemTitle, m.currentBoardId, m.currentBoardTitle)
		}
		session.Default.Resume()
		m.activeTimerCardID = msg.itemID

		listName := ""
		if ti, ok := m.tasksList.SelectedItem().(taskListItem); ok {
			listName = ti.description
		}
		model, pushCmd := tui.RootScreen.PushScreen(m, timer.NewTimerScreen())
		return model, tea.Batch(pushCmd, cache.CacheCursorPosition(listName, msg.itemID))
	case toggleHideMessage:
		common.ToggleHide()
		return m, nil
	case openDescriptionMessage:
		return tui.RootScreen.PushScreen(m, description.NewDescriptionScreen(msg.itemID, msg.itemTitle))
	case commands.UpdateDescriptionMessage:
		if msg.Err != nil {
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}
	case getCurrentBoardTitleMessage:
		if msg.err == nil {
			m.currentBoardTitle = msg.title
			m.currentBoardId = msg.id
			m.isFetchingTrelloCards = true
		}
	case cache.CacheCardsMessage:
		if msg.Err != nil {
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

		m.isFetchingTrelloCards = false
	case addTaskMessage:
		tempID := m.pendingNewCardTempID
		m.pendingNewCardTempID = ""
		if msg.err != nil {
			// Remove the optimistic placeholder row inserted at submission
			// time — nothing else to revert, since no real card was ever
			// created.
			setItemsSync(&m.tasksList, removeItemByID(m.tasksList.Items(), tempID, m.boardListOrder))
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isFetchingTrelloCards = true
		m.requestGen++
		newCard := taskListItem{
			id:          msg.card.ID,
			title:       msg.card.Name,
			description: msg.card.List.Name,
			due:         msg.card.Due,
			dueComplete: msg.card.DueComplete,
			pos:         msg.card.Pos,
		}
		// Reconcile the optimistic placeholder row with the real card,
		// right where it already is — it was already showing right after
		// the cursor's card (see the KeyEnter handler above), so there's
		// nothing left to visually move. Its real Pos (set at creation via
		// findAdjacentCardPos) keeps it in this same spot once the
		// confirming fetch below re-sorts by Pos too, instead of jumping to
		// the top of the list either now or then.
		items, replaced := replaceItemByID(m.tasksList.Items(), tempID, newCard)
		if !replaced {
			// The placeholder row is gone for some other reason — fall
			// back to inserting the real card fresh.
			insertAt := insertIndexFor(items, m.addTaskAnchorCardID, msg.card.List.Name)
			items = append(items[:insertAt:insertAt], append([]list.Item{newCard}, items[insertAt:]...)...)
		}
		setItemsSync(&m.tasksList, normalizeEmptyListPlaceholders(items, m.boardListOrder))
		m.restoreSelection(msg.card.List.Name, msg.card.ID)
		return m, tea.Batch(
			m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Successfully added task: "+msg.card.Name)),
			fetchTrelloCards(m.requestGen),
		)
	case renameTaskMessage:
		if msg.err != nil {
			// The title was already applied optimistically at keypress
			// time; revert by refetching the true state from Trello.
			m.isFetchingTrelloCards = true
			m.requestGen++
			return m, tea.Batch(
				m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Rename failed: "+msg.err.Error())),
				fetchTrelloCards(m.requestGen),
			)
		}
		return m, m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Renamed to: " + msg.newTitle))
	case moveCardMessage:
		if msg.gen != m.requestGen {
			// A newer move has since been dispatched (e.g. rapid repeated
			// keypresses); this response is stale and would clobber the
			// already-correct optimistic position.
			break
		}
		if msg.err != nil {
			// Revert: refetch to get the true state from Trello
			m.isFetchingTrelloCards = true
			m.requestGen++
			return m, tea.Batch(
				m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Move failed: "+msg.err.Error())),
				fetchTrelloCards(m.requestGen),
			)
		}
		m.isFetchingTrelloCards = false
		// Follow wherever the cursor currently is, not necessarily the
		// moved card — the user may have already navigated elsewhere while
		// this confirmation was still in flight, and this shouldn't yank
		// them back to the card they moved a moment ago. Falls back to the
		// moved card itself if nothing (or the "+ add a card" placeholder)
		// is currently selected.
		selectedListName, selectedCardID := m.currentSelectionAnchor()
		if selectedCardID == "" {
			selectedListName, selectedCardID = msg.listName, msg.cardID
		}
		newItems := updateItemListName(m.tasksList.Items(), msg.cardID, msg.listName, m.boardListOrder, msg.atEnd)
		setItemsSync(&m.tasksList, newItems)
		m.restoreSelection(selectedListName, selectedCardID)
		return m, m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Moved to: " + msg.listName))
	case moveTaskRightMessage:
		if msg.gen != m.requestGen {
			break
		}
		if msg.err != nil {
			m.isFetchingTrelloCards = false
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isFetchingTrelloCards = false
		m.listNameToID = buildListNameToID(msg.lists)
		m.boardListOrder = boardListNames(msg.lists)
		// Follow wherever the cursor currently is (see moveCardMessage),
		// falling back to the moved card if nothing's selected.
		selectedListName, selectedCardID := m.currentSelectionAnchor()
		if selectedCardID == "" {
			selectedListName, selectedCardID = msg.listName, msg.cardID
		}
		newItems := cardsToItems(msg.cards, m.boardListOrder)
		setItemsSync(&m.tasksList, newItems)
		m.restoreSelection(selectedListName, selectedCardID)
		return m, tea.Batch(
			m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Task moved right to: "+msg.listName)),
			cache.CacheCards(msg.cards),
		)
	case moveTaskLeftMessage:
		if msg.gen != m.requestGen {
			break
		}
		if msg.err != nil {
			m.isFetchingTrelloCards = false
			return m, m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isFetchingTrelloCards = false
		m.listNameToID = buildListNameToID(msg.lists)
		m.boardListOrder = boardListNames(msg.lists)
		// Follow wherever the cursor currently is (see moveCardMessage),
		// falling back to the moved card if nothing's selected.
		selectedListName, selectedCardID := m.currentSelectionAnchor()
		if selectedCardID == "" {
			selectedListName, selectedCardID = msg.listName, msg.cardID
		}
		newItems := cardsToItems(msg.cards, m.boardListOrder)
		setItemsSync(&m.tasksList, newItems)
		m.restoreSelection(selectedListName, selectedCardID)
		return m, tea.Batch(
			m.tasksList.NewStatusMessage(styles.StatusMessageStyle("Task moved left to: "+msg.listName)),
			cache.CacheCards(msg.cards),
		)
	case archiveTaskMessage:
		if msg.gen != m.requestGen {
			break
		}
		if msg.err != nil {
			// Revert: refetch to get the true state from Trello
			m.isFetchingTrelloCards = true
			m.requestGen++
			return m, tea.Batch(
				m.tasksList.NewStatusMessage(styles.ErrorStatusMessageStyle("Archive failed: "+msg.err.Error())),
				fetchTrelloCards(m.requestGen),
			)
		}

		// Already removed locally at keypress time; nothing more to do.
		m.isFetchingTrelloCards = false
		return m, nil
	}

	// Only let the list handle the message if we haven't already handled it.
	// Skipped while actively filtering: these same letters (",", ".", "e")
	// are valid filter-query characters, and the FilterState()==Filtering
	// check earlier in this function already routes every key to the list
	// (and from there to the filter input) in that state — this check must
	// not re-intercept them and silently swallow keystrokes meant as text.
	if msg, ok := msg.(tea.KeyMsg); ok && m.tasksList.FilterState() != list.Filtering {
		if key.Matches(msg, m.delegateKeys.moveLeft) || key.Matches(msg, m.delegateKeys.moveRight) || key.Matches(msg, m.delegateKeys.renameTask) {
			// Don't pass these keys to the list component
			return m, tea.Batch(cmds...)
		}
	}

	newtasksList, cmd := m.tasksList.Update(msg)
	m.tasksList = newtasksList
	cmds = append(cmds, cmd)

	// Persist the cursor position whenever it moves (j/k, arrow keys, mouse
	// wheel, filtering, ...) so the next cold open can restore it exactly —
	// generically, without assuming any particular list name.
	cmds = append(cmds, m.cacheCursorIfMoved())

	return m, tea.Batch(cmds...)
}

func Prepend[T any](slice []T, elems ...T) []T {
	return append(elems, slice...)
}

// helpView renders the full cards-screen keymap, shown while showHelp is set
// and dismissed by any key (handled in Update). The footer bar only has room
// for the core card actions, so everything else lives here.
func (m taskScreenModel) helpView(width int) string {
	k := m.delegateKeys
	bindRow := func(b key.Binding) [2]string {
		h := b.Help()
		return [2]string{h.Key, h.Desc}
	}
	sections := []common.HelpSection{
		{Title: "Navigation", Rows: [][2]string{
			{"↑ ↓", "move"},
			{"/", "filter cards"},
			{", .", "move card left / right"},
			bindRow(k.back),
		}},
		{Title: "Cards", Rows: [][2]string{
			bindRow(k.choose),
			bindRow(k.description),
			bindRow(k.addTask),
			bindRow(k.renameTask),
			bindRow(k.archiveTask),
			bindRow(k.viewArchived),
		}},
		{Title: "Session", Rows: [][2]string{
			bindRow(k.hideNames),
		}},
	}

	return common.HelpOverlay("Cards", sections, width, m.height)
}

func (m taskScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}

	if m.showHelp {
		return m.helpView(width)
	}

	// No board picked for the active mode — same screen a first-time user
	// sees. Point them at the board picker instead of a blank card list.
	if m.noBoardSelected {
		var sb strings.Builder
		sb.WriteString(common.Header("cards", "", width))
		sb.WriteString("\n\n")
		sb.WriteString(" " + styles.DTextBold.Render("No board selected.") + "\n\n")
		sb.WriteString(" " + styles.DMutedStyle.Render("Press ") + common.Key("b") +
			styles.DMutedStyle.Render(" to go back, then choose \"Select board\".") + "\n")

		content := sb.String()
		filler := m.height - strings.Count(content, "\n") - 2 // thinRule + keyBar
		if filler > 0 {
			sb.WriteString(strings.Repeat("\n", filler))
		}
		sb.WriteString(common.ThinRule(width))
		sb.WriteString("\n")
		sb.WriteString(common.KeyBar("b", "back"))
		return common.RenderFrame(sb.String(), width, m.height)
	}

	// Loading state: only reachable on a board with no local cache yet (its
	// first-ever open), since the constructor already loads cached content
	// synchronously otherwise. Render a plain loading placeholder instead of
	// the list layout below, which would otherwise show a blank body and key
	// bar indistinguishable from a genuinely empty board.
	if len(m.tasksList.Items()) == 0 && m.isFetchingTrelloCards {
		var sb strings.Builder
		sb.WriteString(common.Header("cards", "", width))
		sb.WriteString("\n\n")
		sb.WriteString(fmt.Sprintf(" %s Loading cards...\n", m.spinner.View()))
		return common.RenderFrame(sb.String(), width, m.height)
	}

	var sb strings.Builder

	// Header — always reserve 2 chars for spinner slot so board title never shifts
	timerStr := common.ActiveTimerStr()
	spinnerSlot := "  "
	if m.isFetchingTrelloCards {
		spinnerSlot = " " + m.spinner.View()
	}
	boardLabel := common.BoardCrumbFor(m.currentBoardTitle) + spinnerSlot
	rightHeader := boardLabel
	if timerStr != "" {
		rightHeader = timerStr + " " + boardLabel
	}
	sb.WriteString(common.Header("cards", rightHeader, width))
	sb.WriteString("\n")

	// Show filter input when in filtering mode
	isFiltering := m.tasksList.FilterState() == list.Filtering
	if isFiltering {
		sb.WriteString("\n ")
		sb.WriteString(m.tasksList.FilterInput.View())
		sb.WriteString("\n")
	}

	// Use VisibleItems so filtering is respected
	items := m.tasksList.VisibleItems()
	selectedIdx := m.tasksList.Index()

	// Build group-ordered display
	type groupEntry struct {
		name  string
		items []struct {
			item taskListItem
			idx  int
		}
	}

	// Collect groups and order them using the canonical board order (the same
	// rule cardsToItems sorts by) rather than the order groups happen to appear
	// in the flat item slice. Deriving order from item order broke down right
	// after moving the last card out of a list: that list's group vanished
	// from the scan, so whichever group appeared next in the array shifted up
	// and looked like it had jumped to the top of the screen.
	groupMap := map[string][]struct {
		item taskListItem
		idx  int
	}{}
	for i, li := range items {
		ti, ok := li.(taskListItem)
		if !ok {
			continue
		}
		grp := ti.description
		groupMap[grp] = append(groupMap[grp], struct {
			item taskListItem
			idx  int
		}{ti, i})
	}

	// Start from the board's real lists (so an empty list still gets a
	// header, e.g. "DONE 0"), then append any group present in items but
	// not in boardListOrder (e.g. before boardListOrder is known, or a
	// list Trello's GetLists didn't return) so cards are never silently
	// dropped from view.
	groupOrder := make([]string, 0, len(m.boardListOrder)+len(groupMap))
	seenGroup := make(map[string]bool, len(m.boardListOrder)+len(groupMap))
	for _, name := range m.boardListOrder {
		groupOrder = append(groupOrder, name)
		seenGroup[name] = true
	}
	for grp := range groupMap {
		if !seenGroup[grp] {
			groupOrder = append(groupOrder, grp)
			seenGroup[grp] = true
		}
	}
	listPositions := make(map[string]int, len(m.boardListOrder))
	for i, name := range m.boardListOrder {
		listPositions[strings.ToLower(name)] = i
	}
	sort.SliceStable(groupOrder, func(i, j int) bool {
		return getListPosition(groupOrder[i], listPositions) < getListPosition(groupOrder[j], listPositions)
	})

	showDetail, listWidth := listLayout(width)

	// Selected item for detail pane. The "+ add a card" placeholder has
	// nothing to preview, so it's deliberately excluded here rather than
	// treated like a real card.
	var selectedItem *taskListItem
	if selectedIdx >= 0 && selectedIdx < len(items) {
		if ti, ok := items[selectedIdx].(taskListItem); ok && ti.id != "" {
			selectedItem = &ti
		}
	}

	// Available height for list content: m.height minus whatever's already
	// been written to sb (header, rule, and the filter box when filtering)
	// minus what's still to come after the list body (ThinRule + KeyBar,
	// plus headerDivider + footerDivider in split mode). Measuring what's
	// actually in sb, rather than hardcoding those line counts, avoids the
	// two drifting out of sync — a previous hardcoded formula undercounted
	// the split-pane case by one line, leaving a stray gap above the key
	// bar even once the list body itself was padded to fill availHeight.
	preLines := strings.Count(sb.String(), "\n")
	postOverhead := 2 // ThinRule + KeyBar
	if showDetail {
		// footerDivider stands in for ThinRule in split mode (see below), so
		// only headerDivider adds an extra line here.
		postOverhead += 1 // headerDivider
	}
	availHeight := m.height - preLines - postOverhead
	if availHeight < 1 {
		availHeight = 1
	}

	// Build left column content, tracking the display line of the selected item
	var leftLines []string
	selectedDisplayLine := 0
	leftLines = append(leftLines, "")

	for gi, grpName := range groupOrder {
		if gi > 0 {
			leftLines = append(leftLines, "")
		}
		grpItems := groupMap[grpName]
		realCount := 0
		for _, e := range grpItems {
			if e.item.id != "" {
				realCount++
			}
		}
		countStr := styles.DMutedStyle.Render(fmt.Sprintf("%d", realCount))
		header := " " + styles.DMutedStyle.Render(strings.ToUpper(grpName)) + " " + countStr
		if showDetail {
			padded := header
			if pad := listWidth - lipgloss.Width(header); pad > 0 {
				padded = header + strings.Repeat(" ", pad)
			} else if pad < 0 {
				padded = truncate.String(header, uint(listWidth))
			}
			leftLines = append(leftLines, padded)
		} else {
			leftLines = append(leftLines, header)
		}

		// Adding a card to this group: the input row is inserted directly
		// below the card the cursor was on (or replaces the "+ add a card"
		// placeholder for an empty list) instead of jumping to a separate
		// screen — see renderInlineInputLine.
		isAddingHere := m.isAddingTask && strings.EqualFold(grpName, m.addTaskListName)
		insertedAddRow := false

		for _, entry := range grpItems {
			if entry.idx == selectedIdx {
				selectedDisplayLine = len(leftLines)
			}
			isSelected := entry.idx == selectedIdx
			isActiveTimer := entry.item.id != "" && entry.item.id == m.activeTimerCardID

			switch {
			case m.isRenamingTask && entry.item.id == m.renamingCardID:
				// Editing this card's title in place of its normal row.
				leftLines = append(leftLines, renderInlineInputLine(m.taskInput))
			case isAddingHere && isSelected && entry.item.id == "":
				// Empty-list placeholder becomes the new-card input directly,
				// rather than showing both.
				leftLines = append(leftLines, renderInlineInputLine(m.taskInput))
				insertedAddRow = true
			default:
				// Once the input row below takes over as the active line,
				// the card itself renders unselected — only one row should
				// carry the highlight at a time.
				addingBelow := isAddingHere && isSelected
				line := renderTaskLine(entry.item, isSelected && !addingBelow, isActiveTimer, listWidth, showDetail)
				leftLines = append(leftLines, line)
				if addingBelow {
					leftLines = append(leftLines, renderInlineInputLine(m.taskInput))
					insertedAddRow = true
				}
			}
		}
		if isAddingHere && !insertedAddRow {
			leftLines = append(leftLines, renderInlineInputLine(m.taskInput))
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

	if showDetail {
		// Vertical split rendering. The right pane stays empty (rather than
		// collapsing this whole layout) when there's nothing to preview —
		// e.g. the "+ add a card" placeholder is selected — so the column
		// widths stay stable as the cursor moves on/off it.
		dividerCol := lipgloss.NewStyle().Foreground(styles.DsignDivider).Render("│")
		// These rules sit directly below the header's ThickRule (and above
		// the KeyBar, where the non-split screens' ThinRule would be) and
		// must span the same full `width` those do — not the narrower budget
		// the detail pane's own text content happens to wrap within.
		headerDivider := " " + lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("─", listWidth-1)) +
			"┬" + lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("─", width-listWidth-1))
		footerDivider := " " + lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("─", listWidth-1)) +
			"┴" + lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("─", width-listWidth-1))

		sb.WriteString(headerDivider)
		sb.WriteString("\n")

		var detailLines []string
		if selectedItem != nil {
			detailLines = buildDetailLines(*selectedItem, width-listWidth-3)
		}
		if len(detailLines) > availHeight {
			detailLines = detailLines[:availHeight]
		}

		// Clip both columns to the viewport
		visibleLeft := leftLines[scrollTop:]
		if len(visibleLeft) > availHeight {
			visibleLeft = visibleLeft[:availHeight]
		}

		// Padded up to availHeight (not just as tall as the real content) so
		// the divider column and footerDivider/KeyBar stay pinned to the
		// bottom of the terminal even when the list (e.g. filtered down) or
		// detail pane has fewer rows than the viewport.
		maxLines := len(visibleLeft)
		if len(detailLines) > maxLines {
			maxLines = len(detailLines)
		}
		if maxLines < availHeight {
			maxLines = availHeight
		}

		for i := 0; i < maxLines; i++ {
			left := ""
			if i < len(visibleLeft) {
				left = visibleLeft[i]
			}
			right := ""
			if i < len(detailLines) {
				right = detailLines[i]
			}

			leftPadded := left
			lw := lipgloss.Width(left)
			if lw < listWidth {
				leftPadded = left + strings.Repeat(" ", listWidth-lw)
			} else if lw > listWidth {
				// A title/marker measured wider than expected (e.g. a rune-width
				// mismatch) would otherwise overflow past listWidth and soft-wrap
				// in the terminal, desyncing bubbletea's line-based redraw and
				// leaving stale content from the previous frame on screen.
				leftPadded = truncate.String(left, uint(listWidth))
			}
			row := leftPadded + dividerCol + " " + right
			if lipgloss.Width(row) > width {
				// Final safety net: whatever composed this row (left OR right
				// column) must never exceed the terminal's real width, or it
				// soft-wraps and desyncs the renderer's line-based redraw.
				// right may contain an OSC 8 hyperlink (see buildDetailLines),
				// which plain truncate.String corrupts — see truncateOSC8Safe.
				row = truncateOSC8Safe(row, width)
			}
			sb.WriteString(row + "\n")
		}
		sb.WriteString(footerDivider)
		sb.WriteString("\n")
	} else {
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
		// Pad up to availHeight so the key bar stays pinned to the bottom of
		// the terminal even when the (possibly filtered) list is shorter
		// than the viewport, rather than floating up directly below it.
		if len(visibleLines) < availHeight {
			sb.WriteString(strings.Repeat("\n", availHeight-len(visibleLines)))
		}
	}

	// In split-pane mode, footerDivider (written above) already serves as
	// this rule — writing ThinRule too would stack a second rule line right
	// under it, reading as a blank gap above the key bar.
	if !showDetail {
		sb.WriteString(common.ThinRule(width))
		sb.WriteString("\n")
	}
	if m.taskInput.Focused() {
		sb.WriteString(common.KeyBar("esc", "cancel", "enter", "save"))
	} else {
		// The cards screen is key-dense, so the bar shows only the core card
		// actions and points at "?" for the full keymap (pause, hide, rename,
		// archive, view archived, reset, skip).
		sb.WriteString(common.KeyBar("space", "start", "enter", "notes", ", .", "move", "n", "new", "?", "help"))
	}

	return common.RenderFrame(sb.String(), width, m.height)
}

func renderTaskLine(item taskListItem, isSelected, isActiveTimer bool, width int, showDetail bool) string {
	if item.id == "" {
		return renderEmptyListPlaceholder(isSelected)
	}

	due := formatTaskDue(item)
	const prefixWidth = 3 // "   " or " ▌ "

	// Mark the active-timer card in place, rather than moving it, so it's
	// identifiable at a glance without the list ever reshuffling out from
	// under the cursor.
	timerMark := ""
	timerMarkWidth := 0
	if isActiveTimer {
		timerMark = styles.DBrandStyle.Render("⏱ ")
		timerMarkWidth = 2
	}

	titleText := item.title
	if showDetail {
		maxTitle := width - prefixWidth - timerMarkWidth - 1
		if maxTitle < 1 {
			maxTitle = 1
		}
		runes := []rune(titleText)
		if len(runes) > maxTitle {
			titleText = string(runes[:maxTitle-1]) + "…"
		}
	}

	if isSelected {
		prefix := " " + styles.DBrandBold.Render("▌") + " "
		title := timerMark + styles.DTextBold.Render(titleText)
		if due != "" && !showDetail {
			rightPart := due
			padWidth := width - lipgloss.Width(prefix+title) - lipgloss.Width(rightPart) - 1
			if padWidth < 1 {
				padWidth = 1
			}
			return prefix + title + strings.Repeat(" ", padWidth) + rightPart
		}
		return prefix + title
	}

	prefix := "   "
	title := timerMark + styles.DMutedStyle.Render(titleText)
	if due != "" && !showDetail {
		rightPart := due
		padWidth := width - lipgloss.Width(prefix+title) - lipgloss.Width(rightPart) - 1
		if padWidth < 1 {
			padWidth = 1
		}
		return prefix + title + strings.Repeat(" ", padWidth) + rightPart
	}
	return prefix + title
}

// listLayout reports whether the detail pane is shown (80+ columns) and the
// width left for the card list column.
func listLayout(width int) (showDetail bool, listWidth int) {
	if width >= 80 {
		return true, width/2 - 1
	}
	return false, width - 1
}

// inlineInputWidth is the text width for the inline new-card/rename input:
// the list column minus renderInlineInputLine's 3-cell prefix and one cell
// for the cursor. Bounding it makes long titles scroll horizontally to keep
// the cursor in view, rather than running past the column and getting cut off.
func inlineInputWidth(width int) int {
	if width <= 0 {
		width = 80
	}
	_, listWidth := listLayout(width)
	return max(listWidth-4, 1)
}

// renderInlineInputLine renders the new-card/rename text input as a list
// row — styled like a selected row so it reads as the active line — instead
// of switching to a separate full-screen input.
func renderInlineInputLine(ti textinput.Model) string {
	prefix := " " + styles.DBrandBold.Render("▌") + " "
	return prefix + ti.View()
}

// renderEmptyListPlaceholder renders the selectable row shown in place of a
// list's cards when it has none, inviting 'n' to add the first one directly.
func renderEmptyListPlaceholder(isSelected bool) string {
	label := "+ add a card"
	if isSelected {
		prefix := " " + styles.DBrandBold.Render("▌") + " "
		return prefix + styles.DTextBold.Render(label)
	}
	return "   " + styles.DMutedStyle.Render(label)
}

func formatTaskDue(item taskListItem) string {
	if item.due == nil {
		return ""
	}
	now := time.Now()
	dueTime := item.due.Local()
	var dateStr string
	if dueTime.Before(now) {
		dateStr = styles.DBrandStyle.Render("⚠ " + dueTime.Format("Jan 2"))
	} else if dueTime.Before(now.AddDate(0, 0, 1)) {
		dateStr = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Render("⏰ " + dueTime.Format("3:04 PM"))
	} else {
		dateStr = styles.DMutedStyle.Render(dueTime.Format("Jan 2"))
	}
	if item.dueComplete {
		dateStr = styles.DGreenStyle.Render("✓ " + dueTime.Format("Mon"))
	}
	return dateStr
}

func buildDetailLines(item taskListItem, width int) []string {
	var lines []string
	for _, line := range wrapText(item.title, width, false) {
		lines = append(lines, styles.DTextBold.Render(line))
	}
	lines = append(lines, lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("─", width)))

	// List + due + attachment info
	listDue := styles.DMutedStyle.Render(item.description)
	if item.due != nil {
		dueStr := formatTaskDue(item)
		listDue += styles.DMutedStyle.Render(" · due ") + dueStr
	}
	if item.attachmentCount > 0 {
		noun := "attachments"
		if item.attachmentCount == 1 {
			noun = "attachment"
		}
		listDue += styles.DMutedStyle.Render(fmt.Sprintf(" · %d %s", item.attachmentCount, noun))
	}
	lines = append(lines, listDue)
	lines = append(lines, "")

	// Card description. Markdown links are cleaned to their display text
	// before wrapping — otherwise raw "[text](url)" syntax can wrap mid-link.
	// Bare URLs are hyperlinked (see wrapText's hyperlink param); the
	// resulting OSC 8 sequences stay zero-width to lipgloss/termenv but are
	// unsafe for muesli/reflow/truncate.String, which is why the row-level
	// safety net below uses truncateOSC8Safe instead.
	if item.desc != "" {
		cleaned := description.CleanMarkdownLinks(item.desc)
		for _, line := range wrapText(cleaned, width, true) {
			lines = append(lines, styles.DMutedStyle.Render(line))
		}
		lines = append(lines, "")
	}

	return lines
}

// oscHyperlinkPrefix starts every OSC 8 hyperlink sequence this file emits
// — an open with no id (oscHyperlinkOpen), an open with one (
// oscHyperlinkOpenWithID), or oscHyperlinkClose itself.
const oscHyperlinkPrefix = termenv.OSC + "8;"

// oscHyperlinkClose is the OSC 8 sequence that ends a hyperlink opened by
// oscHyperlinkOpen, with no visible name in between — matches the trailing
// half of termenv.Hyperlink's output.
const oscHyperlinkClose = oscHyperlinkPrefix + ";" + termenv.ST

// oscHyperlinkOpen is the OSC 8 sequence that starts a hyperlink targeting
// link — matches the leading half of termenv.Hyperlink's output. Used
// (instead of termenv.Hyperlink directly) when a URL's visible text has to
// be split across several wrapped lines, so the open/close markers can
// bracket the whole multi-line span rather than a single string.
func oscHyperlinkOpen(link string) string {
	return oscHyperlinkPrefix + ";" + link + termenv.ST
}

// oscHyperlinkOpenWithID is like oscHyperlinkOpen, but tags the sequence
// with OSC 8's optional "id" parameter. When several separately
// opened-and-closed spans (e.g. each wrapped line of one long URL) share the
// same id, terminals that implement this part of the spec treat them as one
// logical link — highlighting every line together on hover instead of only
// the one span the mouse is actually over.
func oscHyperlinkOpenWithID(link, id string) string {
	return oscHyperlinkPrefix + "id=" + id + ";" + link + termenv.ST
}

// isBareURL reports whether word (already whitespace-split by
// strings.Fields) looks like a clickable URL.
func isBareURL(word string) bool {
	return strings.HasPrefix(word, "http://") || strings.HasPrefix(word, "https://")
}

// splitURLTrail trims trailing sentence punctuation off a URL so it doesn't
// become part of the clickable target — mirrors
// description.HyperlinkURLs' trimming.
func splitURLTrail(word string) (url, trail string) {
	url = strings.TrimRight(word, ".,;:!?)]}'\"")
	return url, word[len(url):]
}

// hyperlinkWord wraps a URL word (that fits on one line) in an OSC 8
// hyperlink. visibleWidth is the word's cell width, unchanged by trimming
// since the trailing punctuation just moves outside the link instead of
// being dropped.
func hyperlinkWord(word string) (display string, visibleWidth int) {
	url, trail := splitURLTrail(word)
	return termenv.Hyperlink(url, url) + trail, len([]rune(word))
}

// truncateOSC8Safe is a drop-in replacement for muesli/reflow/truncate.String
// that also understands OSC 8 hyperlink sequences (see buildDetailLines).
// muesli/reflow's ANSI parser assumes every escape sequence terminates at
// the first A-Z/a-z byte, which misfires on the first letter of "https"
// inside an OSC 8 URI: it treats the rest of the URI as plain text, then
// never finds a real terminator until some later unrelated letter — usually
// dropping the hyperlink's visible name and closing sequence entirely.
// Falls back to the original function whenever s has no OSC 8 sequence,
// which is every pre-existing call site, unchanged.
func truncateOSC8Safe(s string, width int) string {
	if !strings.Contains(s, oscHyperlinkPrefix) {
		return truncate.String(s, uint(width))
	}
	if width <= 0 {
		return ""
	}

	var out strings.Builder
	curWidth := 0
	linkOpen := false  // an OSC 8 hyperlink was opened but not yet closed
	var lastSGR string // most recent non-reset SGR sequence, to close off on early truncation

	i := 0
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) {
			switch s[i+1] {
			case ']': // OSC — consume through its ST (ESC \) or BEL terminator
				j := i + 2
				for j < len(s) {
					if s[j] == '\a' {
						j++
						break
					}
					if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
						j += 2
						break
					}
					j++
				}
				seq := s[i:j]
				out.WriteString(seq)
				if seq == oscHyperlinkClose {
					linkOpen = false
				} else if strings.HasPrefix(seq, oscHyperlinkPrefix) {
					linkOpen = true
				}
				i = j
				continue
			case '[': // CSI — consume through the final byte (0x40-0x7e)
				j := i + 2
				for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
					j++
				}
				if j < len(s) {
					j++
				}
				seq := s[i:j]
				out.WriteString(seq)
				if seq == "\x1b[0m" {
					lastSGR = ""
				} else if strings.HasSuffix(seq, "m") {
					lastSGR = seq
				}
				i = j
				continue
			}
		}

		r, size := utf8.DecodeRuneInString(s[i:])
		w := runewidth.RuneWidth(r)
		if curWidth+w > width {
			if linkOpen {
				out.WriteString(oscHyperlinkClose)
			}
			if lastSGR != "" {
				out.WriteString("\x1b[0m")
			}
			return out.String()
		}
		curWidth += w
		out.WriteString(s[i : i+size])
		i += size
	}

	return out.String()
}

func wrapText(text string, width int, hyperlink bool) []string {
	if width <= 0 {
		width = 40
	}
	var lines []string
	hlID := 0 // bumped once per hard-wrapped URL, so each one gets its own OSC 8 group id
	paragraphs := strings.Split(text, "\n")
	for _, para := range paragraphs {
		para = strings.TrimRight(para, " \t")
		if para == "" {
			lines = append(lines, "")
			continue
		}
		words := strings.Fields(para)
		var cur strings.Builder
		curWidth := 0 // visible cell width of cur so far — tracked separately
		// from cur.Len() because a hyperlinked word's invisible OSC 8 bytes
		// must not count toward the line-fitting decision below.
		for _, word := range words {
			runes := []rune(word)
			isURL := hyperlink && isBareURL(word)
			// Hard-wrap a single token (a long URL, typically) that exceeds
			// the width across as many lines as it needs, instead of
			// truncating it with an ellipsis — losing the tail of a URL
			// makes it useless, whereas wrapping keeps the full text intact
			// and readable.
			if len(runes) > width {
				if cur.Len() > 0 {
					lines = append(lines, cur.String())
					cur.Reset()
					curWidth = 0
				}
				if isURL {
					// Unlike the description screen (a single column, where
					// a hyperlink can safely stay open across an embedded
					// newline), this pane interleaves each physical line
					// with independent, unrelated left-column content (see
					// task_screen.go's row-building loop). Leaving a
					// hyperlink open past a newline here means every
					// left-column row printed before the matching close is
					// swept into the still-open link too — e.g. an unrelated
					// card title underlined along with the URL. So each
					// wrapped line gets its own self-contained open+close
					// pair instead — tagged with a shared id (see
					// oscHyperlinkOpenWithID) so a terminal that implements
					// that part of the OSC 8 spec still highlights every
					// line together on hover, even though each is opened
					// and closed independently.
					hlID++
					id := fmt.Sprintf("fora-hl-%d", hlID)
					url, trail := splitURLTrail(word)
					urlRunes := []rune(url)
					for len(urlRunes) > width {
						chunk := string(urlRunes[:width])
						lines = append(lines, oscHyperlinkOpenWithID(url, id)+chunk+oscHyperlinkClose)
						urlRunes = urlRunes[width:]
					}
					cur.WriteString(oscHyperlinkOpenWithID(url, id))
					cur.WriteString(string(urlRunes))
					cur.WriteString(oscHyperlinkClose)
					cur.WriteString(trail)
					curWidth = len(urlRunes) + len([]rune(trail))
				} else {
					for len(runes) > width {
						lines = append(lines, string(runes[:width]))
						runes = runes[width:]
					}
					cur.WriteString(string(runes))
					curWidth = len(runes)
				}
				continue
			}
			display := word
			visibleWidth := len(runes)
			if isURL {
				display, visibleWidth = hyperlinkWord(word)
			}
			if cur.Len() == 0 {
				cur.WriteString(display)
				curWidth = visibleWidth
			} else if curWidth+1+visibleWidth <= width {
				cur.WriteString(" ")
				cur.WriteString(display)
				curWidth += 1 + visibleWidth
			} else {
				lines = append(lines, cur.String())
				cur.Reset()
				cur.WriteString(display)
				curWidth = visibleWidth
			}
		}
		if cur.Len() > 0 {
			lines = append(lines, cur.String())
		}
	}
	return lines
}

// getListPosition returns a list's position in the board's real order. Every
// list not in listPositions (the real board order isn't known yet, e.g.
// rendering cached cards before the board's lists have been fetched) shares
// the same fallback position — deliberately not a name-based guess, since
// that would assume a particular Kanban naming convention. Sharing one
// fallback position, combined with the stable sort callers use, just
// preserves those lists' original relative order until the real order
// arrives moments later from the fetch.
func getListPosition(listName string, listPositions map[string]int) int {
	lowerName := strings.ToLower(listName)
	if pos, exists := listPositions[lowerName]; exists {
		return pos
	}
	return 1000
}

func buildListNameToID(lists []*trello.List) map[string]string {
	m := make(map[string]string)
	for _, l := range lists {
		if l.ID != "" {
			m[l.Name] = l.ID
		}
	}
	return m
}

func boardListNames(lists []*trello.List) []string {
	names := make([]string, len(lists))
	for i, l := range lists {
		names[i] = l.Name
	}
	return names
}

// selectItemByID moves the list's cursor to the item with the given card ID
// so the on-screen selection follows a card into its new list after a move,
// instead of staying at its old numeric index (which now points at whatever
// card ended up there after the items were re-sorted).
// selectItemByID reports whether cardID was found and selected.
func selectItemByID(tasksList *list.Model, items []list.Item, cardID string) bool {
	for i, item := range items {
		if ti, ok := item.(taskListItem); ok && ti.id == cardID {
			tasksList.Select(i)
			return true
		}
	}
	return false
}

// selectFirstCardInList moves the list's cursor to the first item (in flat
// slice order) whose list name matches listName, case-insensitively. Returns
// false without changing selection if no such item exists.
func selectFirstCardInList(tasksList *list.Model, items []list.Item, listName string) bool {
	for i, item := range items {
		if ti, ok := item.(taskListItem); ok && strings.EqualFold(ti.description, listName) {
			tasksList.Select(i)
			return true
		}
	}
	return false
}

// restoreCursorSelection restores the cursor to the last-known (listName,
// cardID) position — generically, for any board's list names, rather than
// assuming a conventionally-named list to focus: if that card still exists,
// select it; else if that list still has any row (a real card or its
// empty-list placeholder), select its first one; else fall back to whatever
// is first overall.
func restoreCursorSelection(tasksList *list.Model, items []list.Item, listName, cardID string) {
	if cardID != "" && selectItemByID(tasksList, items, cardID) {
		return
	}
	if listName != "" && selectFirstCardInList(tasksList, items, listName) {
		return
	}
	if len(items) > 0 {
		tasksList.Select(0)
	}
}

// setItemsSync sets tasksList's items and, if a filter is currently
// applied, immediately resolves the list's own async re-filter Cmd inline
// instead of leaving it for bubbletea's runtime to run on a later tick.
// SetItems() clears the list's matched-items cache the moment it's called
// but only recomputes it via that Cmd — without resolving it here, View()
// would render from an empty VisibleItems() (every group reading as
// having no cards) for one real, visible frame between this call and the
// Cmd's result actually landing.
func setItemsSync(tasksList *list.Model, items []list.Item) {
	cmd := tasksList.SetItems(items)
	if cmd == nil {
		return
	}
	if msg := cmd(); msg != nil {
		*tasksList, _ = tasksList.Update(msg)
	}
}

// beginAddTask opens the inline new-card input, targeting listName. It
// renders as a row directly below the card the cursor was on (see
// renderInlineInputLine), not a separate screen. anchorCardID is that card's
// ID, used at submission time (see findAdjacentCardPos) to place the created
// card right after it instead of it snapping to the top of the list; empty
// when the cursor was on the empty-list placeholder, where there's nothing
// to anchor to. Shared by the "n" key and by Enter/space on a list's "+ add
// a card" placeholder.
func (m *taskScreenModel) beginAddTask(listName, anchorCardID string) tea.Cmd {
	m.isAddingTask = true
	m.addTaskListName = listName
	m.addTaskAnchorCardID = anchorCardID
	m.taskInput.Placeholder = "Card title…"
	m.taskInput.SetValue("")
	return m.taskInput.Focus()
}

// findAdjacentCardPos looks up anchorID in items — already sorted and
// grouped by list, per cardsToItems — and returns a Trello position that
// would place a new card immediately after it in this screen's display
// order (newest-first, i.e. descending pos), so a card created at the
// cursor lands where it was typed instead of jumping to the top of the
// list. ok is false when anchorID is empty or not found (e.g. the cursor
// was on the "+ add a card" placeholder), in which case the caller should
// let the API pick a default position.
func findAdjacentCardPos(items []list.Item, anchorID string) (pos float64, ok bool) {
	if anchorID == "" {
		return 0, false
	}
	for i, it := range items {
		anchor, isAnchor := it.(taskListItem)
		if !isAnchor || anchor.id != anchorID {
			continue
		}
		if i+1 < len(items) {
			if below, isBelow := items[i+1].(taskListItem); isBelow && below.id != "" && strings.EqualFold(below.description, anchor.description) {
				return (anchor.pos + below.pos) / 2, true
			}
		}
		// Last real card in the list — halve toward zero rather than
		// guessing a fixed offset, since Trello positions are arbitrary
		// positive floats with no fixed spacing to assume.
		return anchor.pos / 2, true
	}
	return 0, false
}

// insertIndexFor returns the flat index at which a newly created card
// should be optimistically inserted: right after anchorID if it's still
// present, otherwise at the front of listName's block (e.g. it was created
// from that list's empty-list placeholder), or at the very end if listName
// has no block yet.
func insertIndexFor(items []list.Item, anchorID, listName string) int {
	if anchorID != "" {
		for i, it := range items {
			if ti, ok := it.(taskListItem); ok && ti.id == anchorID {
				return i + 1
			}
		}
	}
	for i, it := range items {
		if ti, ok := it.(taskListItem); ok && strings.EqualFold(ti.description, listName) {
			return i
		}
	}
	return len(items)
}

// restoreSelection restores the cursor to (listName, cardID) against the
// list's current VisibleItems(). Must run after setItemsSync (not bare
// SetItems()), since VisibleItems() only reflects the new items — rather
// than a stale or momentarily-empty filtered set — once any pending
// re-filter has actually been resolved.
func (m *taskScreenModel) restoreSelection(listName, cardID string) {
	restoreCursorSelection(&m.tasksList, m.tasksList.VisibleItems(), listName, cardID)
}

// jumpPage moves the cursor by one page (PerPage items) in the given
// direction (-1 up, +1 down), clamped to the list's real boundaries.
// Replaces bubbles/list's own PrevPage/NextPage handling, which advances an
// internal Paginator.Page clamped to [0, TotalPages-1] but leaves the
// cursor at its prior within-page offset once clamped — so repeatedly
// paging up/down can get stuck short of the very first/last item instead
// of landing on it.
func (m *taskScreenModel) jumpPage(dir int) {
	items := m.tasksList.Items()
	if len(items) == 0 {
		return
	}
	perPage := m.tasksList.Paginator.PerPage
	if perPage < 1 {
		perPage = 1
	}
	newIdx := m.tasksList.Index() + dir*perPage
	if newIdx < 0 {
		newIdx = 0
	}
	if newIdx > len(items)-1 {
		newIdx = len(items) - 1
	}
	m.tasksList.Select(newIdx)
}

// cacheCursorIfMoved persists the cursor's current (list, card) position if
// it's changed since the last call, so the next cold open can restore it
// exactly. Shared by every cursor-moving code path — the generic fallback
// at the end of Update() (j/k, arrow keys, mouse wheel, filtering, ...) and
// jumpPage, which returns early and so skips that fallback.
func (m *taskScreenModel) cacheCursorIfMoved() tea.Cmd {
	idx := m.tasksList.Index()
	if idx == m.lastSelectedIdx {
		return nil
	}
	m.lastSelectedIdx = idx
	if ti, ok := m.tasksList.SelectedItem().(taskListItem); ok {
		return cache.CacheCursorPosition(ti.description, ti.id)
	}
	return nil
}

// currentSelectionAnchor returns the currently selected card's (listName,
// cardID), to be re-applied with restoreSelection after items are swapped
// out from under the cursor (a fetch/move confirmation landing, etc.) — so
// the cursor follows wherever the user has actually navigated to since
// dispatching that request, rather than snapping back to whatever card the
// request happened to be about. Both are empty if nothing's selected; the
// "+ add a card" placeholder has no card ID, so it anchors by list name
// alone.
func (m *taskScreenModel) currentSelectionAnchor() (listName, cardID string) {
	if ti, ok := m.tasksList.SelectedItem().(taskListItem); ok {
		return ti.description, ti.id
	}
	return "", ""
}

// removeItemByID returns items with the card matching cardID removed. If
// that leaves its list with no cards, an empty-list placeholder is inserted
// so the list stays selectable (e.g. archiving the last card in a list).
func removeItemByID(items []list.Item, cardID string, boardListOrder []string) []list.Item {
	result := make([]list.Item, 0, len(items))
	for _, item := range items {
		if ti, ok := item.(taskListItem); ok && ti.id == cardID {
			continue
		}
		result = append(result, item)
	}
	return normalizeEmptyListPlaceholders(result, boardListOrder)
}

// updateItemTitle updates the title of a single card in the item slice without re-sorting.
func updateItemTitle(items []list.Item, cardID, newTitle string) []list.Item {
	updated := make([]list.Item, len(items))
	for i, item := range items {
		if ti, ok := item.(taskListItem); ok && ti.id == cardID {
			ti.title = newTitle
			updated[i] = ti
		} else {
			updated[i] = item
		}
	}
	return updated
}

// replaceItemByID replaces the item with id oldID with newItem in place,
// preserving its position. replaced is false (and items is unchanged) if no
// such item was found.
func replaceItemByID(items []list.Item, oldID string, newItem taskListItem) (result []list.Item, replaced bool) {
	result = make([]list.Item, len(items))
	for i, item := range items {
		if ti, ok := item.(taskListItem); ok && ti.id == oldID {
			result[i] = newItem
			replaced = true
			continue
		}
		result[i] = item
	}
	return result, replaced
}

// updateItemListName updates the description (list name) of a single card and
// relocates it next to the other cards already in that list, so the card's old
// (stale) index doesn't drag its new group's on-screen position along with it.
// The old list gets an empty-list placeholder if this was its last card, and
// any stale placeholder in the destination list is dropped.
// updateItemListName moves the card matching cardID to newListName, placing
// it at the front of that list's block if atEnd is false (moving to the
// next list — surfaces it immediately, matching where it lands in Trello)
// or at the back if atEnd is true (moving to the previous list — reads
// like "sending it back", not cutting in front of what's already there).
func updateItemListName(items []list.Item, cardID, newListName string, boardListOrder []string, atEnd bool) []list.Item {
	var moved taskListItem
	found := false
	remaining := make([]list.Item, 0, len(items))
	for _, item := range items {
		if ti, ok := item.(taskListItem); ok && ti.id == cardID {
			ti.description = newListName
			moved = ti
			found = true
			continue
		}
		remaining = append(remaining, item)
	}
	if !found {
		return items
	}

	insertAt := len(remaining)
	anchored := false
	for i, item := range remaining {
		ti, ok := item.(taskListItem)
		if !ok || !strings.EqualFold(ti.description, newListName) {
			continue
		}
		anchored = true
		if atEnd {
			insertAt = i + 1
			continue
		}
		insertAt = i
		break
	}
	// No item (real or placeholder) belongs to newListName to anchor
	// against — e.g. the card being moved was the only one there, so
	// removing it above left nothing behind. Falling through to the
	// "insertAt := len(remaining)" default would strand the card at the
	// very end of the ENTIRE array, past every later list, not just its
	// own. Anchor to the target list's board position instead: insert
	// right before the first item belonging to a later list.
	if !anchored {
		listPositions := make(map[string]int, len(boardListOrder))
		for i, name := range boardListOrder {
			listPositions[strings.ToLower(name)] = i
		}
		if targetPos, ok := listPositions[strings.ToLower(newListName)]; ok {
			for i, item := range remaining {
				ti, ok := item.(taskListItem)
				if !ok {
					continue
				}
				if pos, known := listPositions[strings.ToLower(ti.description)]; known && pos > targetPos {
					insertAt = i
					break
				}
			}
		}
	}

	result := make([]list.Item, 0, len(items))
	result = append(result, remaining[:insertAt]...)
	result = append(result, moved)
	result = append(result, remaining[insertAt:]...)
	return normalizeEmptyListPlaceholders(result, boardListOrder)
}

// getAdjacentListNames returns the previous and next list names relative to currentListName
// using the authoritative Trello board order.
func getAdjacentListNames(boardListOrder []string, currentListName string) (prev, next string) {
	for i, name := range boardListOrder {
		if strings.EqualFold(name, currentListName) {
			if i > 0 {
				prev = boardListOrder[i-1]
			}
			if i < len(boardListOrder)-1 {
				next = boardListOrder[i+1]
			}
			return
		}
	}
	return
}

// cardsToItems sorts cards and converts them to list items.
// Mirror card names should already be resolved before calling this.
func cardsToItems(cards []*trello.Card, boardListOrder []string) []list.Item {
	sortedCards := sortCardsByList(cards, boardListOrder)
	items := make([]list.Item, 0, len(sortedCards))
	for _, card := range sortedCards {
		items = append(items, taskListItem{
			id:              card.ID,
			title:           stripInvisibleRunes(card.Name),
			description:     card.List.Name,
			desc:            stripInvisibleRunes(card.Desc),
			due:             card.Due,
			dueComplete:     card.DueComplete,
			attachmentCount: card.Badges.Attachments,
			pos:             card.Pos,
		})
	}
	return withEmptyListPlaceholders(items, boardListOrder)
}

// emptyListPlaceholder is the selectable stand-in row for a list with no
// cards. Its id is deliberately empty — every card-mutating action (move,
// rename, archive, open) already guards on that, or is guarded here, so a
// placeholder can never be treated as a real card.
func emptyListPlaceholder(listName string) taskListItem {
	return taskListItem{title: "+ add a card", description: listName}
}

// withEmptyListPlaceholders inserts one emptyListPlaceholder for every board
// list that has no cards among items, so the cursor (and 'n') can target an
// empty list directly. items must already be sorted/grouped by list in
// boardListOrder position (as cardsToItems produces); groups for lists not
// in boardListOrder (unknown/new lists) are left as-is, appended at the end.
func withEmptyListPlaceholders(items []list.Item, boardListOrder []string) []list.Item {
	if len(boardListOrder) == 0 {
		return items
	}

	hasCards := make(map[string]bool, len(boardListOrder))
	for _, it := range items {
		if ti, ok := it.(taskListItem); ok {
			hasCards[strings.ToLower(ti.description)] = true
		}
	}

	result := make([]list.Item, 0, len(items)+len(boardListOrder))
	i := 0
	for _, name := range boardListOrder {
		lower := strings.ToLower(name)
		if !hasCards[lower] {
			result = append(result, emptyListPlaceholder(name))
			continue
		}
		for i < len(items) {
			ti, ok := items[i].(taskListItem)
			if !ok || !strings.EqualFold(ti.description, name) {
				break
			}
			result = append(result, items[i])
			i++
		}
	}
	// Cards whose list isn't in boardListOrder (unknown/new list) — keep
	// their existing relative order, appended at the end.
	for ; i < len(items); i++ {
		result = append(result, items[i])
	}
	return result
}

// normalizeEmptyListPlaceholders rebuilds empty-list placeholder rows from
// scratch against items, which may already contain stale placeholders (e.g.
// from a previous render). Used after a local, non-refetching items mutation
// — move or archive — so a list's placeholder appears/disappears immediately
// instead of waiting for the next full board fetch to reconcile it.
func normalizeEmptyListPlaceholders(items []list.Item, boardListOrder []string) []list.Item {
	if len(boardListOrder) == 0 {
		return items
	}
	realItems := make([]list.Item, 0, len(items))
	for _, it := range items {
		if ti, ok := it.(taskListItem); ok && ti.id == "" {
			continue // stale placeholder; recomputed below
		}
		realItems = append(realItems, it)
	}
	return withEmptyListPlaceholders(realItems, boardListOrder)
}

// stripInvisibleRunes removes zero-width/formatting characters (Unicode category Cf,
// e.g. ZWNJ/ZWJ often left behind by pasted rich-text links) from card text. Different
// width-measurement code paths (our own padding math vs the terminal renderer's) can
// disagree about how wide these characters are, which desyncs line-based redraws and
// leaves stale content on screen.
func stripInvisibleRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

// sortCardsByList sorts cards by their list's board position (see
// getListPosition), with newest cards at the top within each list.
func sortCardsByList(cards []*trello.Card, boardListOrder []string) []*trello.Card {
	listPositions := make(map[string]int, len(boardListOrder))
	for i, name := range boardListOrder {
		listPositions[strings.ToLower(name)] = i
	}

	sortedCards := make([]*trello.Card, len(cards))
	copy(sortedCards, cards)

	sort.SliceStable(sortedCards, func(i, j int) bool {
		listI := strings.ToLower(sortedCards[i].List.Name)
		listJ := strings.ToLower(sortedCards[j].List.Name)

		posI := getListPosition(listI, listPositions)
		posJ := getListPosition(listJ, listPositions)

		// Sort by list position first
		if posI != posJ {
			return posI < posJ
		}

		// Within the same list, sort by card position in descending order (newest first)
		return sortedCards[i].Pos > sortedCards[j].Pos
	})

	return sortedCards
}
