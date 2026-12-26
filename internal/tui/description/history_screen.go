package description

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/commands"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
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
	holdsTimer     bool
}

// HoldsTimer keeps the clock counting while browsing versions of the card the
// session is on. The answer is passed down from the description screen that
// pushed this one rather than re-derived: for a mirror card, cardID here is the
// origin card's ID, which never matches the session's.
func (m historyScreenModel) HoldsTimer() bool { return m.holdsTimer }

func NewHistoryScreen(cardID, cardTitle string, holdsTimer bool) historyScreenModel {
	return newHistoryScreen(cardID, cardTitle, holdsTimer)
}

func newHistoryScreen(cardID, cardTitle string, holdsTimer bool) historyScreenModel {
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
		holdsTimer:   holdsTimer,
		list:         l,
		delegateKeys: delegateKeys,
		spinner:      spinner.New(),
		loading:      true,
		lastSelected: -1,
	}

	// Synchronous terminal size read so the first render is already at the
	// real width instead of flashing the 80-column fallback until the async
	// WindowSizeMsg from Init() lands. Mirrors the WindowSizeMsg handler.
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		m.width = w
		m.height = h
		m.resizeComponents()
	}

	return m
}

func (m historyScreenModel) Init() tea.Cmd {
	return tea.Batch(
		tea.WindowSize(),
		commands.FetchDescriptionHistory(m.cardID),
		m.spinner.Tick,
	)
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
		case " ":
			if m.holdsTimer {
				session.Default.Toggle()
			}
			return m, nil
		case "r":
			if m.holdsTimer {
				session.Default.Reset()
			}
			return m, nil
		case "s":
			if m.holdsTimer {
				session.Default.Skip()
			}
			return m, nil
		case "i":
			common.ToggleHide()
			return m, nil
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

	case session.TickMsg:
		// Global session advanced/changed — re-render the header timer.
		return m, nil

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

	// header + rule (2) + blank (2) + card-title subtitle (1) + blank (2)
	availableHeight := innerHeight - 7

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
	cleaned := HyperlinkURLs(CleanMarkdownLinks(desc))
	m.viewport.SetContent(cleaned)
}

func (m historyScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}

	var sb strings.Builder
	sb.WriteString(common.Header("versions", common.HeaderRight(), width))
	sb.WriteString("\n\n")
	sb.WriteString(" " + styles.DMutedStyle.Render(common.Truncate(m.cardTitle, 60)+" ▸ version history"))
	sb.WriteString("\n\n")

	if m.loading {
		sb.WriteString(" " + m.spinner.View() + " Loading version history...")
		return common.RenderFrame(sb.String(), width, m.height)
	}

	if m.errMsg != "" {
		sb.WriteString(" " + styles.ErrorStyle.Render("Error: "+m.errMsg))
		return common.RenderFrame(sb.String(), width, m.height)
	}

	if len(m.entries) == 0 {
		sb.WriteString(" " + styles.DMutedStyle.Render("No version history available."))
		return common.RenderFrame(sb.String(), width, m.height)
	}

	// Version list
	for i, e := range m.entries {
		local := e.Date.Local()
		dateStr := local.Format("Jan 2, 2006  3:04 PM")
		timeAgo := styles.DMutedStyle.Render(formatTimeAgo(e.Date))
		currentMark := ""
		if i == 0 {
			currentMark = "  " + styles.DGreenStyle.Render("current")
		}
		chars := styles.DMutedStyle.Render(fmt.Sprintf("· %d chars", len(e.OldDesc)))
		author := ""
		if e.AuthorName != "" {
			author = styles.DMutedStyle.Render("· " + e.AuthorName)
		}

		if i == m.list.Index() {
			sb.WriteString(" " + styles.DBrandBold.Render("▌") + " " + styles.DTextBold.Render(dateStr) + "  " + timeAgo + currentMark + "  " + chars + " " + author + "\n")
		} else {
			sb.WriteString("   " + styles.DMutedStyle.Render(dateStr) + "  " + timeAgo + currentMark + "  " + chars + " " + author + "\n")
		}
	}

	sb.WriteString("\n")

	// Preview section — plain rule instead of rounded border
	previewLabel := "PREVIEW"
	if m.list.Index() >= 0 && m.list.Index() < len(m.entries) {
		entry := m.entries[m.list.Index()]
		previewLabel += styles.DMutedStyle.Render(" · revert to " + entry.Date.Local().Format("Jan 2, 2006"))
	}
	if m.previewFocused {
		previewLabel += "  " + styles.DMutedStyle.Render("[scrolling]")
	}
	sb.WriteString(" " + styles.DMutedStyle.Render(previewLabel) + "\n")

	previewContent := m.viewport.View()
	if previewContent == "" {
		previewContent = styles.DMutedStyle.Render("(empty description)")
	}
	for _, line := range strings.Split(previewContent, "\n") {
		sb.WriteString(" " + line + "\n")
	}

	// Key bar
	content := sb.String()
	contentLines := strings.Count(content, "\n")
	keyBarLines := 2
	filler := m.height - contentLines - keyBarLines
	if filler > 0 {
		sb.WriteString(strings.Repeat("\n", filler))
	}
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")
	if m.previewFocused {
		sb.WriteString(common.KeyBar("j/k", "scroll", "tab", "list", "esc", "back"))
	} else {
		keys := append([]string{"tab", "preview", "enter", "revert"}, common.SessionKeyHints()...)
		keys = append(keys, "b", "back")
		sb.WriteString(common.KeyBar(keys...))
	}

	return common.RenderFrame(sb.String(), width, m.height)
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
