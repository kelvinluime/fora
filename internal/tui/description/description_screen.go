package description

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/timer"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/commands"
	"github.com/kelvinluime/fora/internal/config"
	"github.com/kelvinluime/fora/internal/systray"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/styles"
)

// vim-like modes
const (
	modeNormal  = iota
	modeInsert
	modeCommand
	modeSearch
	modeHelp
)

type descriptionScreenModel struct {
	cardID       string
	cardTitle    string
	textarea     textarea.Model
	spinner      spinner.Model
	loading      bool
	fetching     bool
	saving       bool
	hasCached    bool
	width        int
	height       int
	original     string
	mode         int
	commandBuf   string
	searchBuf    string
	searchTerm   string
	matches      []int // byte offsets of all matches
	matchIdx     int   // current match index (0-based)
	pendingKey    string
	countBuf      string // numeric prefix for repeat count (e.g. "5" in 5j)
	statusMessage string
	popAfterSave  bool // :wq — pop screen after save completes

	// Background timer state (carried over from timer screen)
	bgTimer        timer.Model
	bgTimerActive  bool
	bgFocused      bool   // true = focus session, false = break
	bgFocusDur     time.Duration
	bgBreakDur     time.Duration
	bgBoardTitle   string
	bgBoardId      string
	bgChainLength  int
}

var (
	// vim navigation key → synthetic key translation
	vimNavKeys = map[string]tea.KeyMsg{
		"h": {Type: tea.KeyLeft},
		"j": {Type: tea.KeyDown},
		"k": {Type: tea.KeyUp},
		"l": {Type: tea.KeyRight},
		"0": {Type: tea.KeyHome},
		"$": {Type: tea.KeyEnd},
		"w": {Type: tea.KeyRight, Alt: true}, // word forward
		"e": {Type: tea.KeyRight, Alt: true}, // end of word (≈ word forward)
	}

	helpText = strings.Join([]string{
		"",
		"  Fora description editor",
		"",
		"  Normal mode:",
		"    h j k l     move left/down/up/right",
		"    w e         word forward/end",
		"    0 $         start/end of line",
		"    g G         top/bottom of file",
		"",
		"  Enter insert mode:",
		"    i           insert before cursor",
		"    a           append after cursor",
		"    I A         insert/append at line start/end",
		"    o O         open line below/above",
		"    Esc         exit insert (auto-saves)",
		"",
		"  Editing:",
		"    x           delete character",
		"    dd          delete line",
		"    u           undo",
		"",
		"  Search:",
		"    /           search forward",
		"    n N         next/previous match",
		"",
		"  Navigation:",
		"    b           back to tasks",
		"    v           version history",
		"    q           quit",
		"    :w          manual save",
		"    :wq         save and quit",
		"    :q          quit",
		"    :q!         quit without saving",
		"    :help       show this help",
		"",
		"  Press any key to close this help.",
		"",
	}, "\n")
)

// markdownLinkRe matches [text](url) or [text](url "title") markdown links.
var markdownLinkRe = regexp.MustCompile(`\[([^\]]+)\]\([^\s)]+(?:\s+"[^"]*")?\)`)

// cleanMarkdownLinks replaces markdown links with just their display text.
func cleanMarkdownLinks(s string) string {
	return markdownLinkRe.ReplaceAllString(s, "$1")
}

type clearStatusMsg struct{}

func clearStatusAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg {
		return clearStatusMsg{}
	})
}

func NewDescriptionScreen(cardID, cardTitle string) descriptionScreenModel {
	return newDescriptionScreen(cardID, cardTitle, 0, true, 0, 0, "", "", 0)
}

func NewDescriptionScreenWithTimer(cardID, cardTitle string, remainingSeconds int, focused bool, focusDurMin, breakDurMin int, boardTitle, boardId string, chainLength int) descriptionScreenModel {
	return newDescriptionScreen(cardID, cardTitle, remainingSeconds, focused, focusDurMin, breakDurMin, boardTitle, boardId, chainLength)
}

func newDescriptionScreen(cardID, cardTitle string, remainingSeconds int, focused bool, focusDurMin, breakDurMin int, boardTitle, boardId string, chainLength int) descriptionScreenModel {
	ta := textarea.New()
	ta.Placeholder = "No description..."
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.MaxHeight = 0
	ta.Focus()
	ta.Cursor.SetMode(cursor.CursorStatic)

	s := spinner.New()

	m := descriptionScreenModel{
		cardID:    cardID,
		cardTitle: cardTitle,
		textarea:  ta,
		spinner:   s,
		loading:   true,
		mode:      modeNormal,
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

func (m descriptionScreenModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		tea.WindowSize(),
		cache.QueryCachedDescription(m.cardID),
		m.spinner.Tick,
	}
	if m.bgTimerActive {
		cmds = append(cmds, m.bgTimer.Start())
	}
	return tea.Batch(cmds...)
}

func (m descriptionScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(m.width - 10)
		m.textarea.SetHeight(m.height - 10)
		return m, nil

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}

		switch m.mode {
		case modeHelp:
			m.mode = modeNormal
			return m, nil
		case modeCommand:
			return m.handleCommandMode(msg)
		case modeInsert:
			return m.handleInsertMode(msg)
		case modeSearch:
			return m.handleSearchMode(msg)
		default:
			return m.handleNormalMode(msg)
		}

	case cache.QueryCachedDescriptionMessage:
		if msg.Err == nil && msg.Found {
			m.hasCached = true
			m.loading = false
			cleaned := cleanMarkdownLinks(msg.Description)
			m.original = cleaned
			m.textarea.SetValue(cleaned)
			m.textarea.CursorStart()
			m.sendKeys(tea.KeyMsg{Type: tea.KeyCtrlHome})
		}
		// Always fetch fresh from API
		m.fetching = true
		return m, commands.ViewDescription(m.cardID)

	case commands.ViewDescriptionMessage:
		m.loading = false
		m.fetching = false
		if msg.Err != nil {
			return m, nil
		}
		cleaned := cleanMarkdownLinks(msg.Description)
		m.original = cleaned
		m.textarea.SetValue(cleaned)
		m.textarea.CursorStart()
		m.sendKeys(tea.KeyMsg{Type: tea.KeyCtrlHome})
		// Update cache with fresh description
		return m, cache.CacheDescription(m.cardID, msg.Description)

	case cache.CacheDescriptionMessage:
		return m, nil

	case clearStatusMsg:
		m.statusMessage = ""
		return m, nil

	case commands.UpdateDescriptionMessage:
		m.saving = false
		if msg.Err != nil {
			m.popAfterSave = false
			errText := msg.Err.Error()
			if len(errText) > 60 {
				errText = errText[:60] + "…"
			}
			m.statusMessage = styles.ErrorStatusMessageStyle("Save failed: " + errText)
			return m, clearStatusAfter(3 * time.Second)
		}
		m.original = m.textarea.Value()
		if m.popAfterSave {
			m.popAfterSave = false
			return tui.RootScreen.PopScreen()
		}
		m.statusMessage = styles.StatusMessageStyle("Saved")
		return m, tea.Batch(
			cache.CacheDescription(m.cardID, m.textarea.Value()),
			clearStatusAfter(2*time.Second),
		)

	case RevertDescriptionMessage:
		cleaned := cleanMarkdownLinks(msg.Description)
		m.textarea.SetValue(cleaned)
		m.textarea.CursorStart()
		m.sendKeys(tea.KeyMsg{Type: tea.KeyCtrlHome})
		m.saving = true
		m.statusMessage = ""
		return m, tea.Batch(
			m.spinner.Tick,
			commands.UpdateDescription(m.cardID, msg.Description),
		)

	case timer.TickMsg:
		if m.bgTimerActive {
			var cmd tea.Cmd
			m.bgTimer, cmd = m.bgTimer.Update(msg)
			// Persist remaining time so timer screen picks up correctly
			remainingSeconds := int(m.bgTimer.Timeout.Seconds())
			config.SetCachedTimerState(remainingSeconds, m.bgFocused)

			// Update systray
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
				// Focus session completed — save it to the database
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
		if m.loading || m.fetching || m.saving {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	}

	if !m.loading {
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m *descriptionScreenModel) enterInsertMode() tea.Cmd {
	m.mode = modeInsert
	m.textarea.Cursor.SetMode(cursor.CursorBlink)
	return textarea.Blink
}

func (m *descriptionScreenModel) sendKeys(keys ...tea.KeyMsg) {
	for _, k := range keys {
		m.textarea, _ = m.textarea.Update(k)
	}
}

// getCount returns the accumulated count (default 1) and whether it was explicit, then resets the buffer.
func (m *descriptionScreenModel) getCount() (int, bool) {
	if m.countBuf == "" {
		return 1, false
	}
	n, err := strconv.Atoi(m.countBuf)
	m.countBuf = ""
	if err != nil || n < 1 {
		return 1, false
	}
	return n, true
}

func (m descriptionScreenModel) handleNormalMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()

	// Accumulate digit prefix (1-9 start, 0-9 continue)
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' && m.pendingKey == "" {
		m.countBuf += k
		return m, nil
	}
	if len(k) == 1 && k[0] == '0' && m.countBuf != "" && m.pendingKey == "" {
		m.countBuf += k
		return m, nil
	}

	// Handle pending multi-key sequences (dd, gg, etc.)
	if m.pendingKey != "" {
		seq := m.pendingKey + k
		m.pendingKey = ""
		count, _ := m.getCount()
		switch seq {
		case "dd": // delete line(s)
			for i := 0; i < count; i++ {
				m.deleteLine()
			}
			// Re-set value to force textarea to recalculate visible lines,
			// then restore cursor position via byte offset so viewport stays put.
			targetLine := m.textarea.Line()
			val := m.textarea.Value()
			// Compute byte offset of targetLine start
			offset := 0
			lines := strings.Split(val, "\n")
			for i := 0; i < targetLine && i < len(lines); i++ {
				offset += len(lines[i]) + 1
			}
			m.textarea.SetValue(val)
			m.moveCursorToOffset(offset)
			return m, nil
		case "gg": // top of file
			m.sendKeys(tea.KeyMsg{Type: tea.KeyCtrlHome})
			return m, nil
		}
		// Unknown sequence — discard
		m.countBuf = ""
		return m, nil
	}

	// Keys that start multi-key sequences
	switch k {
	case "d", "g":
		m.pendingKey = k
		return m, nil
	}

	count, hasCount := m.getCount()

	switch k {
	// -- entering insert mode --
	case "i": // insert before cursor
		return m, m.enterInsertMode()
	case "a": // append after cursor
		if m.textarea.LineInfo().ColumnOffset < m.textarea.LineInfo().Width {
			m.sendKeys(tea.KeyMsg{Type: tea.KeyRight})
		}
		return m, m.enterInsertMode()
	case "I": // insert at beginning of line
		m.sendKeys(tea.KeyMsg{Type: tea.KeyHome})
		return m, m.enterInsertMode()
	case "A": // append at end of line
		m.sendKeys(tea.KeyMsg{Type: tea.KeyEnd})
		return m, m.enterInsertMode()
	case "o": // open line below
		m.sendKeys(tea.KeyMsg{Type: tea.KeyEnd}, tea.KeyMsg{Type: tea.KeyEnter})
		return m, m.enterInsertMode()
	case "O": // open line above
		m.sendKeys(tea.KeyMsg{Type: tea.KeyHome}, tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyUp})
		return m, m.enterInsertMode()

	// -- search --
	case "/":
		m.mode = modeSearch
		m.searchBuf = ""
		return m, nil
	case "n": // next match
		if m.searchTerm != "" {
			m.findAllMatches(m.searchTerm)
			m.matchIdx = m.closestMatchIndex(1)
			m.navigateMatch(0)
		}
		return m, nil
	case "N": // previous match
		if m.searchTerm != "" {
			m.findAllMatches(m.searchTerm)
			m.matchIdx = m.closestMatchIndex(-1)
			m.navigateMatch(0)
		}
		return m, nil

	// -- version history --
	case "v":
		if m.bgTimerActive {
			remainingSeconds := int(m.bgTimer.Timeout.Seconds())
			return tui.RootScreen.PushScreen(m, NewHistoryScreenWithTimer(
				m.cardID, m.cardTitle,
				remainingSeconds, m.bgFocused,
				int(m.bgFocusDur.Minutes()), int(m.bgBreakDur.Minutes()),
				m.bgBoardTitle, m.bgBoardId, m.bgChainLength,
			))
		}
		return tui.RootScreen.PushScreen(m, NewHistoryScreen(m.cardID, m.cardTitle))

	// -- back / quit (consistent with other screens) --
	case "b":
		return tui.RootScreen.PopScreen()
	case "q":
		return m, tea.Quit

	// -- command mode --
	case ":":
		m.mode = modeCommand
		m.commandBuf = ""
		return m, nil

	// -- editing in normal mode --
	case "x": // delete character(s) under cursor
		for i := 0; i < count; i++ {
			m.sendKeys(tea.KeyMsg{Type: tea.KeyDelete})
		}
		return m, nil
	case "u": // undo
		for i := 0; i < count; i++ {
			m.textarea, _ = m.textarea.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
		}
		return m, nil

	// -- jump navigation --
	case "G": // go to line N, or last line if no count
		if hasCount {
			m.goToLine(count)
		} else {
			m.goToLine(m.textarea.LineCount())
		}
		return m, nil
	}

	// vim hjkl / w / e / 0 / $ navigation
	if navMsg, ok := vimNavKeys[msg.String()]; ok {
		for i := 0; i < count; i++ {
			m.sendKeys(navMsg)
		}
		return m, nil
	}

	// arrow keys pass through directly
	switch msg.Type {
	case tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd:
		for i := 0; i < count; i++ {
			m.sendKeys(msg)
		}
		return m, nil
	}

	return m, nil
}

// deleteLine deletes the current line (like vim dd).
func (m *descriptionScreenModel) deleteLine() {
	// Select entire line: go to start, delete to end, then remove the newline
	m.sendKeys(tea.KeyMsg{Type: tea.KeyHome})
	// Delete from cursor to end of line
	m.textarea, _ = m.textarea.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	// If there's a line below, delete the newline to merge; otherwise delete backward
	if m.textarea.Line() < m.textarea.LineCount()-1 {
		m.sendKeys(tea.KeyMsg{Type: tea.KeyDelete})
	} else if m.textarea.Line() > 0 {
		// Last line — delete the newline before it
		m.sendKeys(tea.KeyMsg{Type: tea.KeyBackspace})
	}
}

// goToLine moves the cursor to line n (1-indexed, like vim).
// Uses Update() with key messages so the viewport scrolls along with the cursor.
func (m *descriptionScreenModel) goToLine(n int) {
	lineCount := m.textarea.LineCount()
	target := n - 1 // 0-indexed
	if target < 0 {
		target = 0
	}
	if target >= lineCount {
		target = lineCount - 1
	}

	down := tea.KeyMsg{Type: tea.KeyDown}
	up := tea.KeyMsg{Type: tea.KeyUp}

	// Send key messages via Update so viewport scrolls too.
	// Loop until Line() reaches target; wrapped lines may need multiple presses.
	maxIter := lineCount * 20
	if target > m.textarea.Line() {
		for i := 0; i < maxIter && m.textarea.Line() < target; i++ {
			m.textarea, _ = m.textarea.Update(down)
		}
	} else if target < m.textarea.Line() {
		for i := 0; i < maxIter && m.textarea.Line() > target; i++ {
			m.textarea, _ = m.textarea.Update(up)
		}
	}
	m.textarea.CursorStart()
}

func (m descriptionScreenModel) handleInsertMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyEsc {
		m.mode = modeNormal
		m.textarea.Cursor.SetMode(cursor.CursorStatic)
		// Auto-save if there are changes
		if m.textarea.Value() != m.original {
			m.saving = true
			return m, tea.Batch(
				m.spinner.Tick,
				commands.UpdateDescription(m.cardID, m.textarea.Value()),
			)
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	return m, cmd
}

func (m descriptionScreenModel) handleSearchMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.searchBuf = ""
		m.matches = nil
		m.matchIdx = 0
		return m, nil
	case tea.KeyEnter:
		m.mode = modeNormal
		m.searchTerm = m.searchBuf
		m.searchBuf = ""
		// matches and matchIdx are already set by incremental search
		return m, nil
	case tea.KeyBackspace:
		if len(m.searchBuf) > 0 {
			m.searchBuf = m.searchBuf[:len(m.searchBuf)-1]
		}
		if len(m.searchBuf) == 0 {
			m.mode = modeNormal
			m.matches = nil
			m.matchIdx = 0
			return m, nil
		}
		// Incremental search with updated buffer
		m.findAllMatches(m.searchBuf)
		if len(m.matches) > 0 {
			m.matchIdx = 0
			m.moveCursorToOffset(m.matches[0])
		}
		return m, nil
	default:
		m.searchBuf += msg.String()
		// Incremental search
		m.findAllMatches(m.searchBuf)
		if len(m.matches) > 0 {
			m.matchIdx = 0
			m.moveCursorToOffset(m.matches[0])
		}
		return m, nil
	}
}

// findAllMatches finds all occurrences of term in the textarea value.
func (m *descriptionScreenModel) findAllMatches(term string) {
	m.matches = nil
	m.matchIdx = 0
	if term == "" {
		return
	}

	value := m.textarea.Value()
	start := 0
	for {
		idx := strings.Index(value[start:], term)
		if idx < 0 {
			break
		}
		m.matches = append(m.matches, start+idx)
		start += idx + 1
	}
}

// cursorOffset returns the current cursor position as a byte offset into the textarea value.
func (m *descriptionScreenModel) cursorOffset() int {
	value := m.textarea.Value()
	lines := strings.Split(value, "\n")
	curLine := m.textarea.Line()
	curCol := m.textarea.LineInfo().ColumnOffset

	offset := 0
	for i := 0; i < curLine && i < len(lines); i++ {
		offset += len(lines[i]) + 1
	}
	offset += curCol
	return offset
}

// closestMatchIndex finds the match index closest to cursor in the given direction.
// dir=1 for forward (next match after cursor), dir=-1 for backward.
func (m *descriptionScreenModel) closestMatchIndex(dir int) int {
	if len(m.matches) == 0 {
		return 0
	}
	offset := m.cursorOffset()
	if dir > 0 {
		for i, pos := range m.matches {
			if pos > offset {
				return i
			}
		}
		return 0 // wrap to first
	}
	for i := len(m.matches) - 1; i >= 0; i-- {
		if m.matches[i] < offset {
			return i
		}
	}
	return len(m.matches) - 1 // wrap to last
}

// navigateMatch moves to match at matchIdx + dir, wrapping around.
func (m *descriptionScreenModel) navigateMatch(dir int) {
	if len(m.matches) == 0 {
		return
	}

	m.matchIdx += dir
	if m.matchIdx >= len(m.matches) {
		m.matchIdx = 0
	} else if m.matchIdx < 0 {
		m.matchIdx = len(m.matches) - 1
	}

	m.moveCursorToOffset(m.matches[m.matchIdx])
}

// moveCursorToOffset navigates the textarea cursor to a byte offset.
func (m *descriptionScreenModel) moveCursorToOffset(offset int) {
	lines := strings.Split(m.textarea.Value(), "\n")

	targetLine := 0
	remaining := offset
	for i, line := range lines {
		if remaining <= len(line) {
			targetLine = i
			break
		}
		remaining -= len(line) + 1
		targetLine = i + 1
	}
	targetCol := remaining

	m.sendKeys(tea.KeyMsg{Type: tea.KeyCtrlHome})
	for i := 0; i < targetLine; i++ {
		m.sendKeys(tea.KeyMsg{Type: tea.KeyDown})
	}
	m.textarea.SetCursor(targetCol)
}

func (m descriptionScreenModel) handleCommandMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.commandBuf = ""
		return m, nil
	case tea.KeyEnter:
		return m.execCommand()
	case tea.KeyBackspace:
		if len(m.commandBuf) > 0 {
			m.commandBuf = m.commandBuf[:len(m.commandBuf)-1]
		}
		if len(m.commandBuf) == 0 {
			m.mode = modeNormal
		}
		return m, nil
	default:
		m.commandBuf += msg.String()
		return m, nil
	}
}

func (m descriptionScreenModel) execCommand() (tea.Model, tea.Cmd) {
	cmd := m.commandBuf
	m.commandBuf = ""
	m.mode = modeNormal

	switch cmd {
	case "w":
		if m.textarea.Value() != m.original {
			m.saving = true
			return m, tea.Batch(
				m.spinner.Tick,
				commands.UpdateDescription(m.cardID, m.textarea.Value()),
			)
		}
		m.statusMessage = styles.StatusMessageStyle("No changes")
		return m, clearStatusAfter(2 * time.Second)
	case "q":
		return tui.RootScreen.PopScreen()
	case "wq":
		if m.textarea.Value() != m.original {
			m.saving = true
			m.popAfterSave = true
			return m, tea.Batch(
				m.spinner.Tick,
				commands.UpdateDescription(m.cardID, m.textarea.Value()),
			)
		}
		return tui.RootScreen.PopScreen()
	case "q!":
		return tui.RootScreen.PopScreen()
	case "help":
		m.mode = modeHelp
		return m, nil
	}

	return m, nil
}

func (m descriptionScreenModel) View() string {
	if m.mode == modeHelp {
		return lipgloss.NewStyle().
			Padding(1, 4).
			Width(m.width).
			Height(m.height).
			Render(helpText)
	}

	var sb strings.Builder

	sb.WriteString("card: ")
	sb.WriteString(activeForegroundBold.Render(m.cardTitle))
	sb.WriteString("\n\n")
	sb.WriteString(titleStyle.Render("description"))
	if m.bgTimerActive {
		timerText := bgTimerMMSS(m.bgTimer.Timeout)
		if !m.bgFocused {
			timerText += " (break)"
		}
		sb.WriteString("  " + styles.SubtleStyle.Render(timerText))
	}
	if m.statusMessage != "" {
		sb.WriteString("  " + m.statusMessage)
	}
	sb.WriteString("\n\n")

	if m.loading && !m.hasCached {
		sb.WriteString(m.spinner.View() + " Loading description...")
	} else {
		sb.WriteString(m.textarea.View())
	}

	sb.WriteString("\n\n")

	if !m.loading && !m.saving && m.textarea.Value() != m.original {
		sb.WriteString(styles.WarningStyle.Render("(unsaved changes)"))
		sb.WriteString("\n")
	}

	mainContent := sb.String()

	// Command line or mode indicator (rendered above footer)
	var cmdLine string
	switch m.mode {
	case modeCommand:
		cmdLine = ":" + m.commandBuf
	case modeSearch:
		cmdLine = "/" + m.searchBuf
		if len(m.matches) > 0 {
			cmdLine += styles.SubtleStyle.Render(fmt.Sprintf("  [%d matches]", len(m.matches)))
		} else if len(m.searchBuf) > 0 {
			cmdLine += styles.ErrorStyle.Render("  [no match]")
		}
	case modeInsert:
		cmdLine = styles.WarningStyle.Render("-- INSERT --")
	case modeNormal:
		if m.searchTerm != "" && len(m.matches) > 0 {
			cmdLine = styles.SubtleStyle.Render(fmt.Sprintf("[%d/%d]", m.matchIdx+1, len(m.matches)))
		}
	}

	// Footer: hide when in command, search, or insert mode
	showFooter := m.mode != modeCommand && m.mode != modeSearch && m.mode != modeInsert
	footer := ""
	if showFooter {
		footer = styles.SubtleStyle.Render("b back  v history  :help for shortcuts")
	}

	// Build bottom section (cmdLine + footer)
	var bottomParts []string
	if cmdLine != "" {
		bottomParts = append(bottomParts, cmdLine)
	}
	if footer != "" {
		bottomParts = append(bottomParts, footer)
	}
	bottom := strings.Join(bottomParts, "\n")
	if bottom == "" {
		bottom = " " // ensure at least one line for layout
	}

	// Render main content with padding, no fixed height
	renderedMain := lipgloss.NewStyle().
		Padding(1, 4, 0, 4).
		Width(m.width).
		Render(mainContent)

	// Count rendered lines
	mainRenderedLines := strings.Count(renderedMain, "\n") + 1
	bottomLines := strings.Count(bottom, "\n") + 1

	// Filler to push footer to the very bottom of the terminal
	fillerLines := m.height - mainRenderedLines - bottomLines
	if fillerLines < 0 {
		fillerLines = 0
	}

	// Render bottom with same horizontal padding
	renderedBottom := lipgloss.NewStyle().
		PaddingLeft(4).
		Render(bottom)

	rendered := renderedMain + strings.Repeat("\n", fillerLines) + renderedBottom

	if m.fetching || m.saving {
		rendered = strings.Replace(rendered, "    card:", "  "+m.spinner.View()+" card:", 1)
	}

	return rendered
}

func bgTimerMMSS(d time.Duration) string {
	totalSeconds := int(d.Seconds())
	minutes := totalSeconds / 60
	seconds := totalSeconds % 60
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}
