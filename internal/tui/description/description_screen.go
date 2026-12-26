package description

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	trelloapi "github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/commands"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/internal/tui"
	"github.com/kelvinluime/fora/internal/tui/common"
	"github.com/kelvinluime/fora/internal/tui/emi"
	"github.com/kelvinluime/fora/styles"
	"github.com/muesli/termenv"
)

// vim-like modes
const (
	modeNormal = iota
	modeInsert
	modeCommand
	modeSearch
	modeHelp
	modeAttachments // navigating the attachments panel
)

type descriptionScreenModel struct {
	cardID        string
	sourceCardID  string // for mirror cards: the original card's ID; used for writes
	cardTitle     string
	textarea      textarea.Model
	spinner       spinner.Model
	loading       bool
	fetching      bool
	saving        bool
	hasCached     bool
	width         int
	height        int
	original      string
	mode          int
	commandBuf    string
	paletteIdx    int // highlighted palette row in command mode; -1 = run typed text
	searchBuf     string
	searchTerm    string
	matches       []int // byte offsets of all matches
	matchIdx      int   // current match index (0-based)
	pendingKey    string
	countBuf      string // numeric prefix for repeat count (e.g. "5" in 5j)
	statusMessage string
	popAfterSave  bool // :wq — pop screen after save completes

	// Attachments panel
	attachments   []*trelloapi.Attachment
	attachmentIdx int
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

	// descHelpSections is the keymap shown by "?" / ":help", rendered through
	// common.HelpOverlay so it looks and dismisses like every other screen's help.
	descHelpSections = []common.HelpSection{
		{Title: "Normal mode", Rows: [][2]string{
			{"h j k l", "move left / down / up / right"},
			{"w e", "word forward / end"},
			{"0 $", "start / end of line"},
			{"g G", "top / bottom of file"},
		}},
		{Title: "Insert mode", Rows: [][2]string{
			{"i", "insert before cursor"},
			{"a", "append after cursor"},
			{"I A", "insert / append at line start / end"},
			{"o O", "open line below / above"},
			{"Esc", "exit insert (auto-saves)"},
		}},
		{Title: "Editing", Rows: [][2]string{
			{"x", "delete character"},
			{"dd", "delete line"},
			{"u", "undo"},
		}},
		{Title: "Search", Rows: [][2]string{
			{"/", "search forward"},
			{"n N", "next / previous match"},
		}},
		{Title: "Navigation", Rows: [][2]string{
			{"space", "pause / resume (only on the active card's notes)"},
			{"b", "back to tasks"},
			{"v", "version history"},
			{"p", "open email in browser"},
			{"q", "quit"},
		}},
		{Title: "Command mode (:)", Rows: [][2]string{
			{":", "command palette — type to filter, tab to cycle"},
			{":w", "manual save"},
			{":wq", "save and quit"},
			{":q", "quit"},
			{":q!", "quit without saving"},
			{":pause", "pause / resume the running session"},
			{":skip", "skip to the next focus / break block"},
			{":reset", "restart the current block"},
			{"? :help", "show this help"},
		}},
	}
)

// paletteCommand is one entry in the ":" command palette.
type paletteCommand struct {
	name string
	desc string
}

// paletteCommands lists every ":" command, in the order the palette shows them.
// execCommand is the source of truth for what each one does.
var paletteCommands = []paletteCommand{
	{"w", "save"},
	{"wq", "save and quit"},
	{"q", "quit"},
	{"q!", "quit without saving"},
	{"pause", "pause / resume the timer"},
	{"skip", "skip to the next block"},
	{"reset", "restart the current block"},
	{"help", "all keybindings"},
}

// paletteMatches returns the palette entries whose name is prefixed by buf.
// An empty buf matches everything.
func paletteMatches(buf string) []paletteCommand {
	if buf == "" {
		return paletteCommands
	}
	var out []paletteCommand
	for _, c := range paletteCommands {
		if strings.HasPrefix(c.name, buf) {
			out = append(out, c)
		}
	}
	return out
}

// markdownLinkRe matches [text](url) or [text](url "title") markdown links.
var markdownLinkRe = regexp.MustCompile(`\[([^\]]+)\]\([^\s)]+(?:\s+"[^"]*")?\)`)

// CleanMarkdownLinks replaces markdown links with just their display text.
func CleanMarkdownLinks(s string) string {
	return markdownLinkRe.ReplaceAllString(s, "$1")
}

// ansiCSIRe matches a single ANSI CSI escape sequence — e.g. "\x1b[0m" or
// "\x1b[48;2;255;0;0m" — as inserted by the textarea's own rendering
// (cursor highlight, syntax coloring). These can land in the middle of a
// URL's characters (e.g. the cursor sitting on the "h" of "https://..."
// splits it into "h" + reset-code + "ttps://..."), which would otherwise
// break a plain-text URL match entirely.
var ansiCSIRe = regexp.MustCompile("\x1b\\[[0-9;]*[a-zA-Z]")

// stripANSI removes ANSI CSI escape sequences from s, returning the plain
// text and a mapping from each byte of that plain text back to its byte
// offset in s, so a match found in the plain text can be translated back
// to the corresponding (possibly ANSI-styled) span of the original string.
func stripANSI(s string) (clean string, toOrig []int) {
	var b strings.Builder
	i := 0
	for i < len(s) {
		if loc := ansiCSIRe.FindStringIndex(s[i:]); loc != nil && loc[0] == 0 {
			i += loc[1]
			continue
		}
		b.WriteByte(s[i])
		toOrig = append(toOrig, i)
		i++
	}
	return b.String(), toOrig
}

// bareURLRe matches a bare http(s) URL up to the first whitespace, against
// already-ANSI-stripped text.
var bareURLRe = regexp.MustCompile(`https?://[^\s]+`)

// textareaLinePrompt is the string bubbles/textarea prepends to every
// rendered line (see the ta.Prompt assignment in newDescriptionScreen —
// keep the two in sync). A soft-wrapped URL's continuation line therefore
// starts with this prompt before the URL's own remaining text, so
// findURLSpans must skip past it when checking whether that line
// continues the URL, and HyperlinkURLs must strip it back out of the OSC
// 8 URI target (it stays in the visible link text, where it belongs).
const textareaLinePrompt = " "

type urlSpan struct{ start, end int }

// findURLSpans locates bare URLs in clean (ANSI-free) text, extending a
// match across a single embedded newline — the textarea soft-wraps long
// lines by inserting one, so a URL that wraps mid-word still needs to be
// recognized as one continuous URL spanning both visual lines (HyperlinkURLs
// then hyperlinks each of those lines separately targeting it — see there
// for why) — but stopping at a blank-line paragraph break (two consecutive
// newlines) or real whitespace, so two URLs on their own separate lines are
// never merged into one. A continuation line's own textareaLinePrompt (see
// above) is skipped over before that check, rather than being mistaken for
// literal URL content.
func findURLSpans(clean string) []urlSpan {
	var spans []urlSpan
	pos := 0
	for {
		loc := bareURLRe.FindStringIndex(clean[pos:])
		if loc == nil {
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		for end < len(clean) && clean[end] == '\n' && !(end+1 < len(clean) && clean[end+1] == '\n') {
			contStart := end + 1
			if strings.HasPrefix(clean[contStart:], textareaLinePrompt) {
				contStart += len(textareaLinePrompt)
			}
			j := contStart
			for j < len(clean) && clean[j] != '\n' && clean[j] != ' ' && clean[j] != '\t' {
				j++
			}
			if j == contStart {
				break
			}
			end = j
		}
		spans = append(spans, urlSpan{start, end})
		pos = end
	}
	return spans
}

// terminalSupportsHyperlinks reports whether the current terminal is known
// to render OSC 8 hyperlinks rather than printing the raw escape bytes.
// macOS's built-in Terminal.app doesn't implement OSC 8 at all — emitting
// it there produces visible escape-code garbage in place of the link, and
// that garbage also breaks Terminal.app's own separate, unrelated feature
// of auto-detecting and Cmd+double-clicking plain-text URLs. Skipping
// hyperlinking there falls back to plain, readable (and still
// Cmd+double-click-able via Terminal's own detection) URL text instead.
func terminalSupportsHyperlinks() bool {
	return os.Getenv("TERM_PROGRAM") != "Apple_Terminal"
}

// HyperlinkURLs wraps bare URLs in already-rendered (ANSI-styled) text with
// OSC 8 escape sequences, so terminals that support it (iTerm2, WezTerm,
// Kitty, Ghostty, etc.) render them as clickable links. Trailing punctuation
// (e.g. a sentence-ending period) is left outside the link. URL detection
// runs against ANSI-stripped text (see stripANSI) so the textarea's own
// cursor/style codes landing inside a URL don't break the match, and a
// soft-wrapped URL is still linked in full (see findURLSpans) rather than
// only its first visual line. On a terminal known not to support OSC 8 (see
// terminalSupportsHyperlinks), returns s unchanged.
// hyperlinkWithID returns an OSC 8 hyperlink like termenv.Hyperlink, but
// tags it with the spec's optional "id" parameter. When several separately
// opened-and-closed spans (e.g. each wrapped line of one long URL) share the
// same id, terminals that implement this part of the spec treat them as one
// logical link — highlighting every line together on hover instead of only
// the specific line the mouse is over.
func hyperlinkWithID(uri, id, name string) string {
	return termenv.OSC + "8;id=" + id + ";" + uri + termenv.ST + name + termenv.OSC + "8;;" + termenv.ST
}

func HyperlinkURLs(s string) string {
	if !terminalSupportsHyperlinks() {
		return s
	}
	clean, toOrig := stripANSI(s)
	spans := findURLSpans(clean)
	if len(spans) == 0 {
		return s
	}

	var out strings.Builder
	prevOrig := 0
	for spanIdx, sp := range spans {
		cleanSpan := clean[sp.start:sp.end]
		trimmed := strings.TrimRight(cleanSpan, ".,;:!?)]}'\"")
		if trimmed == "" {
			continue
		}
		trimLen := len(cleanSpan) - len(trimmed)
		// The URI target must be the real URL, never the wrap-inserted
		// newline (plus the next line's own textareaLinePrompt — see
		// findURLSpans) that findURLSpans allowed through so the *visible*
		// text could still span both wrapped lines.
		uri := strings.ReplaceAll(trimmed, "\n"+textareaLinePrompt, "")
		uri = strings.ReplaceAll(uri, "\n", "")

		origStart := toOrig[sp.start]
		linkEnd := toOrig[sp.end-1-trimLen] + 1
		fullEnd := toOrig[sp.end-1] + 1

		out.WriteString(s[prevOrig:origStart])
		// Wrap each physical line of the (possibly wrap-spanning) visible
		// name in its own self-contained open/close pair, rather than one
		// pair spanning the embedded newline. A hyperlink left "open"
		// across a newline is at the mercy of whatever else touches the
		// byte stream before the eventual close — in this screen's case,
		// the final lipgloss.Width() render pads every line out to the
		// box's full width with plain trailing spaces, and those padding
		// spaces landed inside the still-open link, rendering as a
		// visibly underlined gap after the real text.
		name := s[origStart:linkEnd]
		segs := strings.Split(name, "\n")
		// Tag multi-line spans with a shared group id (see hyperlinkWithID)
		// so a terminal implementing that part of the OSC 8 spec still
		// highlights every wrapped line together on hover, even though each
		// is opened and closed independently. A single-line span has
		// nothing to group, so it keeps using plain termenv.Hyperlink.
		id := fmt.Sprintf("fora-hl-%d", spanIdx)
		for i, seg := range segs {
			if i > 0 {
				out.WriteByte('\n')
				// The continuation line's own textareaLinePrompt is
				// whitespace, not part of the URL — leave it unlinked
				// rather than underlining a gap before the real text.
				if strings.HasPrefix(seg, textareaLinePrompt) {
					out.WriteString(seg[:len(textareaLinePrompt)])
					seg = seg[len(textareaLinePrompt):]
				}
			}
			if len(segs) > 1 {
				out.WriteString(hyperlinkWithID(uri, id, seg))
			} else {
				out.WriteString(termenv.Hyperlink(uri, seg))
			}
		}
		out.WriteString(s[linkEnd:fullEnd])
		prevOrig = fullEnd
	}
	out.WriteString(s[prevOrig:])
	return out.String()
}

type clearStatusMsg struct{}

func clearStatusAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg {
		return clearStatusMsg{}
	})
}

func NewDescriptionScreen(cardID, cardTitle string) descriptionScreenModel {
	return newDescriptionScreen(cardID, cardTitle)
}

func newDescriptionScreen(cardID, cardTitle string) descriptionScreenModel {
	ta := textarea.New()
	ta.Placeholder = "No description..."
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.MaxHeight = 0
	// bubbles' default Prompt ("┃ ") is purely decorative and was never an
	// intentional choice here — worse, a mouse selection spanning multiple
	// lines in the terminal copies it too, along with whatever's on
	// screen (e.g. a wrapped URL copied as "...long-pa ┃ th/"). Blank
	// it out, matching the 1-column indent used by the title/spinner/status
	// lines elsewhere in this screen's View() so text aligns with them
	// instead of sitting one column further right.
	ta.Prompt = " "
	ta.Focus()
	ta.Cursor.SetMode(cursor.CursorStatic)

	// Apply design system colors — remove default borders/prompts
	clean := lipgloss.NewStyle()
	ta.FocusedStyle.Base = clean
	ta.BlurredStyle.Base = clean
	ta.FocusedStyle.Prompt = clean
	ta.BlurredStyle.Prompt = clean
	ta.FocusedStyle.Text = lipgloss.NewStyle().Foreground(styles.DsignText)
	ta.BlurredStyle.Text = lipgloss.NewStyle().Foreground(styles.DsignMuted)
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle().Background(styles.DsignDivider)
	ta.BlurredStyle.CursorLine = clean
	ta.FocusedStyle.Placeholder = styles.DMutedStyle
	ta.BlurredStyle.Placeholder = styles.DMutedStyle
	ta.FocusedStyle.EndOfBuffer = clean
	ta.BlurredStyle.EndOfBuffer = clean
	// Normal-mode cursor: brand-red block
	ta.Cursor.Style = lipgloss.NewStyle().Background(styles.DsignBrand).Foreground(lipgloss.Color("#ffffff"))

	s := spinner.New()

	m := descriptionScreenModel{
		cardID:     cardID,
		cardTitle:  cardTitle,
		textarea:   ta,
		spinner:    s,
		loading:    true,
		mode:       modeNormal,
		paletteIdx: -1,
	}

	// Synchronous cached-description read so a card that's been opened before
	// shows its real content on the first render instead of a "Loading
	// description..." frame until the async read in Init() lands. The live
	// fetch still refreshes it.
	if desc, found, err := cache.QueryCachedDescriptionSync(cardID); err == nil && found {
		m.hasCached = true
		m.loading = false
		cleaned := CleanMarkdownLinks(desc)
		m.original = cleaned
		m.textarea.SetValue(cleaned)
		m.textarea.CursorStart()
		m.sendKeys(tea.KeyMsg{Type: tea.KeyCtrlHome})
	}

	// Synchronous cached-attachments read so the panel (and the textarea
	// height it reserves) is already in place on the first render instead of
	// popping in a beat later once the live fetch in Init() lands. The live
	// fetch still refreshes it. Must run before the SetHeight below so
	// textareaHeight() accounts for the panel.
	if atts, err := cache.QueryCachedCardAttachmentsSync(cardID); err == nil && len(atts) > 0 {
		m.attachments = atts
	}

	// Synchronous terminal size read (same syscall tea.WindowSize() uses) so
	// the very first render is already laid out at the real width instead of
	// flashing the 80-column fallback for one frame until the async
	// WindowSizeMsg from Init() lands. Mirrors every other screen's
	// constructor and the WindowSizeMsg handler below.
	if w, h := common.TerminalSizeSync(); w > 0 && h > 0 {
		m.width = w
		m.height = h
		m.textarea.SetWidth(w - 2)
		m.textarea.SetHeight(m.textareaHeight())
	}

	return m
}

func (m descriptionScreenModel) Init() tea.Cmd {
	return tea.Batch(
		tea.WindowSize(),
		cache.QueryCachedDescription(m.cardID),
		fetchAttachments(m.cardID),
		m.spinner.Tick,
	)
}

func (m descriptionScreenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(m.width - 2)
		m.textarea.SetHeight(m.textareaHeight())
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
		case modeAttachments:
			return m.handleAttachmentsMode(msg)
		default:
			return m.handleNormalMode(msg)
		}

	case cache.QueryCachedDescriptionMessage:
		if msg.Err == nil && msg.Found {
			m.hasCached = true
			m.loading = false
			cleaned := CleanMarkdownLinks(msg.Description)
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
		if msg.OriginalCardID != "" {
			m.sourceCardID = msg.OriginalCardID
			m.cardTitle = msg.CardTitle
		}
		cleaned := CleanMarkdownLinks(msg.Description)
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

	case fetchAttachmentsMsg:
		if msg.err == nil {
			m.attachments = msg.attachments
			m.textarea.SetHeight(m.textareaHeight())
			return m, cache.CacheCardAttachments(m.cardID, msg.attachments)
		}
		return m, nil

	case cache.CacheCardAttachmentsMessage:
		return m, nil

	case emi.OpenEmlMsg:
		if msg.Err != nil {
			errText := msg.Err.Error()
			if len(errText) > 60 {
				errText = errText[:60] + "…"
			}
			m.statusMessage = styles.ErrorStatusMessageStyle("Email: " + errText)
		} else {
			m.statusMessage = styles.StatusMessageStyle("Opened email in browser")
		}
		return m, clearStatusAfter(3 * time.Second)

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
		cleaned := CleanMarkdownLinks(msg.Description)
		m.textarea.SetValue(cleaned)
		m.textarea.CursorStart()
		m.sendKeys(tea.KeyMsg{Type: tea.KeyCtrlHome})
		m.saving = true
		m.statusMessage = ""
		return m, tea.Batch(
			m.spinner.Tick,
			commands.UpdateDescription(m.editCardID(), msg.Description),
		)

	case session.TickMsg:
		// The global session countdown advanced or changed state — re-render
		// so the header timer stays live while editing.
		return m, nil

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

// HoldsTimer keeps the clock counting while these are the notes for the card
// the session is on — editing that card's description is the focus work, not a
// detour from it. Notes opened for any other card from the task list are
// browsing, so the clock holds there.
//
// The comparison is against m.cardID, not editCardID(): the session stores the
// card as it was listed, which for a mirror is the mirror's own ID.
func (m descriptionScreenModel) HoldsTimer() bool {
	snap := session.Default.Snapshot()
	return snap.Running && m.cardID != "" && m.cardID == snap.CardID
}

// editCardID returns the card ID to use for writes. For mirror cards this is the
// original card's ID; for regular cards it's the card's own ID.
func (m descriptionScreenModel) editCardID() string {
	if m.sourceCardID != "" {
		return m.sourceCardID
	}
	return m.cardID
}

func (m *descriptionScreenModel) enterInsertMode() tea.Cmd {
	m.mode = modeInsert
	m.textarea.Cursor.Style = lipgloss.NewStyle().Background(styles.DsignBrand).Foreground(lipgloss.Color("#ffffff"))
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
	// Tab focuses the attachments panel (if any attachments exist).
	if msg.Type == tea.KeyTab && len(m.attachments) > 0 {
		m.mode = modeAttachments
		m.attachmentIdx = 0
		return m, nil
	}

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
			if m.textarea.Value() != m.original && !m.saving {
				m.saving = true
				return m, tea.Batch(m.spinner.Tick, commands.UpdateDescription(m.editCardID(), m.textarea.Value()))
			}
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
	// -- global session control --
	case " ": // pause / resume — only when these are the active session's notes
		if snap := session.Default.Snapshot(); snap.Running && !snap.Held {
			session.Default.Toggle()
		}
		return m, nil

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
		return tui.RootScreen.PushScreen(m, NewHistoryScreen(m.editCardID(), m.cardTitle, m.HoldsTimer()))

	// -- back / quit (consistent with other screens) --
	case "b":
		return tui.RootScreen.PopScreen()
	case "q":
		return m, tea.Quit

	// -- help overlay (":help" alias, matches every other screen's "?") --
	case "?":
		m.mode = modeHelp
		return m, nil

	// -- command mode --
	case ":":
		m.mode = modeCommand
		m.commandBuf = ""
		m.paletteIdx = -1
		m.textarea.SetHeight(m.textareaHeight()) // make room for the palette
		return m, nil

	// -- editing in normal mode --
	case "x": // delete character(s) under cursor
		for i := 0; i < count; i++ {
			m.sendKeys(tea.KeyMsg{Type: tea.KeyDelete})
		}
		if m.textarea.Value() != m.original && !m.saving {
			m.saving = true
			return m, tea.Batch(m.spinner.Tick, commands.UpdateDescription(m.editCardID(), m.textarea.Value()))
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

func (m descriptionScreenModel) handleAttachmentsMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyTab:
		m.mode = modeNormal
		return m, nil
	case tea.KeyUp:
		if m.attachmentIdx > 0 {
			m.attachmentIdx--
		}
		return m, nil
	case tea.KeyDown:
		if m.attachmentIdx < len(m.attachments)-1 {
			m.attachmentIdx++
		}
		return m, nil
	case tea.KeyEnter:
		if m.attachmentIdx < len(m.attachments) {
			att := m.attachments[m.attachmentIdx]
			m.mode = modeNormal
			if strings.HasSuffix(strings.ToLower(att.Name), ".eml") {
				m.statusMessage = styles.StatusMessageStyle("Opening email…")
				return m, emi.OpenCardEmlInBrowser(m.cardID)
			}
			if att.URL != "" {
				url := att.URL
				m.statusMessage = styles.StatusMessageStyle("Opening attachment…")
				return m, func() tea.Msg {
					_ = exec.Command("open", url).Run()
					return nil
				}
			}
		}
		return m, nil
	}

	// j/k navigation
	switch msg.String() {
	case "j":
		if m.attachmentIdx < len(m.attachments)-1 {
			m.attachmentIdx++
		}
	case "k":
		if m.attachmentIdx > 0 {
			m.attachmentIdx--
		}
	}
	return m, nil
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
				commands.UpdateDescription(m.editCardID(), m.textarea.Value()),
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

// exitCommandMode returns to normal mode and gives the palette's rows back to
// the textarea.
func (m *descriptionScreenModel) exitCommandMode() {
	m.mode = modeNormal
	m.commandBuf = ""
	m.paletteIdx = -1
	m.textarea.SetHeight(m.textareaHeight())
}

func (m descriptionScreenModel) handleCommandMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.exitCommandMode()
		return m, nil
	case tea.KeyEnter:
		return m.execCommand()
	case tea.KeyTab, tea.KeyDown:
		if n := len(paletteMatches(m.commandBuf)); n > 0 {
			m.paletteIdx = (m.paletteIdx + 1) % n
		}
		return m, nil
	case tea.KeyShiftTab, tea.KeyUp:
		if n := len(paletteMatches(m.commandBuf)); n > 0 {
			if m.paletteIdx <= 0 {
				m.paletteIdx = n - 1
			} else {
				m.paletteIdx--
			}
		}
		return m, nil
	case tea.KeyBackspace:
		if len(m.commandBuf) > 0 {
			m.commandBuf = m.commandBuf[:len(m.commandBuf)-1]
		}
		m.paletteIdx = -1
		if len(m.commandBuf) == 0 {
			m.exitCommandMode()
		}
		return m, nil
	default:
		m.commandBuf += msg.String()
		m.paletteIdx = -1
		return m, nil
	}
}

func (m descriptionScreenModel) execCommand() (tea.Model, tea.Cmd) {
	cmd := m.commandBuf
	if matches := paletteMatches(m.commandBuf); m.paletteIdx >= 0 && m.paletteIdx < len(matches) {
		cmd = matches[m.paletteIdx].name
	}
	m.commandBuf = ""
	m.paletteIdx = -1
	m.mode = modeNormal
	m.textarea.SetHeight(m.textareaHeight())

	switch cmd {
	case "w":
		if m.textarea.Value() != m.original {
			m.saving = true
			return m, tea.Batch(
				m.spinner.Tick,
				commands.UpdateDescription(m.editCardID(), m.textarea.Value()),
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
				commands.UpdateDescription(m.editCardID(), m.textarea.Value()),
			)
		}
		return tui.RootScreen.PopScreen()
	case "q!":
		return tui.RootScreen.PopScreen()
	case "pause", "skip", "reset":
		snap := session.Default.Snapshot()
		if !snap.Running {
			m.statusMessage = styles.StatusMessageStyle("No timer running")
			return m, clearStatusAfter(2 * time.Second)
		}
		if snap.Held {
			m.statusMessage = styles.StatusMessageStyle("Not this card's session")
			return m, clearStatusAfter(2 * time.Second)
		}
		var note string
		switch cmd {
		case "pause":
			session.Default.Toggle()
			if session.Default.Snapshot().Paused {
				note = "Session paused"
			} else {
				note = "Session resumed"
			}
		case "skip":
			session.Default.Skip()
			note = "Skipped to next block"
		case "reset":
			session.Default.Reset()
			note = "Timer reset"
		}
		m.statusMessage = styles.StatusMessageStyle(note)
		return m, clearStatusAfter(2 * time.Second)
	case "help":
		m.mode = modeHelp
		return m, nil
	}

	return m, nil
}

func (m descriptionScreenModel) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}

	if m.mode == modeHelp {
		return common.HelpOverlay("Description editor", descHelpSections, width, m.height)
	}

	// The editor mode shows bottom-left (Helix-style), not in the header — so
	// the header's timer + board crumb sit exactly where every other screen
	// puts them.
	var sb strings.Builder
	sb.WriteString(common.Header("description", common.HeaderRight(), width))
	sb.WriteString("\n")

	// Card title as subtitle
	sb.WriteString("\n " + styles.DTextBold.Render(m.cardTitle) + "\n")
	sb.WriteString(common.ThinRule(width))
	sb.WriteString("\n")

	if m.loading && !m.hasCached {
		sb.WriteString(" " + m.spinner.View() + " Loading description...")
	} else {
		sb.WriteString(HyperlinkURLs(m.textarea.View()))
	}

	// Attachments panel
	if len(m.attachments) > 0 {
		sb.WriteString("\n\n")
		sb.WriteString(attachmentsViewNew(m.attachments, m.attachmentIdx, m.mode == modeAttachments))
	} else {
		sb.WriteString("\n")
	}

	// Status/notice line — always emitted (blank when there's nothing to say)
	// so the rule and key bar below it never shift as it appears or clears.
	switch {
	case m.statusMessage != "":
		sb.WriteString(" " + m.statusMessage + "\n")
	case !m.loading && !m.saving && m.textarea.Value() != m.original:
		sb.WriteString(" " + styles.WarningStyle.Render("(unsaved changes)") + "\n")
	default:
		sb.WriteString("\n")
	}

	mainContent := sb.String()

	// Command line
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
	case modeNormal:
		if m.searchTerm != "" && len(m.matches) > 0 {
			cmdLine = styles.SubtleStyle.Render(fmt.Sprintf("[%d/%d]", m.matchIdx+1, len(m.matches)))
		}
	}

	showFooter := m.mode != modeCommand && m.mode != modeSearch && m.mode != modeAttachments
	var keyBar string
	switch {
	case m.mode == modeAttachments:
		keyBar = common.KeyBar("↑↓", "select", "enter", "open", "esc", "back to editor")
	default:
		// "space pause" only surfaces while the clock is actually counting here
		// — i.e. these are the active card's notes. On another card's notes the
		// session is held, and offering "pause" would misdescribe it.
		keys := []string{"i", "insert"}
		if snap := session.Default.Snapshot(); snap.Running && !snap.Held {
			keys = append(keys, "space", "pause")
		}
		keys = append(keys, "/", "search", "v", "history")
		if showFooter && len(m.attachments) > 0 {
			keys = append(keys, "tab", "attachments")
		}
		keys = append(keys, "b", "back", "?", "help")
		keyBar = common.KeyBar(keys...)
	}

	// Editor mode tag, bottom-left of the key bar (Helix-style). Only the two
	// text modes get one; command/search already show their ":"/"/" line, and
	// attachments mode has its own distinct key bar.
	switch m.mode {
	case modeNormal:
		keyBar = " " + styles.DKeyStyle.Render(" NOR ") + " " + keyBar
	case modeInsert:
		keyBar = " " + styles.DBrandKeyStyle.Render(" INS ") + " " + keyBar
	}

	// Build bottom. The command line is always emitted (blank when idle), and
	// in command mode the palette sits above it — both heights are reserved by
	// textareaHeight so the footer and header never shift.
	var bottomParts []string
	if m.mode == modeCommand {
		bottomParts = append(bottomParts, m.paletteView()...)
	}
	bottomParts = append(bottomParts, " "+cmdLine)
	bottomParts = append(bottomParts, keyBar)
	bottom := strings.Join(bottomParts, "\n")

	mainRenderedLines := strings.Count(mainContent, "\n") + 1
	bottomLines := strings.Count(bottom, "\n") + 1
	fillerLines := m.height - mainRenderedLines - bottomLines - 1
	if fillerLines < 0 {
		fillerLines = 0
	}

	spinnerPrefix := ""
	if m.fetching || m.saving {
		spinnerPrefix = m.spinner.View() + " "
	}
	_ = spinnerPrefix

	rendered := mainContent + strings.Repeat("\n", fillerLines) + common.ThinRule(width) + "\n" + bottom
	return common.RenderFrame(rendered, width, m.height)
}

// paletteView renders the ":" command palette. The block is a fixed height
// (paletteRows) so the footer never shifts as matches are filtered; the
// matching rows sit at the bottom, flush against the ":" input, with blank
// rows padding the top.
func (m descriptionScreenModel) paletteView() []string {
	matches := paletteMatches(m.commandBuf)
	rows := make([]string, m.paletteRows())
	offset := len(rows) - len(matches) // bottom-align
	for i, c := range matches {
		if offset+i < 0 {
			continue // window too short — drop the top matches
		}
		marker := "   "
		name := styles.DMutedStyle.Render(":" + c.name)
		if i == m.paletteIdx {
			marker = " " + styles.DBrandBold.Render("▌") + " "
			name = styles.DTextBold.Render(":" + c.name)
		}
		rows[offset+i] = marker + name + strings.Repeat(" ", 8-len(c.name)) + styles.DMutedStyle.Render(c.desc)
	}
	return rows
}

func attachmentsViewNew(atts []*trelloapi.Attachment, selectedIdx int, focused bool) string {
	var sb strings.Builder
	headerColor := styles.DsignMuted
	if focused {
		headerColor = styles.DsignText
	}
	header := lipgloss.NewStyle().Foreground(headerColor).Render("ATTACHMENTS")
	count := fmt.Sprintf("  %d attachments · tab to browse", len(atts))
	sb.WriteString(" " + header + styles.DMutedStyle.Render(count) + "\n")

	for i, att := range atts {
		ext := strings.ToUpper(strings.TrimPrefix(strings.ToLower(att.Name[max(0, len(att.Name)-4):]), "."))
		if len(ext) > 4 {
			ext = ext[:4]
		}
		isSelected := focused && i == selectedIdx
		if isSelected {
			tagStyle := styles.DBrandKeyStyle
			sb.WriteString(" " + styles.DBrandBold.Render("▌") + " " + tagStyle.Render(" "+ext+" ") + "  " + styles.DTextBold.Render(att.Name) + "\n")
		} else {
			tagStyle := lipgloss.NewStyle().Background(styles.DsignDivider).Foreground(styles.DsignText)
			sb.WriteString("   " + tagStyle.Render(" "+ext+" ") + "  " + styles.DMutedStyle.Render(att.Name) + "\n")
		}
	}
	return sb.String()
}

// attachmentsView renders the Trello-style attachments panel.
func attachmentsView(atts []*trelloapi.Attachment, selectedIdx int, focused bool) string {
	var sb strings.Builder

	headerColor := lipgloss.Color("8")
	if focused {
		headerColor = lipgloss.Color("12")
	}
	header := lipgloss.NewStyle().Bold(true).Foreground(headerColor).Render("Attachments")
	sb.WriteString(header + "\n")

	tagStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("0")).
		Background(lipgloss.Color("8")).
		Padding(0, 1)

	selectedTag := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("0")).
		Background(lipgloss.Color("12")).
		Padding(0, 1)

	nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("7"))
	selectedName := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))

	for i, att := range atts {
		ext := strings.ToUpper(strings.TrimPrefix(strings.ToLower(att.Name[max(0, len(att.Name)-4):]), "."))
		if len(ext) > 4 {
			ext = ext[:4]
		}

		isSelected := focused && i == selectedIdx
		var tag, name string
		if isSelected {
			tag = selectedTag.Render(ext)
			name = selectedName.Render(att.Name)
		} else {
			tag = tagStyle.Render(ext)
			name = nameStyle.Render(att.Name)
		}

		prefix := "  "
		if isSelected {
			prefix = "> "
		}
		sb.WriteString(prefix + tag + "  " + name + "\n")
	}

	return sb.String()
}

// paletteRows is the fixed height of the command palette in command mode: the
// whole command list, or fewer rows when the window is too short to also fit
// the editor chrome (so the header never scrolls off). Zero outside command
// mode. Both textareaHeight and paletteView use this so their geometry agrees.
func (m descriptionScreenModel) paletteRows() int {
	if m.mode != modeCommand {
		return 0
	}
	n := len(paletteCommands)
	// reserved-without-palette(9) + a minimum usable editor(3) + slack(1) = 13
	if fit := m.height - 13; fit < n {
		n = fit
	}
	if n < 0 {
		n = 0
	}
	return n
}

// textareaHeight computes the available rows for the textarea, reserving space
// for the header, footer, command palette, and attachments panel when present.
func (m descriptionScreenModel) textareaHeight() int {
	// header(2) + blank(1) + title(1) + thinRule(1) = 5
	// status/notice(1) + command line(1) + footer thinRule(1) + keyBar(1) = 4
	// The command line is always rendered (blank when idle) so entering ":"
	// never shifts the footer or scrolls the header off the top.
	reserved := 9
	if len(m.attachments) > 0 {
		// blank(1) + "ATTACHMENTS" header(1) + one line per attachment
		reserved += 2 + len(m.attachments)
	}
	reserved += m.paletteRows()
	h := m.height - reserved
	if h < 3 {
		h = 3
	}
	return h
}
