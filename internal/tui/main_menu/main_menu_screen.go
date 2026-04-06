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
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/activity"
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
	currentBoardTitle             string
	weeklyGoal                    int
	weeklyCompleted               int
}

func NewMainMenuScreen() mainMenuScreenModel {
	var (
		delegateKeys         = newDelegateKeyMap()
		mainMenuListDelegate = newItemDelegate(delegateKeys)
		mainMenuList         = list.New(make([]list.Item, 0), mainMenuListDelegate, 0, 0)
		s                    = spinner.New()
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
		title: "💻 Settings",
	})
	mainMenuList.InsertItem(3, mainMenuListItem{
		id:    "3",
		title: "📊 Activity",
	})

	mainMenuList.Title = "Main Menu"
	mainMenuList.Styles.TitleBar = mainMenuList.Styles.TitleBar.PaddingLeft(0)
	mainMenuList.Styles.PaginationStyle = mainMenuList.Styles.PaginationStyle.PaddingLeft(0)
	mainMenuList.Styles.HelpStyle = mainMenuList.Styles.HelpStyle.PaddingLeft(0)
	mainMenuList.SetShowStatusBar(false)
	mainMenuList.StatusMessageLifetime = 5 * time.Second
	mainMenuList.SetFilteringEnabled(false)
	mainMenuList.SetShowFilter(false)

	return mainMenuScreenModel{
		mainMenuList:                  mainMenuList,
		help:                          help.New(),
		delegateKeys:                  delegateKeys,
		spinner:                       s,
		isCreatingAppFolderIfNotExist: true,
		isCreateSqlTablesIfNotExist:   false,
		isPreCachingCards:             true,
	}
}

func (m mainMenuScreenModel) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0)
	cmds = append(cmds, tea.SetWindowTitle("Fora"))
	cmds = append(cmds, m.spinner.Tick)
	cmds = append(cmds, cache.QueryCachedBoardTitle())
	cmds = append(cmds, createAppFolderIfNotExist())
	cmds = append(cmds, tea.WindowSize())
	cmds = append(cmds, fetchWeeklyProgress())
	cmds = append(cmds, preCacheCards())
	return tea.Batch(cmds...)
}

func (m mainMenuScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h, v := styles.AppStyle.GetFrameSize()
		// 3 lines: weekly goal bar + 2 blank lines before list
		const headerLines = 3
		m.mainMenuList.SetSize(msg.Width-h, msg.Height-v-headerLines)
	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		}
	case tea.KeyMsg:
		if key.Matches(msg, m.delegateKeys.quit) {
			return m, tea.Quit
		}
	case spinner.TickMsg:
		if m.isCreatingAppFolderIfNotExist || m.isCreateSqlTablesIfNotExist || m.isPreCachingCards {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			cmds = append(cmds, cmd)
		}
	case chooseMenuItemMessage:
		switch msg.itemTitle {
		case "🚀 Work on a Task":
			return tui.RootScreen.PushScreen(m, select_task.NewTaskScreen())
		case "📋 Select Board":
			return tui.RootScreen.PushScreen(m, select_board.NewSelectBoardScreen())
		case "💻 Settings":
			return tui.RootScreen.PushScreen(m, settings.NewSettingsScreen())
		case "📊 Activity":
			return tui.RootScreen.PushScreen(m, activity.NewActivityScreen())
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

		cmds = append(cmds, fetchMondayCommitment())
	case mondayCommitmentMessage:
		if msg.show {
			return tui.RootScreen.PushScreen(m, NewMondayCommitmentScreen(msg.lastWeekSessions, msg.weeklyGoal, msg.currentWeek))
		}
	case preCacheCardsMessage:
		if msg.err == nil && len(msg.cards) > 0 {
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
	var sb = strings.Builder{}

	if m.isCreatingAppFolderIfNotExist {
		sb.WriteString(fmt.Sprintf("\n\n   %s Initializing app folder...\n\n", m.spinner.View()))
	} else if m.isCreateSqlTablesIfNotExist {
		sb.WriteString(fmt.Sprintf("\n\n   %s Initializing local database...\n\n", m.spinner.View()))
	} else {
		sb.WriteString(renderWeeklyProgress(m.weeklyCompleted, m.weeklyGoal))
		sb.WriteString("\n\n")
		sb.WriteString(m.mainMenuList.View())
	}

	rendered := styles.AppStyle.Render(sb.String())
	return rendered
}
