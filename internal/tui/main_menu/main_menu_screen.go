package main_menu

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/activity"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/internal/tui/select_board"
	"github.com/kelvinluime/fora/internal/tui/select_task"
	"github.com/kelvinluime/fora/internal/tui/settings"
	"github.com/kelvinluime/fora/styles"
)

type mainMenuListItem struct {
	id          string
	title       string
	description string
}

func (i mainMenuListItem) ID() string {
	return i.id
}

func (i mainMenuListItem) Title() string {
	return i.title
}

func (i mainMenuListItem) Description() string {
	return i.description
}

func (i mainMenuListItem) FilterValue() string {
	return i.title
}

type mainMenuScreenModel struct {
	mainMenuList                  list.Model
	delegateKeys                  *delegateKeyMap
	help                          help.Model
	spinner                       spinner.Model
	isCreatingAppFolderIfNotExist bool
	isCreateSqlTablesIfNotExist   bool
	isPreCachingCards             bool
	appInitialized                bool // set once the app folder/DB bootstrap has
	// succeeded, so PopScreen's re-Init (it re-Inits any screen it reveals,
	// not just freshly pushed ones) doesn't redundantly redo it and briefly
	// re-flash the "Initializing local database..." loading state.
	currentBoardTitle string
	cardCount         int
	doingCount        int
	weeklyGoal        int
	weeklyCompleted   int
	dailyCompleted    int
	currentStreak     int
	yearTotal         int
	width             int
	height            int
	showHelp          bool // "?" toggles a full-screen keymap overlay; any key closes it
}

func NewMainMenuScreen() mainMenuScreenModel {
	var (
		delegateKeys         = newDelegateKeyMap()
		mainMenuListDelegate = newItemDelegate(delegateKeys)
		mainMenuList         = list.New(make([]list.Item, 0), mainMenuListDelegate, 0, 0)
		s                    = spinner.New(spinner.WithSpinner(spinner.Line))
	)

	mainMenuList.InsertItem(0, mainMenuListItem{
		id:    "0",
		title: "🚀 Work on a Task",
	})
	mainMenuList.InsertItem(1, mainMenuListItem{
		id:    "1",
		title: "📋 Select Board",
	})
	mainMenuList.InsertItem(2, mainMenuListItem{
		id:    "2",
		title: "📊 Activity",
	})
	mainMenuList.InsertItem(3, mainMenuListItem{
		id:    "3",
		title: "💻 Settings",
	})

	mainMenuList.Title = "Main Menu"
	mainMenuList.Styles.TitleBar = mainMenuList.Styles.TitleBar.PaddingLeft(0)
	mainMenuList.Styles.PaginationStyle = mainMenuList.Styles.PaginationStyle.PaddingLeft(0)
	mainMenuList.Styles.HelpStyle = mainMenuList.Styles.HelpStyle.PaddingLeft(0)
	mainMenuList.SetShowStatusBar(false)
	mainMenuList.StatusMessageLifetime = 5 * time.Second
	mainMenuList.SetFilteringEnabled(false)
	mainMenuList.SetShowFilter(false)

	m := mainMenuScreenModel{
		mainMenuList:      mainMenuList,
		help:              help.New(),
		delegateKeys:      delegateKeys,
		spinner:           s,
		isPreCachingCards: true,
	}

	// Synchronous local bootstrap (filesystem + SQLite, no network) so the
	// screen shows the real menu on its very first render instead of the
	// "Initializing..." loading state — that only takes measurable time on a
	// genuinely fresh install; every later launch it's already done. On
	// failure here, Init() below falls back to the async path, which shows
	// the loading state and surfaces a proper error if it fails again.
	if err := config.CreateConfigFileIfNotExist(); err == nil {
		if err := db.CreateTablesIfNotExist(); err == nil {
			m.appInitialized = true
		}
	}
	if !m.appInitialized {
		// Only the fallback path shows the loading state; the async retry in
		// Init() below will clear it once it resolves.
		m.isCreatingAppFolderIfNotExist = true
	}

	// Synchronous local reads (SQLite, no network) so the weekly progress
	// bar and cached board title show real values on the very first render
	// instead of zeros/blank for a moment. The async dispatches in Init()
	// below still run afterward — getCurrentBoardTitle() hits Trello to
	// refresh the title, and fetchWeeklyProgress() is kept as a correction
	// pass in case a focus session completes while this screen is open.
	if title, err := cache.QueryCachedBoardTitleSync(); err == nil {
		m.currentBoardTitle = title
	}
	if progress := fetchWeeklyProgressSync(); progress.err == nil {
		m.weeklyGoal = progress.goal
		m.weeklyCompleted = progress.completed
		m.dailyCompleted = progress.dailyCompleted
		m.currentStreak = progress.currentStreak
		m.yearTotal = progress.yearTotal
	}

	// Synchronous terminal size read (same syscall tea.WindowSize() uses
	// internally) so the screen lays out correctly on its very first render
	// instead of a blank frame for one cycle until the async WindowSizeMsg
	// arrives.
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		m.width = w
		m.height = h
		m.mainMenuList.SetSize(w, h)
	}

	return m
}

func (m mainMenuScreenModel) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0)
	cmds = append(cmds, tea.SetWindowTitle("Fora"))
	cmds = append(cmds, m.spinner.Tick)
	cmds = append(cmds, cache.QueryCachedBoardTitle())
	if !m.appInitialized {
		cmds = append(cmds, createAppFolderIfNotExist())
	}
	cmds = append(cmds, tea.WindowSize())
	cmds = append(cmds, fetchWeeklyProgress())
	cmds = append(cmds, preCacheCards())
	return tea.Batch(cmds...)
}

func (m mainMenuScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.mainMenuList.SetSize(msg.Width, msg.Height)
	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		}
	case session.TickMsg:
		// Global session advanced/changed — re-render the header timer.
		return m, nil
	case tea.KeyMsg:
		// Help overlay swallows every key; any key closes it (ctrl+c still quits).
		if m.showHelp {
			if msg.Type == tea.KeyCtrlC {
				return m, tea.Quit
			}
			m.showHelp = false
			return m, nil
		}
		if key.Matches(msg, m.delegateKeys.quit) {
			return m, tea.Quit
		}
		// Number keys jump directly to menu items
		switch msg.String() {
		case "?":
			m.showHelp = true
			return m, nil
		case "i":
			common.ToggleHide()
			return m, nil
		case "1":
			m.mainMenuList.Select(0)
			return m, nil
		case "2":
			m.mainMenuList.Select(1)
			return m, nil
		case "3":
			m.mainMenuList.Select(2)
			return m, nil
		case "4":
			m.mainMenuList.Select(3)
			return m, nil
		}
	case spinner.TickMsg:
		if m.isCreatingAppFolderIfNotExist || m.isCreateSqlTablesIfNotExist || m.isPreCachingCards {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			cmds = append(cmds, cmd)
		}
	case chooseMenuItemMessage:
		switch msg.itemID {
		case "0":
			return tui.RootScreen.PushScreen(m, select_task.NewTaskScreen())
		case "1":
			return tui.RootScreen.PushScreen(m, select_board.NewSelectBoardScreen())
		case "2":
			return tui.RootScreen.PushScreen(m, activity.NewActivityScreen())
		case "3":
			return tui.RootScreen.PushScreen(m, settings.NewSettingsScreen())
		default:
			return tui.RootScreen.PushScreen(m, select_board.NewSelectBoardScreen())
		}
	case cache.QueryCachedBoardTitleMessage:
		if msg.Err == nil {
			m.currentBoardTitle = msg.Title
			m.updateWorkOnTaskTitle()
		}

		cmds = append(cmds, getCurrentBoardTitle())
	case cache.CacheBoardTitleMessage:
		if msg.Err != nil {
			return m, m.mainMenuList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

	case getCurrentBoardTitleMessage:
		if msg.err == nil {
			m.currentBoardTitle = msg.title
			m.updateWorkOnTaskTitle()
			cmds = append(cmds, cache.CacheBoardTitle(msg.title))
		}

	case createAppFolderIfNotExistMessage:
		m.isCreatingAppFolderIfNotExist = false
		if msg.err != nil {
			return m, m.mainMenuList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.isCreateSqlTablesIfNotExist = true
		cmds = append(cmds, createSqlTablesIfNotExist())
	case createSqlTablesIfNotExistMessage:
		m.isCreateSqlTablesIfNotExist = false

		if msg.err != nil {
			return m, m.mainMenuList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error()))
		}

		m.appInitialized = true
		cmds = append(cmds, fetchMondayCommitment())
	case mondayCommitmentMessage:
		if msg.show {
			return tui.RootScreen.PushScreen(m, NewMondayCommitmentScreen(msg.lastWeekSessions, msg.weeklyGoal, msg.currentWeek))
		}
	case preCacheCardsMessage:
		if msg.err == nil && len(msg.cards) > 0 {
			m.cardCount = len(msg.cards)
			m.doingCount = 0
			for _, card := range msg.cards {
				if card.List != nil && strings.EqualFold(card.List.Name, "doing") {
					m.doingCount++
				}
			}
			cmds = append(cmds, cache.CacheCards(msg.cards))
		} else {
			m.isPreCachingCards = false
		}
	case cache.CacheCardsMessage:
		m.isPreCachingCards = false
	case weeklyProgressMessage:
		if msg.err == nil {
			m.weeklyGoal = msg.goal
			m.weeklyCompleted = msg.completed
			m.dailyCompleted = msg.dailyCompleted
			m.currentStreak = msg.currentStreak
			m.yearTotal = msg.yearTotal
		}
	}

	if m.isCreateSqlTablesIfNotExist || m.isCreatingAppFolderIfNotExist || m.isPreCachingCards {
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)
	}

	newMainMenuList, cmd := m.mainMenuList.Update(msg)
	m.mainMenuList = newMainMenuList
	cmds = append(cmds, cmd)
	return m, tea.Batch(cmds...)
}

func (m *mainMenuScreenModel) updateWorkOnTaskTitle() {
	// no-op: board title is visible on the task screen
}

func (m mainMenuScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}

	if m.showHelp {
		return m.helpView(width)
	}

	var sb strings.Builder

	// Loading states
	if m.isCreatingAppFolderIfNotExist || m.isCreateSqlTablesIfNotExist {
		label := "Initializing app folder..."
		if m.isCreateSqlTablesIfNotExist {
			label = "Initializing local database..."
		}
		right := common.BoardCrumbFor(m.currentBoardTitle)
		sb.WriteString(common.Header("menu", right, width))
		sb.WriteString("\n\n")
		sb.WriteString(fmt.Sprintf(" %s %s\n", m.spinner.View(), label))
		return common.RenderFrame(sb.String(), width, m.height)
	}

	// Right side of header: optional timer + board + fixed-width spinner slot
	timerStr := common.ActiveTimerStr()
	spinnerSlot := "  "
	if m.isPreCachingCards {
		spinnerSlot = " " + m.spinner.View()
	}
	boardStr := ""
	if m.currentBoardTitle != "" {
		boardStr = common.BoardCrumbFor(m.currentBoardTitle) + spinnerSlot
	}
	rightHeader := timerStr
	if timerStr != "" && boardStr != "" {
		rightHeader = timerStr + " " + boardStr
	} else {
		rightHeader = timerStr + boardStr
	}
	sb.WriteString(common.Header("menu", rightHeader, width))
	sb.WriteString("\n")

	// Weekly progress section
	sb.WriteString("\n")
	sb.WriteString(" " + styles.DMutedStyle.Render("THIS WEEK"))
	sb.WriteString("\n")
	sb.WriteString(renderNewWeeklyProgress(m.weeklyCompleted, m.weeklyGoal, m.dailyCompleted, width))
	sb.WriteString("\n")
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")

	// Menu items
	selected := m.mainMenuList.Index()
	items := []struct {
		num      string
		label    string
		subtitle string
	}{
		{"1", "WORK ON A TASK", menuSubtitleTask(m)},
		{"2", "SELECT BOARD", "switch Trello board"},
		{"3", "ACTIVITY", menuSubtitleActivity(m)},
		{"4", "SETTINGS", menuSubtitleSettings()},
	}

	sb.WriteString("\n")
	for i, item := range items {
		var prefix string
		if i == selected {
			prefix = " " + styles.DBrandBold.Render("▌") + " " + styles.DBrandBold.Render(item.num) + "  "
			sb.WriteString(prefix)
			sb.WriteString(styles.DTextBold.Render(item.label))
		} else {
			prefix = "   " + styles.DMutedStyle.Render(item.num) + "  "
			sb.WriteString(prefix)
			sb.WriteString(styles.DMutedStyle.Render(item.label))
		}
		if item.subtitle != "" {
			subtitlePad := 20 - len(item.label)
			if subtitlePad < 2 {
				subtitlePad = 2
			}
			// A narrow terminal can't fit the subtitle after the label —
			// clamp it (or drop it entirely) instead of overflowing the row
			// and wrapping onto the next line.
			avail := width - lipgloss.Width(prefix) - len(item.label) - subtitlePad
			if subtitle := common.ClampToWidth(item.subtitle, avail); subtitle != "" {
				sb.WriteString(strings.Repeat(" ", subtitlePad))
				sb.WriteString(styles.DMutedStyle.Render(subtitle))
			}
		}
		sb.WriteString("\n")
	}

	// Calculate filler to pin key bar to bottom
	content := sb.String()
	contentLines := strings.Count(content, "\n")
	keyBarLines := 2 // thin rule + key bar
	filler := m.height - contentLines - keyBarLines
	if filler > 0 {
		sb.WriteString(strings.Repeat("\n", filler))
	}

	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	// Core moves only; everything else (session controls, hide) lives in the
	// "?" overlay so the bar reads the same as every other screen.
	sb.WriteString(common.KeyBar("↑↓", "move", "enter", "open", "1-4", "jump", "q", "quit", "?", "help"))

	return common.RenderFrame(sb.String(), width, m.height)
}

// helpView renders the full menu keymap, shown while showHelp is set and
// dismissed by any key (handled in Update). The footer bar hints the common
// keys; this is where the rest are discoverable.
func (m mainMenuScreenModel) helpView(width int) string {
	sections := []common.HelpSection{
		{Title: "Navigation", Rows: [][2]string{
			{"↑ ↓", "move"},
			{"enter", "open"},
			{"1-4", "jump to item"},
			{"q", "quit"},
		}},
		{Title: "Session", Rows: [][2]string{
			{"i", "hide / show"},
		}},
	}
	return common.HelpOverlay("Menu", sections, width, m.height)
}

func menuSubtitleTask(m mainMenuScreenModel) string {
	return common.HideName(m.currentBoardTitle)
}

func menuSubtitleActivity(m mainMenuScreenModel) string {
	if m.currentStreak > 0 && m.yearTotal > 0 {
		return fmt.Sprintf("%d-day streak · %d sessions this year", m.currentStreak, m.yearTotal)
	}
	if m.yearTotal > 0 {
		return fmt.Sprintf("%d sessions this year", m.yearTotal)
	}
	return ""
}

func menuSubtitleSettings() string {
	focusMin, _ := config.GetFocusTimerDuration()
	breakMin, _ := config.GetBreakTimerDuration()
	weeklyGoal, _ := config.GetWeeklyGoal()
	return fmt.Sprintf("%d / %d min · weekly goal %d", focusMin, breakMin, weeklyGoal)
}

func renderNewWeeklyProgress(completed, goal, dailyCompleted, width int) string {
	if goal <= 0 {
		goal = 20
	}
	const barWidth = 30
	filled := completed * barWidth / goal
	if filled > barWidth {
		filled = barWidth
	}
	pct := completed * 100 / goal

	filledStr := styles.DBrandStyle.Render(strings.Repeat("█", filled))
	emptyStr := lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("░", barWidth-filled))

	dailyGoal := goal / 5
	if dailyGoal < 1 {
		dailyGoal = 1
	}
	extra := fmt.Sprintf("  ·  %d today, daily goal %d", dailyCompleted, dailyGoal)

	line := fmt.Sprintf(" %s%s  %s  %s%s",
		filledStr, emptyStr,
		styles.DTextBold.Render(fmt.Sprintf("%d / %d sessions", completed, goal)),
		styles.DMutedStyle.Render(fmt.Sprintf("%d%%", pct)),
		styles.DMutedStyle.Render(extra),
	)
	// The bar plus every stat after it is a fixed-width line — clamp it so a
	// narrow terminal drops the trailing stats instead of wrapping the row.
	return common.ClampToWidth(line, width)
}
