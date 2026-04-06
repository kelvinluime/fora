package description

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/timer"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/commands"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/styles"
)

// RevertDescriptionMessage is sent when a user picks a version to revert to.
type RevertDescriptionMessage struct {
	Description string
}

var (
	previewBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("240")).
				Padding(0, 1)
	previewBorderFocusedStyle = lipgloss.NewStyle().
					Border(lipgloss.RoundedBorder()).
					BorderForeground(lipgloss.Color("62")).
					Padding(0, 1)
)

// historyItem implements list.Item for a description history entry.
type historyItem struct {
	entry commands.DescriptionHistoryEntry
	index int // position in the list (0 = most recent)
}

func (i historyItem) Title() string {
	local := i.entry.Date.Local()
	line := local.Format("Jan 2, 2006  3:04 PM")
	line += "  " + styles.SubtleStyle.Render(formatTimeAgo(i.entry.Date))
	if i.index == 0 {
		line += "  " + styles.SuccessStyle.Render("(current)")
	}
	return line
}

func (i historyItem) Description() string {
	var parts []string

	// Show the old description length (what you'd revert to)
	oldLen := len(i.entry.OldDesc)
	if oldLen == 0 {
		parts = append(parts, styles.SubtleStyle.Render("was empty"))
	} else {
		parts = append(parts, styles.SubtleStyle.Render(fmt.Sprintf("was %d chars", oldLen)))
	}

	if i.entry.AuthorName != "" {
		parts = append(parts, styles.SubtleStyle.Render(i.entry.AuthorName))
	}

	return strings.Join(parts, "  ")
}

func (i historyItem) FilterValue() string {
	return i.entry.Date.Local().Format("Jan 2, 2006  3:04 PM")
}

// historyDelegateKeyMap defines keybindings for the history list delegate.
type historyDelegateKeyMap struct {
	choose key.Binding
	back   key.Binding
	quit   key.Binding
}

func newHistoryDelegateKeyMap() *historyDelegateKeyMap {
	return &historyDelegateKeyMap{
		choose: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "revert"),
		),
		back: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "back"),
		),
		quit: key.NewBinding(
			key.WithKeys("q"),
			key.WithHelp("q", "quit"),
		),
	}
}

type chooseHistoryItemMessage struct {
	entry commands.DescriptionHistoryEntry
}

func newHistoryDelegate(keys *historyDelegateKeyMap) list.DefaultDelegate {
	d := list.NewDefaultDelegate()

	d.Styles.NormalTitle = d.Styles.NormalTitle.PaddingLeft(0)
	d.Styles.NormalDesc = d.Styles.NormalDesc.PaddingLeft(0)
	d.Styles.SelectedTitle = d.Styles.SelectedTitle.PaddingLeft(0).BorderLeft(false)
	d.Styles.SelectedDesc = d.Styles.SelectedDesc.PaddingLeft(0).BorderLeft(false)
	d.Styles.DimmedTitle = d.Styles.DimmedTitle.PaddingLeft(0)
	d.Styles.DimmedDesc = d.Styles.DimmedDesc.PaddingLeft(0)

	d.UpdateFunc = func(msg tea.Msg, m *list.Model) tea.Cmd {
		if item, ok := m.SelectedItem().(historyItem); ok {
			if msg, ok := msg.(tea.KeyMsg); ok {
				if key.Matches(msg, keys.choose) {
					return func() tea.Msg {
						return chooseHistoryItemMessage{entry: item.entry}
					}
				}
			}
		}
		return nil
	}

	help := []key.Binding{keys.choose, keys.back}
	d.ShortHelpFunc = func() []key.Binding { return help }
	d.FullHelpFunc = func() [][]key.Binding { return [][]key.Binding{help} }

	return d
}

// historyScreenModel displays description version history with a preview pane.
type historyScreenModel struct {
	cardID         string
	cardTitle      string
	entries        []commands.DescriptionHistoryEntry
	list           list.Model
	delegateKeys   *historyDelegateKeyMap
	viewport       viewport.Model
	spinner        spinner.Model
	loading        bool
	errMsg         string
	width          int
	height         int
	previewFocused bool
	lastSelected   int // track selection changes for preview updates

	// Background timer state (carried over from description screen)
	bgTimer       timer.Model
	bgTimerActive bool
	bgFocused     bool
	bgFocusDur    time.Duration
	bgBreakDur    time.Duration
	bgBoardTitle  string
	bgBoardId     string
	bgChainLength int
}

func NewHistoryScreen(cardID, cardTitle string) historyScreenModel {
	return newHistoryScreen(cardID, cardTitle, 0, true, 0, 0, "", "", 0)
}

func NewHistoryScreenWithTimer(cardID, cardTitle string, remainingSeconds int, focused bool, focusDurMin, breakDurMin int, boardTitle, boardId string, chainLength int) historyScreenModel {
	return newHistoryScreen(cardID, cardTitle, remainingSeconds, focused, focusDurMin, breakDurMin, boardTitle, boardId, chainLength)
}

func newHistoryScreen(cardID, cardTitle string, remainingSeconds int, focused bool, focusDurMin, breakDurMin int, boardTitle, boardId string, chainLength int) historyScreenModel {
	delegateKeys := newHistoryDelegateKeyMap()
	delegate := newHistoryDelegate(delegateKeys)
	l := list.New([]list.Item{}, delegate, 0, 0)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)
	l.SetShowFilter(false)
	l.SetShowHelp(false)
	l.SetShowPagination(false)

	m := historyScreenModel{
		cardID:       cardID,
		cardTitle:    cardTitle,
		list:         l,
		delegateKeys: delegateKeys,
		spinner:      spinner.New(),
		loading:      true,
		lastSelected: -1,
	}

	if remainingSeconds > 0 && focusDurMin > 0 {
		m.bgTimerActive = true
		m.bgFocused = focused
		m.bgFocusDur = time.Duration(focusDurMin) * time.Minute
		m.bgBreakDur = time.Duration(breakDurMin) * time.Minute
		m.bgTimer = timer.New(time.Duration(remainingSeconds) * time.Second)
		m.bgBoardTitle = boardTitle
		m.bgBoardId = boardId
		m.bgChainLength = chainLength
	}

	return m
}

func (m historyScreenModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		tea.WindowSize(),
		commands.FetchDescriptionHistory(m.cardID),
		m.spinner.Tick,
	}
	if m.bgTimerActive {
		cmds = append(cmds, m.bgTimer.Start())
	}
	return tea.Batch(cmds...)
}

func (m historyScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeComponents()
		return m, nil

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}

		switch msg.String() {
		case "b", "esc":
			if m.previewFocused {
				m.previewFocused = false
				return m, nil
			}
			return tui.RootScreen.PopScreen()
		case "q":
			return m, tea.Quit
		case "tab":
			if len(m.entries) > 0 {
				m.previewFocused = !m.previewFocused
			}
			return m, nil
		}

		if m.previewFocused {
			switch msg.String() {
			case "j", "down":
				m.viewport.LineDown(1)
				return m, nil
			case "k", "up":
				m.viewport.LineUp(1)
				return m, nil
			}
			return m, nil
		}

	case commands.FetchDescriptionHistoryMessage:
		m.loading = false
		if msg.Err != nil {
			m.errMsg = msg.Err.Error()
			return m, nil
		}
		m.entries = msg.Entries
		items := make([]list.Item, 0, len(msg.Entries))
		for i, e := range msg.Entries {
			items = append(items, historyItem{entry: e, index: i})
		}
		m.list.SetItems(items)
		m.resizeComponents()
		m.updatePreviewContent()
		return m, nil

	case chooseHistoryItemMessage:
		model, initCmd := tui.RootScreen.PopScreen()
		revertCmd := func() tea.Msg {
			return RevertDescriptionMessage{Description: msg.entry.OldDesc}
		}
		return model, tea.Batch(initCmd, revertCmd)

	case timer.TickMsg:
		if m.bgTimerActive {
			var cmd tea.Cmd
			m.bgTimer, cmd = m.bgTimer.Update(msg)
			remainingSeconds := int(m.bgTimer.Timeout.Seconds())
			config.SetCachedTimerState(remainingSeconds, m.bgFocused)
			var title string
			if m.bgFocused {
				title = m.cardTitle
			} else {
				title = "Break"
			}
			tui.RootScreen.PublishMessage(systray.SystrayMsg{
				Data: systray.TickTimerMessage{
					TimeLeft: bgTimerMMSS(m.bgTimer.Timeout),
					Title:    title,
					Paused:   false,
				},
			})
			return m, cmd
		}

	case timer.StartStopMsg:
		if m.bgTimerActive {
			var cmd tea.Cmd
			m.bgTimer, cmd = m.bgTimer.Update(msg)
			return m, cmd
		}

	case timer.TimeoutMsg:
		if m.bgTimerActive {
			var cmds []tea.Cmd

			if m.bgFocused {
				m.bgChainLength++
				cmds = append(cmds, saveBgFocusSession(
					m.cardID, m.cardTitle,
					m.bgBoardTitle, m.bgBoardId,
					int(m.bgFocusDur.Seconds()),
					m.bgChainLength,
				))
				m.bgTimer = timer.New(m.bgBreakDur)
			} else {
				m.bgTimer = timer.New(m.bgFocusDur)
			}

			m.bgFocused = !m.bgFocused
			config.SetCachedTimerState(int(m.bgTimer.Timeout.Seconds()), m.bgFocused)
			cmds = append(cmds, m.bgTimer.Start())
			return m, tea.Batch(cmds...)
		}

	case spinner.TickMsg:
		if m.loading {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	}

	// Update the list and check if selection changed
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)

	// Update preview when selection changes
	if idx := m.list.Index(); idx != m.lastSelected {
		m.lastSelected = idx
		m.updatePreviewContent()
		m.viewport.GotoTop()
	}

	return m, cmd
}

func (m *historyScreenModel) resizeComponents() {
	if m.width == 0 || m.height == 0 {
		return
	}
	h, v := lipgloss.NewStyle().Padding(1, 4).GetFrameSize()
	innerWidth := m.width - h
	innerHeight := m.height - v

	// Card header (2 lines) + title "version history" + blank (2 lines)
	availableHeight := innerHeight - 4

	// Split: top half for list, bottom half for preview
	listHeight := availableHeight / 2
	if listHeight < 5 {
		listHeight = 5
	}
	m.list.SetSize(innerWidth, listHeight)

	// Preview gets the remaining space minus the label line and footer
	previewHeight := availableHeight - listHeight - 4 // label + border overhead + footer
	if previewHeight < 3 {
		previewHeight = 3
	}
	m.viewport = viewport.New(innerWidth-4, previewHeight) // -4 for border padding
	m.updatePreviewContent()
}

func (m *historyScreenModel) updatePreviewContent() {
	if len(m.entries) == 0 {
		m.viewport.SetContent(styles.SubtleStyle.Render("No content to preview."))
		return
	}
	idx := m.list.Index()
	if idx < 0 || idx >= len(m.entries) {
		return
	}
	desc := m.entries[idx].OldDesc
	if desc == "" {
		m.viewport.SetContent(styles.SubtleStyle.Render("(empty description)"))
		return
	}
	cleaned := cleanMarkdownLinks(desc)
	m.viewport.SetContent(cleaned)
}

func (m historyScreenModel) View() string {
	cardHeader := "card: " + activeForegroundBold.Render(m.cardTitle) + "\n\n"

	timerSuffix := ""
	if m.bgTimerActive {
		timerText := bgTimerMMSS(m.bgTimer.Timeout)
		if !m.bgFocused {
			timerText += " (break)"
		}
		timerSuffix = "  " + styles.SubtleStyle.Render(timerText)
	}

	if m.loading {
		content := cardHeader + titleStyle.Render("version history") + timerSuffix + "\n\n" +
			m.spinner.View() + " Loading version history..."
		return lipgloss.NewStyle().Padding(1, 4).Render(content)
	}

	if m.errMsg != "" {
		content := cardHeader + titleStyle.Render("version history") + timerSuffix + "\n\n" +
			styles.ErrorStyle.Render("Error: "+m.errMsg)
		return lipgloss.NewStyle().Padding(1, 4).Render(content)
	}

	if len(m.entries) == 0 {
		content := cardHeader + titleStyle.Render("version history") + timerSuffix + "\n\n" +
			styles.SubtleStyle.Render("No version history available.")
		return lipgloss.NewStyle().Padding(1, 4).Render(content)
	}

	var sb strings.Builder

	// Card title
	sb.WriteString(cardHeader)

	// Title with timer
	sb.WriteString(titleStyle.Render("version history"))
	sb.WriteString(timerSuffix)
	sb.WriteString("\n\n")

	// List
	sb.WriteString(m.list.View())

	// Preview pane
	sb.WriteString("\n")
	previewLabel := "Preview (revert to this)"
	if m.previewFocused {
		previewLabel += "  " + styles.WarningStyle.Render("[scrolling]")
	}
	sb.WriteString(styles.SubtleStyle.Render(previewLabel) + "\n")

	contentWidth := m.width - 10
	if contentWidth < 20 {
		contentWidth = 20
	}
	borderStyle := previewBorderStyle
	if m.previewFocused {
		borderStyle = previewBorderFocusedStyle
	}
	preview := borderStyle.
		Width(contentWidth - 2).
		Render(m.viewport.View())
	sb.WriteString(preview)

	// Footer
	sb.WriteString("\n")
	if m.previewFocused {
		sb.WriteString(styles.SubtleStyle.Render("j/k scroll  tab list  esc back"))
	} else {
		sb.WriteString(styles.SubtleStyle.Render("tab preview  enter revert  b back"))
	}

	return lipgloss.NewStyle().
		Padding(1, 4).
		Render(sb.String())
}

func formatTimeAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d.Minutes())
		if m == 1 {
			return "1 min ago"
		}
		return fmt.Sprintf("%d min ago", m)
	case d < 24*time.Hour:
		h := int(d.Hours())
		if h == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", h)
	default:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1 day ago"
		}
		return fmt.Sprintf("%d days ago", days)
	}
}
