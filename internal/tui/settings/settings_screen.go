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
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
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
	mainMenuList     list.Model
	delegateKeys     *delegateKeyMap
	help             help.Model
	spinner          spinner.Model
	localModeEnabled bool
	width            int
	height           int
}

func localModeDescription(enabled bool) string {
	if enabled {
		return "enabled — boards and cards stored locally"
	}
	return "disabled — boards and cards from Trello"
}

func NewSettingsScreen() settingsScreenModel {
	var (
		delegateKeys         = newDelegateKeyMap()
		mainMenuListDelegate = newItemDelegate(delegateKeys)
		mainMenuList         = list.New(make([]list.Item, 0), mainMenuListDelegate, 0, 0)
		s                    = spinner.New()
	)

	localModeEnabled, _ := config.GetLocalMode()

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

	mainMenuList.InsertItem(3, settingsMenuListItem{
		id:          "3",
		title:       "Local mode",
		description: localModeDescription(localModeEnabled),
	})

	mainMenuList.Title = "Settings"
	mainMenuList.Styles.TitleBar = mainMenuList.Styles.TitleBar.PaddingLeft(0)
	mainMenuList.SetShowStatusBar(false)
	mainMenuList.StatusMessageLifetime = 5 * time.Second
	mainMenuList.SetFilteringEnabled(false)
	mainMenuList.SetShowFilter(false)

	m := settingsScreenModel{
		mainMenuList:     mainMenuList,
		help:             help.New(),
		delegateKeys:     delegateKeys,
		spinner:          s,
		localModeEnabled: localModeEnabled,
	}

	// Synchronous terminal size read (same syscall tea.WindowSize() uses
	// internally) so the screen lays out correctly on its very first render
	// instead of using a zero size for one frame until the async
	// WindowSizeMsg arrives — otherwise the key bar renders right after the
	// list instead of pinned to the bottom, and visibly jumps down once the
	// real height is known.
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		m.width = w
		m.height = h
		m.mainMenuList.SetSize(w, h)
	}

	return m
}

func (m settingsScreenModel) Init() tea.Cmd {
	return tea.Batch(tea.WindowSize(), tea.SetWindowTitle("Fora"))
}

func (m settingsScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.mainMenuList.SetSize(msg.Width, msg.Height)
	case systray.SystrayMsg:
		if _, ok := msg.Data.(systray.QuitMessage); ok {
			return m, tea.Quit
		}
	case session.TickMsg:
		// Global session advanced/changed — re-render the header timer.
		return m, nil
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, m.delegateKeys.back):
			return tui.RootScreen.PopScreen()
		case key.Matches(msg, m.delegateKeys.quit):
			return m, tea.Quit
		case msg.String() == "i":
			common.ToggleHide()
			return m, nil
		}
	case chooseMenuItemMessage:
		switch msg.itemTitle {
		case "Set focus timer duration":
			return tui.RootScreen.PushScreen(m, NewFocusTimerDurationScreen())
		case "Set break timer duration":
			return tui.RootScreen.PushScreen(m, NewBreakTimerDurationScreen())
		case "Set weekly focus goal":
			return tui.RootScreen.PushScreen(m, NewWeeklyGoalScreen())
		case "Local mode":
			m.localModeEnabled = !m.localModeEnabled
			config.SetLocalMode(m.localModeEnabled)
			m.mainMenuList.SetItem(3, settingsMenuListItem{
				id:          "3",
				title:       "Local mode",
				description: localModeDescription(m.localModeEnabled),
			})
			return m, nil
		}
	}

	newList, cmd := m.mainMenuList.Update(msg)
	m.mainMenuList = newList
	return m, cmd
}

func (m settingsScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}

	focusMin, _ := config.GetFocusTimerDuration()
	breakMin, _ := config.GetBreakTimerDuration()
	weeklyGoal, _ := config.GetWeeklyGoal()

	localVal := "off · using Trello"
	if m.localModeEnabled {
		localVal = "on · local boards"
	}

	type settingRow struct {
		label string
		value string
	}
	rows := []settingRow{
		{"FOCUS TIMER DURATION", fmt.Sprintf("%d min", focusMin)},
		{"BREAK TIMER DURATION", fmt.Sprintf("%d min", breakMin)},
		{"WEEKLY FOCUS GOAL", fmt.Sprintf("%d sessions", weeklyGoal)},
		{"LOCAL MODE", localVal},
	}

	selected := m.mainMenuList.Index()

	var sb strings.Builder
	sb.WriteString(common.Header("settings", common.HeaderRight(), width))
	sb.WriteString("\n\n")

	for i, row := range rows {
		label := row.label
		value := row.value
		if i == selected {
			prefix := " " + styles.DBrandBold.Render("▌") + " "
			labelStr := styles.DTextBold.Render(label)
			valueStr := styles.DTextBold.Render(value)
			padWidth := width - lipgloss.Width(prefix+labelStr) - lipgloss.Width(valueStr) - 1
			if padWidth < 1 {
				padWidth = 1
			}
			sb.WriteString(prefix + labelStr + strings.Repeat(" ", padWidth) + valueStr + "\n")
		} else {
			prefix := "   "
			labelStr := styles.DMutedStyle.Render(label)
			valueStr := styles.DMutedStyle.Render(value)
			padWidth := width - lipgloss.Width(prefix+labelStr) - lipgloss.Width(valueStr) - 1
			if padWidth < 1 {
				padWidth = 1
			}
			sb.WriteString(prefix + labelStr + strings.Repeat(" ", padWidth) + valueStr + "\n")
		}
	}

	content := sb.String()
	contentLines := strings.Count(content, "\n")
	keyBarLines := 2
	filler := m.height - contentLines - keyBarLines
	if filler > 0 {
		sb.WriteString(strings.Repeat("\n", filler))
	}
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	keys := append([]string{"↑↓", "move", "enter", "edit / toggle"}, "i", common.HideLabel())
	keys = append(keys, "b", "back")
	sb.WriteString(common.KeyBar(keys...))

	return common.RenderFrame(sb.String(), width, m.height)
}
