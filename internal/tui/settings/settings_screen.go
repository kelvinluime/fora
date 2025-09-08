package settings

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/internal/cache"
	"github.com/kelvinluime/focora/internal/systray"
	"github.com/kelvinluime/focora/internal/tui"
	"github.com/kelvinluime/focora/internal/tui/select_board"
	"github.com/kelvinluime/focora/internal/tui/select_task"
	"github.com/kelvinluime/focora/styles"
)

type settingsMenuListItem struct {
	id          string
	title       string
	description string
}

func (i settingsMenuListItem) ID() string {
	return i.id
}

func (i settingsMenuListItem) Title() string {
	return i.title
}

func (i settingsMenuListItem) Description() string {
	return i.description
}

func (i settingsMenuListItem) FilterValue() string {
	return i.title
}

type mainMenuScreenModel struct {
	mainMenuList                  list.Model
	delegateKeys                  *delegateKeyMap
	help                          help.Model
	spinner                       spinner.Model
	isCreatingAppFolderIfNotExist bool
	isCreateSqlTablesIfNotExist   bool
	isFetchingTrelloCards         bool
	currentBoardTitle             string
}

func NewSettingsScreen() mainMenuScreenModel {
	var (
		delegateKeys         = newDelegateKeyMap()
		mainMenuListDelegate = newItemDelegate(delegateKeys)
		mainMenuList         = list.New(make([]list.Item, 0), mainMenuListDelegate, 0, 0)
		s                    = spinner.New()
	)

	mainMenuList.InsertItem(0, settingsMenuListItem{
		id:          "0",
		title:       "Set focus timer duration",
		description: "🚀",
	})

	mainMenuList.InsertItem(1, settingsMenuListItem{
		id:          "1",
		title:       "Set break timer duration",
		description: "⏰",
	})

	mainMenuList.Title = "Settings"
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
		isFetchingTrelloCards:         true,
	}
}

func (m mainMenuScreenModel) Init() tea.Cmd {
	cmds := make([]tea.Cmd, 0)
	cmds = append(cmds, tea.SetWindowTitle("Focora"))
	cmds = append(cmds, m.spinner.Tick)
	cmds = append(cmds, cache.QueryCachedBoardTitle())
	cmds = append(cmds, createAppFolderIfNotExist())
	cmds = append(cmds, tea.WindowSize())
	return tea.Batch(cmds...)
}

func (m mainMenuScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h, v := styles.AppStyle.GetFrameSize()
		m.mainMenuList.SetSize(msg.Width-h, msg.Height-v)
	case systray.SystrayMsg:
		switch msg.Data.(type) {
		case systray.QuitMessage:
			return m, tea.Quit
		}
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, m.delegateKeys.back):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.delegateKeys.quit):
			return m, tea.Quit
		}
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case chooseMenuItemMessage:
		switch msg.itemTitle {
		case "Set focus timer duration":
			return tui.RootScreen.PushScreen(m, NewFocusTimerDurationScreen())
		case "Set break timer duration":
			return tui.RootScreen.PushScreen(m, NewBreakTimerDurationScreen())
		case "Work on a Task":
			return tui.RootScreen.PushScreen(m, select_task.NewTaskScreen())
		case "Select Board":
			return tui.RootScreen.PushScreen(m, select_board.NewSelectBoardScreen())
		default:
			return tui.RootScreen.PushScreen(m, select_board.NewSelectBoardScreen())
		}
	case cache.QueryCachedBoardTitleMessage:
		if msg.Err == nil {
			m.currentBoardTitle = msg.Title
		}

		cmds = append(cmds, getCurrentBoardTitle())
	case cache.CacheBoardTitleMessage:
		if msg.Err != nil {
			return m, m.mainMenuList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

	case getCurrentBoardTitleMessage:
		if msg.err != nil {
			cmds = append(cmds, m.mainMenuList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error())))
		}

		m.currentBoardTitle = msg.title
		cmds = append(cmds, cache.CacheBoardTitle(msg.title))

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

		cmds = append(cmds, fetchTrelloCards())
	case fetchTrelloCardsMessage:
		if msg.err == nil {
			cmds = append(cmds, cache.CacheCards(msg.cards))
		} else {
			cmds = append(cmds, m.mainMenuList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.err.Error())))
		}

		m.isFetchingTrelloCards = false
	case cache.CacheCardsMessage:
		if msg.Err != nil {
			return m, m.mainMenuList.NewStatusMessage(styles.ErrorStatusMessageStyle(msg.Err.Error()))
		}

		m.isFetchingTrelloCards = false
	}

	if m.isCreateSqlTablesIfNotExist || m.isCreatingAppFolderIfNotExist {
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)
	}

	newMainMenuList, cmd := m.mainMenuList.Update(msg)
	m.mainMenuList = newMainMenuList
	cmds = append(cmds, cmd)
	return m, tea.Batch(cmds...)
}

func (m mainMenuScreenModel) View() string {
	var sb = strings.Builder{}

	if m.isCreatingAppFolderIfNotExist {
		sb.WriteString(fmt.Sprintf("\n\n   %s Initializing app folder...\n\n", m.spinner.View()))
	} else if m.isCreateSqlTablesIfNotExist {
		sb.WriteString(fmt.Sprintf("\n\n   %s Initializing local database...\n\n", m.spinner.View()))
	} else {
		if m.isFetchingTrelloCards {
			sb.WriteString(m.spinner.View())
			sb.WriteString(" ")
		} else {
			sb.WriteString("  ")
		}

		sb.WriteString("current board: ")
		sb.WriteString(activeForegroundBold.Render(m.currentBoardTitle))
		sb.WriteString("\n\n")
		sb.WriteString(m.mainMenuList.View())
	}

	return styles.AppStyle.Render(sb.String())
}
