package description

import (
	"os"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	trelloapi "github.com/kelvinluime/fora/internal/api/trello"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/db"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/muesli/termenv"
)

// withDescTempHome points HOME at a scratch dir with a fresh SQLite cache so
// tests can exercise the description screen's synchronous cache reads.
func withDescTempHome(t *testing.T, fn func()) {
	t.Helper()
	oldHome := os.Getenv("HOME")
	tmpDir := t.TempDir()
	os.Setenv("HOME", tmpDir)
	defer func() {
		os.Setenv("HOME", oldHome)
		db.ResetPool()
	}()
	os.MkdirAll(tmpDir+"/.fora", 0755)
	db.ResetPool()
	if err := db.CreateTablesIfNotExist(); err != nil {
		t.Fatalf("CreateTablesIfNotExist: %v", err)
	}
	fn()
}

// TestHyperlinkURLsWrapsBareURL verifies a plain http(s) URL gets wrapped in
// an OSC 8 hyperlink escape sequence, so terminals that support it (iTerm2,
// WezTerm, Kitty, Ghostty, etc.) render it as clickable.
func TestHyperlinkURLsWrapsBareURL(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	url := "https://example.com/path/to/page"
	in := "Link: " + url
	want := "Link: " + termenv.Hyperlink(url, url)

	if got := HyperlinkURLs(in); got != want {
		t.Fatalf("HyperlinkURLs(%q) = %q, want %q", in, got, want)
	}
}

// TestHyperlinkURLsTrimsTrailingPunctuation reproduces the case where a URL
// ends a sentence — the trailing punctuation must stay outside the link so
// it doesn't become part of the clickable target.
func TestHyperlinkURLsTrimsTrailingPunctuation(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	url := "https://example.com/path"
	in := "See " + url + "."
	want := "See " + termenv.Hyperlink(url, url) + "."

	if got := HyperlinkURLs(in); got != want {
		t.Fatalf("HyperlinkURLs(%q) = %q, want %q", in, got, want)
	}
}

// TestHyperlinkURLsLeavesNonURLTextAlone ensures plain text with no URL is
// returned unchanged.
func TestHyperlinkURLsLeavesNonURLTextAlone(t *testing.T) {
	in := "No links here, just notes."
	if got := HyperlinkURLs(in); got != in {
		t.Fatalf("HyperlinkURLs(%q) = %q, want unchanged", in, got)
	}
}

// TestHyperlinkURLsStopsBeforeANSIEscape reproduces the risk of running this
// against already-rendered (ANSI-styled) textarea output: the matched URL
// must not swallow a trailing ANSI escape sequence (e.g. a style reset)
// immediately following it in the rendered string, which would corrupt the
// link target and leave stray escape bytes out of place.
func TestHyperlinkURLsStopsBeforeANSIEscape(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	url := "https://example.com/path"
	reset := "\x1b[0m"
	in := url + reset + " done"

	got := HyperlinkURLs(in)
	if !strings.Contains(got, reset) {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected trailing ANSI reset preserved", in, got)
	}
	want := termenv.Hyperlink(url, url) + reset + " done"
	if got != want {
		t.Fatalf("HyperlinkURLs(%q) = %q, want %q", in, got, want)
	}
}

// TestHyperlinkURLsSurvivesCursorHighlightMidURL reproduces a URL failing
// to become a link at all when the textarea's cursor happens to sit inside
// it — the cursor's own background-color escape lands between "h" and
// "ttps", breaking the literal string "https" the old regex required to be
// contiguous. The URL must still become one continuous hyperlink, with the
// cursor's styling preserved around the character it highlights.
func TestHyperlinkURLsSurvivesCursorHighlightMidURL(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	cursorOpen := "\x1b[48;2;255;0;0m"
	cursorClose := "\x1b[0m"
	url := "https://example.com/path"
	in := cursorOpen + "h" + cursorClose + url[1:]

	got := HyperlinkURLs(in)
	osc8Open := "\x1b]8;;" + url + "\x1b\\"
	if !strings.Contains(got, osc8Open) {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected an OSC 8 open for the full url %q", in, got, url)
	}
	// The OSC 8 open must come right before the visible text — cursorOpen
	// still needs to precede it (the cursor's background color has to be
	// set before any visible character renders), and "h"+cursorClose must
	// still immediately follow it (the OSC 8 open itself is zero-width and
	// doesn't affect the cursor's own SGR styling around "h").
	if !strings.Contains(got, cursorOpen+osc8Open+"h"+cursorClose) {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected the cursor's styling around \"h\" to survive, wrapping the OSC 8 open", in, got)
	}
	if !strings.HasSuffix(got, "\x1b]8;;\x1b\\") {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected an OSC 8 close at the end", in, got)
	}
}

// TestHyperlinkURLsSpansSoftWrap reproduces a long URL only getting linked
// up to the point the textarea's soft-wrap inserted a newline — the old
// regex stopped at any whitespace, including a wrap-inserted "\n", so only
// the URL's first visual line was clickable. Both wrapped lines must end up
// hyperlinked, each with its own self-contained open/close pair (rather
// than one pair spanning the newline — see
// TestHyperlinkURLsPadsClosedBeforeTrailingWhitespace for why), tagged with
// a shared OSC 8 group id (see TestHyperlinkURLsSpansSoftWrapLinesShareGroupID)
// so they still act as one link on terminals that support that.
func TestHyperlinkURLsSpansSoftWrap(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	url := "https://example.com/a-fairly-long-path-that-got-wrapped"
	// Every line the real textarea renders — including a soft-wrapped
	// continuation line — starts with its own textareaLinePrompt.
	firstLine, contLine := url[:40], url[40:]
	wrapped := firstLine + "\n" + textareaLinePrompt + contLine

	got := HyperlinkURLs(wrapped)
	want := hyperlinkWithID(url, "fora-hl-0", firstLine) + "\n" +
		textareaLinePrompt + hyperlinkWithID(url, "fora-hl-0", contLine)
	if got != want {
		t.Fatalf("HyperlinkURLs(%q) = %q, want %q", wrapped, got, want)
	}
}

// idParamRe extracts an OSC 8 open sequence's id parameter, e.g. "fora-hl-0"
// from "\x1b]8;id=fora-hl-0;https://...\x1b\\".
var idParamRe = regexp.MustCompile(`\x1b\]8;id=([^;]+);`)

// TestHyperlinkURLsSpansSoftWrapLinesShareGroupID verifies both wrapped
// lines' hyperlinks are tagged with the same id parameter, so a terminal
// that implements OSC 8's optional id grouping treats them as one logical
// link — highlighting both lines together on hover — even though each is
// independently opened and closed.
func TestHyperlinkURLsSpansSoftWrapLinesShareGroupID(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	url := "https://example.com/a-fairly-long-path-that-got-wrapped"
	wrapped := url[:40] + "\n" + textareaLinePrompt + url[40:]

	got := HyperlinkURLs(wrapped)
	ids := idParamRe.FindAllStringSubmatch(got, -1)
	if len(ids) != 2 {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected 2 OSC 8 opens with an id parameter, found %d", wrapped, got, len(ids))
	}
	if ids[0][1] != ids[1][1] {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected both lines to share one group id, got %q and %q", wrapped, got, ids[0][1], ids[1][1])
	}
}

// TestHyperlinkURLsPadsClosedBeforeTrailingWhitespace reproduces a real,
// reported bug: this screen's final render pads every line out to the full
// box width with plain trailing spaces (lipgloss.NewStyle().Width(...)).
// When a soft-wrapped URL's hyperlink was left open across the embedded
// newline, that trailing padding on the URL's first line landed *inside*
// the still-open link — from the terminal's point of view nothing had
// closed it yet — so it rendered as a visibly underlined gap of blank space
// after the real text. Each physical line's hyperlink must already be
// closed before whatever comes after it on that same line.
func TestHyperlinkURLsPadsClosedBeforeTrailingWhitespace(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	url := "https://example.com/a-fairly-long-path-that-got-wrapped"
	firstLine, contLine := url[:40], url[40:]
	wrapped := firstLine + "\n" + textareaLinePrompt + contLine

	got := HyperlinkURLs(wrapped)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected exactly 2 lines", wrapped, got)
	}
	// Every hyperlinked line must already be closed (OSC 8 open/close
	// counts balanced) — appending plain padding after it, as the final
	// Width()-render does, must land outside any still-open link. Opens are
	// tagged with a group id now (see hyperlinkWithID), so count total OSC 8
	// sequences and subtract the (exact-match) closes to get the opens.
	for i, l := range lines {
		closes := strings.Count(l, "\x1b]8;;\x1b\\")
		opens := strings.Count(l, "\x1b]8;") - closes
		if opens != closes {
			t.Fatalf("line %d is not self-contained: %d open(s) vs %d close(s) — trailing padding appended after this line would land inside a still-open link: %q", i, opens, closes, l)
		}
	}
}

// TestHyperlinkURLsDoesNotMergeAcrossBlankLine reproduces the risk of a
// wrap-tolerant match: two URLs on their own lines, separated by a blank
// line (the normal separator this app uses between description entries),
// must stay two separate links rather than merging into one spanning both.
func TestHyperlinkURLsDoesNotMergeAcrossBlankLine(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "ghostty")
	in := "https://a.example.com/one\n\nhttps://b.example.com/two"

	got := HyperlinkURLs(in)
	if n := strings.Count(got, "\x1b]8;;http"); n != 2 {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected 2 separate hyperlinks, found %d", in, got, n)
	}
	if strings.Contains(got, "one\n\nhttps") {
		t.Fatalf("HyperlinkURLs(%q) = %q, the two URLs must not be merged into one link", in, got)
	}
}

// TestHyperlinkURLsSkipsOnAppleTerminal reproduces OSC 8 escape bytes
// showing up as visible garbage text on macOS's built-in Terminal.app,
// which doesn't implement OSC 8 at all. On that terminal, HyperlinkURLs
// must leave the text alone instead of emitting escape codes Terminal.app
// can't interpret.
func TestHyperlinkURLsSkipsOnAppleTerminal(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "Apple_Terminal")
	in := "See https://example.com/path for details."

	if got := HyperlinkURLs(in); got != in {
		t.Fatalf("HyperlinkURLs(%q) = %q, expected unchanged plain text on Apple_Terminal", in, got)
	}
}

// leadingSpaces counts the literal space characters s starts with, stopping
// at the first non-space byte (an ANSI escape byte included) — the title
// and textarea lines put their indent before any styling codes, so this
// measures the visible left margin regardless of what's rendered after it.
func leadingSpaces(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

// TestViewAlignsTextareaWithTitle reproduces a real reported misalignment:
// the textarea's default line prompt ("┃ ", later blanked to two spaces)
// left description text sitting one column to the right of the card
// title/spinner/status lines just above it, instead of lining up with them.
func TestViewAlignsTextareaWithTitle(t *testing.T) {
	m := NewDescriptionScreen("card1", "My Card")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(descriptionScreenModel)
	updated, _ = m.Update(cache.QueryCachedDescriptionMessage{Found: true, Description: "hello world"})
	m = updated.(descriptionScreenModel)

	lines := strings.Split(m.View(), "\n")
	var titleIndent, contentIndent int
	var foundTitle, foundContent bool
	for _, l := range lines {
		if strings.Contains(l, "My Card") {
			titleIndent = leadingSpaces(l)
			foundTitle = true
		}
		if strings.Contains(l, "hello world") {
			contentIndent = leadingSpaces(l)
			foundContent = true
		}
	}
	if !foundTitle || !foundContent {
		t.Fatalf("expected to find both the title and the description text in the rendered view: %q", m.View())
	}
	if contentIndent != titleIndent {
		t.Fatalf("expected the textarea content to align with the title (indent %d), got indent %d", titleIndent, contentIndent)
	}
}

// keyBarLine returns the 0-based index of the key-bar line in a rendered view.
func keyBarLine(t *testing.T, view string) int {
	t.Helper()
	for i, l := range strings.Split(view, "\n") {
		if strings.Contains(l, "insert") && strings.Contains(l, "help") {
			return i
		}
	}
	t.Fatalf("key bar not found in view: %q", view)
	return -1
}

// TestKeyBarDoesNotShiftWithStatusLine locks in that the footer key bar stays
// on the same row whether the status/notice line above it is blank, showing
// "(unsaved changes)", or showing a transient status message — the line is
// always reserved so nothing below it moves.
func TestKeyBarDoesNotShiftWithStatusLine(t *testing.T) {
	base := NewDescriptionScreen("card1", "My Card")
	updated, _ := base.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	base = updated.(descriptionScreenModel)
	updated, _ = base.Update(cache.QueryCachedDescriptionMessage{Found: true, Description: "hello world"})
	base = updated.(descriptionScreenModel)

	pristine := keyBarLine(t, base.View())

	edited := base
	edited.textarea.SetValue("hello world changed")
	if got := keyBarLine(t, edited.View()); got != pristine {
		t.Fatalf("(unsaved changes) moved the key bar from line %d to %d", pristine, got)
	}

	status := base
	status.statusMessage = "Saved"
	if got := keyBarLine(t, status.View()); got != pristine {
		t.Fatalf("a status message moved the key bar from line %d to %d", pristine, got)
	}
}

// TestModeTagIsBottomLeftNotHeader locks in that the editor mode shows as a
// tag at the left of the footer key bar (Helix-style), and never in the
// header — so the header's timer + board crumb line up with every other
// screen regardless of mode.
func TestModeTagIsBottomLeftNotHeader(t *testing.T) {
	m := NewDescriptionScreen("card1", "My Card")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = updated.(descriptionScreenModel)
	updated, _ = m.Update(cache.QueryCachedDescriptionMessage{Found: true, Description: "hello"})
	m = updated.(descriptionScreenModel)

	check := func(mode int, want string) {
		m.mode = mode
		lines := strings.Split(m.View(), "\n")
		header := lines[0]
		footer := lines[len(lines)-1]
		if strings.Contains(header, "NOR") || strings.Contains(header, "INS") {
			t.Fatalf("mode tag leaked into the header: %q", header)
		}
		if !strings.Contains(footer, want) {
			t.Fatalf("expected footer to carry %q, got %q", want, footer)
		}
	}
	check(modeNormal, "NOR")
	check(modeInsert, "INS")
}

// TestCommandModeTimerCommands locks in that :pause, :skip and :reset are
// recognised command-mode verbs. With no session running they no-op with a
// "No timer running" notice rather than being silently swallowed like an
// unknown command.
func TestCommandModeTimerCommands(t *testing.T) {
	for _, cmd := range []string{"pause", "skip", "reset"} {
		m := NewDescriptionScreen("card1", "My Card")
		updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
		m = updated.(descriptionScreenModel)

		m.mode = modeCommand
		m.commandBuf = cmd
		got, _ := m.execCommand()
		m = got.(descriptionScreenModel)

		if m.mode != modeNormal {
			t.Fatalf("%q: expected return to normal mode, got mode %d", cmd, m.mode)
		}
		if !strings.Contains(m.statusMessage, "No timer running") {
			t.Fatalf("%q: expected 'No timer running' notice, got %q", cmd, m.statusMessage)
		}
	}
}

// TestPaletteMatchesPrefix locks in prefix filtering for the ":" palette.
func TestPaletteMatchesPrefix(t *testing.T) {
	if got := len(paletteMatches("")); got != len(paletteCommands) {
		t.Fatalf("empty buffer: got %d matches, want all %d", got, len(paletteCommands))
	}
	if got := paletteMatches("s"); len(got) != 1 || got[0].name != "skip" {
		t.Fatalf(`":s" should match only "skip", got %v`, got)
	}
	if got := paletteMatches("q"); len(got) != 2 || got[0].name != "q" || got[1].name != "q!" {
		t.Fatalf(`":q" should match "q" and "q!", got %v`, got)
	}
	if got := paletteMatches("zzz"); len(got) != 0 {
		t.Fatalf("no-match buffer should return nothing, got %v", got)
	}
}

// TestCommandPaletteTabRunsHighlighted drives the palette by keystroke: enter
// command mode, Tab to the "pause" row, Enter — and the highlighted command
// runs even though nothing was typed.
func TestCommandPaletteTabRunsHighlighted(t *testing.T) {
	m := NewDescriptionScreen("card1", "My Card")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = updated.(descriptionScreenModel)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":")})
	m = updated.(descriptionScreenModel)
	if m.mode != modeCommand {
		t.Fatalf("':' should enter command mode, got mode %d", m.mode)
	}

	// paletteMatches("") order: w, wq, q, q!, pause, ... — 5 Tabs lands on "pause".
	for i := 0; i < 5; i++ {
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m = updated.(descriptionScreenModel)
	}
	if got := paletteMatches(m.commandBuf)[m.paletteIdx].name; got != "pause" {
		t.Fatalf("after 5 Tabs expected highlight on 'pause', got %q", got)
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(descriptionScreenModel)
	if m.mode != modeNormal {
		t.Fatalf("Enter should return to normal mode, got mode %d", m.mode)
	}
	if !strings.Contains(m.statusMessage, "No timer running") {
		t.Fatalf("expected the highlighted ':pause' to run, got status %q", m.statusMessage)
	}
}

// TestCommandModeKeepsHeader is the regression guard: entering command mode
// must not push the FORA header off the top. The palette + ":" row heights are
// reserved by textareaHeight, so the rendered frame stays exactly m.height
// lines and line 0 is still the header.
func TestCommandModeKeepsHeader(t *testing.T) {
	m := NewDescriptionScreen("card1", "My Card")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(descriptionScreenModel)
	updated, _ = m.Update(cache.QueryCachedDescriptionMessage{Found: true, Description: "hello"})
	m = updated.(descriptionScreenModel)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":")})
	m = updated.(descriptionScreenModel)

	lines := strings.Split(m.View(), "\n")
	if !strings.Contains(lines[0], "FORA") {
		t.Fatalf("header scrolled out of view in command mode; line 0 = %q", lines[0])
	}
	if len(lines) != 30 {
		t.Fatalf("command-mode frame is %d lines, want 30 (overflow scrolls the header)", len(lines))
	}

	keyBarRow := func(v string) int {
		for i, ln := range strings.Split(v, "\n") {
			if strings.Contains(ln, "insert") && strings.Contains(ln, "search") {
				return i
			}
		}
		return -1
	}
	before := keyBarRow(m.View())

	// Filtering the palette must not move the footer: the block is a fixed
	// height, so typing a character just blanks rows at the top.
	for _, r := range "skip" {
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = updated.(descriptionScreenModel)
	}
	v := m.View()
	lines = strings.Split(v, "\n")
	if !strings.Contains(lines[0], "FORA") || len(lines) != 30 {
		t.Fatalf("filtered palette changed the frame: %d lines, line 0 = %q", len(lines), lines[0])
	}
	if after := keyBarRow(v); after != before {
		t.Fatalf("key bar moved from row %d to row %d after filtering the palette", before, after)
	}
}

// TestNewDescriptionScreenSkipsLoadingFrameWhenCached locks in that opening
// a card whose description (and attachments) are already cached renders the
// real content on the very first frame — no "Loading description..." flash
// before the async reads land.
func TestNewDescriptionScreenSkipsLoadingFrameWhenCached(t *testing.T) {
	withDescTempHome(t, func() {
		if _, err := db.ExecuteQuery(
			"INSERT INTO cards_cache (id, name, list_name, board_id, order_index, description) VALUES (?, ?, ?, ?, ?, ?)",
			"card1", "Card 1", "Doing", "board1", 0, "cached body text",
		); err != nil {
			t.Fatalf("seed cards_cache: %v", err)
		}
		if msg := cache.CacheCardAttachments("card1", []*trelloapi.Attachment{
			{ID: "a1", Name: "note.pdf", URL: "https://example.com/a1"},
		})(); msg != nil {
			if cm, ok := msg.(cache.CacheCardAttachmentsMessage); ok && cm.Err != nil {
				t.Fatalf("seed attachments: %v", cm.Err)
			}
		}

		m := NewDescriptionScreen("card1", "Card 1")

		if m.loading {
			t.Fatal("expected loading=false on construction when the description is cached")
		}
		v := m.View()
		if strings.Contains(v, "Loading description") {
			t.Fatalf("first render still shows the loading frame:\n%s", v)
		}
		if !strings.Contains(v, "cached body text") {
			t.Fatalf("expected the cached description body on the first render, got:\n%s", v)
		}
		if !strings.Contains(v, "note.pdf") {
			t.Fatalf("expected the cached attachment on the first render, got:\n%s", v)
		}
	})
}

// Notes for the card the session is on keep the clock counting — editing that
// card's description is the focus work. Notes opened for any other card are
// browsing, so the clock holds.
func TestHoldsTimerOnlyForTheActiveCard(t *testing.T) {
	withDescTempHome(t, func() {
		session.Default.Start("card-active", "Active task", "board1", "Board 1")

		if m := newDescriptionScreen("card-active", "Active task"); !m.HoldsTimer() {
			t.Error("expected the active card's notes to keep counting")
		}
		if m := newDescriptionScreen("card-other", "Some other task"); m.HoldsTimer() {
			t.Error("expected another card's notes to hold the clock")
		}
	})
}
