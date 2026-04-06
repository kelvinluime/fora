package settings

import (
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/styles"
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

type settingsScreenModel struct {
	mainMenuList list.Model
	delegateKeys *delegateKeyMap
	help         help.Model
	spinner      spinner.Model
}

func NewSettingsScreen() settingsScreenModel {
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

	mainMenuList.InsertItem(2, settingsMenuListItem{
		id:          "2",
		title:       "Set weekly focus goal",
		description: "🎯",
	})

	mainMenuList.Title = "Settings"
	mainMenuList.Styles.TitleBar = mainMenuList.Styles.TitleBar.PaddingLeft(0)
	mainMenuList.SetShowStatusBar(false)
	mainMenuList.StatusMessageLifetime = 5 * time.Second
	mainMenuList.SetFilteringEnabled(false)
	mainMenuList.SetShowFilter(false)

	return settingsScreenModel{
		mainMenuList: mainMenuList,
		help:         help.New(),
		delegateKeys: delegateKeys,
		spinner:      s,
	}
}

func (m settingsScreenModel) Init() tea.Cmd {
	return tea.Batch(tea.WindowSize(), tea.SetWindowTitle("Fora"))
}

func (m settingsScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h, v := styles.AppStyle.GetFrameSize()
		m.mainMenuList.SetSize(msg.Width-h, msg.Height-v)
	case systray.SystrayMsg:
		if _, ok := msg.Data.(systray.QuitMessage); ok {
			return m, tea.Quit
		}
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, m.delegateKeys.back):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.delegateKeys.quit):
			return m, tea.Quit
		}
	case chooseMenuItemMessage:
		switch msg.itemTitle {
		case "Set focus timer duration":
			return tui.RootScreen.PushScreen(m, NewFocusTimerDurationScreen())
		case "Set break timer duration":
			return tui.RootScreen.PushScreen(m, NewBreakTimerDurationScreen())
		case "Set weekly focus goal":
			return tui.RootScreen.PushScreen(m, NewWeeklyGoalScreen())
		}
	}

	newList, cmd := m.mainMenuList.Update(msg)
	m.mainMenuList = newList
	return m, cmd
}

func (m settingsScreenModel) View() string {
	return styles.AppStyle.Render(m.mainMenuList.View())
}
