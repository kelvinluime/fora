package common

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/kelvinluime/fora/internal/cache"
	"github.com/kelvinluime/fora/internal/session"
	"github.com/kelvinluime/fora/styles"
	"github.com/muesli/reflow/truncate"
)

// Header renders the persistent app header line + thick rule.
// screen is the current screen name (e.g. "menu", "cards").
// right is optional right-aligned content.
// width is the terminal width.
func Header(screen, right string, width int) string {
	accent := styles.DBrandBold.Render("▌")
	brand := styles.DTextBold.Render("FORA")
	screenStr := styles.DMutedStyle.Render(screen)

	left := " " + accent + brand + "  " + screenStr

	// A right side wider than what's left of the line (long card titles,
	// board names, etc.) would push the header past the terminal width and
	// wrap onto the next line, corrupting the whole frame. Truncate it down
	// to whatever room remains, so the header always fits in exactly `width`.
	rightStr := ClampToWidth(right, width-lipgloss.Width(left)-1)

	gap := width - lipgloss.Width(left) - lipgloss.Width(rightStr)
	if gap < 1 {
		gap = 1
	}

	header := left + strings.Repeat(" ", gap) + rightStr
	rule := ThickRule(width)
	return header + "\n" + rule
}

// ThickRule returns a full-width heavy horizontal rule (━━━━━...).
func ThickRule(width int) string {
	n := width - 1
	if n < 0 {
		n = 0
	}
	return " " + styles.DTextStyle.Render(strings.Repeat("━", n))
}

// ThinRule returns a full-width light horizontal rule (─────...).
func ThinRule(width int) string {
	n := width - 1
	if n < 0 {
		n = 0
	}
	return " " + lipgloss.NewStyle().Foreground(styles.DsignDivider).Render(strings.Repeat("─", n))
}

// Key renders a key badge with dark background, light text.
func Key(k string) string {
	return styles.DKeyStyle.Render(k)
}

// KeyBar assembles the bottom key hint bar from alternating key/desc pairs.
// A pair with an empty desc renders as a bare badge.
// Example: KeyBar("space", "start", "enter", "notes", "?", "help")
func KeyBar(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		k := pairs[i]
		desc := pairs[i+1]
		badge := Key(k)
		if desc != "" {
			parts = append(parts, badge+" "+styles.DTextStyle.Render(desc))
		} else {
			parts = append(parts, badge)
		}
	}
	return " " + strings.Join(parts, "  ")
}

// HelpSection is one titled group of key/description rows in a HelpOverlay.
type HelpSection struct {
	Title string
	Rows  [][2]string
}

// HelpOverlay renders the full-screen keymap overlay shared by every screen's
// "?" help, so they all look and dismiss the same way. Layout, top to bottom:
// the standard header ("help" plus the session timer / board crumb, so context
// isn't lost while it's open), a bold subtitle naming the screen the help was
// opened from, the keymap grouped into titled sections, and an "any key close"
// bar flush with the bottom edge. Keys render as plain dim text in a padded
// column — stacked vertically, inverse badges merge into a solid block. The
// body stays compact enough that the header is never scrolled off the top:
// inter-section blank lines are dropped, then the bottom is clamped, when a
// long keymap would overflow the window. width/height are the terminal size.
func HelpOverlay(screen string, sections []HelpSection, width, height int) string {
	// Key column width: the widest key across every section, plus a gap.
	keyCol := 0
	for _, s := range sections {
		for _, r := range s.Rows {
			if w := lipgloss.Width(r[0]); w > keyCol {
				keyCol = w
			}
		}
	}
	keyCol += 3

	// Build the keymap body. `blanks` inserts a blank line between sections for
	// breathing room; it's dropped when the full layout wouldn't fit the window,
	// so a long keymap (or a short terminal) keeps the header rather than
	// scrolling it off the top.
	body := func(blanks bool) []string {
		var out []string
		for i, s := range sections {
			if blanks && i > 0 {
				out = append(out, "")
			}
			out = append(out, "  "+styles.DMutedStyle.Render(s.Title))
			for _, r := range s.Rows {
				pad := keyCol - lipgloss.Width(r[0])
				out = append(out, "    "+styles.DMutedStyle.Render(r[0])+
					strings.Repeat(" ", pad)+styles.DTextStyle.Render(r[1]))
			}
		}
		return out
	}

	const chrome = 5 // header + thick rule + subtitle + close rule + close bar
	lines := body(true)
	if height > 0 && chrome+len(lines) > height {
		lines = body(false)
	}

	var sb strings.Builder
	sb.WriteString(Header("help", HeaderRight(), width))
	sb.WriteString("\n ")
	sb.WriteString(styles.DTextBold.Render(screen))
	sb.WriteString("\n")
	for _, l := range lines {
		sb.WriteString(l + "\n")
	}

	content := sb.String()
	filler := height - strings.Count(content, "\n") - 2 // thinRule + keyBar
	if filler > 0 {
		sb.WriteString(strings.Repeat("\n", filler))
	}
	sb.WriteString(ThinRule(width))
	sb.WriteString("\n")
	sb.WriteString(KeyBar("any key", "close"))

	out := RenderFrame(sb.String(), width, height)
	if height > 0 {
		// MaxHeight clamps from the bottom, so an overlay taller than the window
		// still shows its header and top sections instead of scrolling them away.
		out = lipgloss.NewStyle().MaxHeight(height).Render(out)
	}
	return out
}

// ActiveTimerStr returns a formatted "⏱ MM:SS · <task>" string for the global
// session when one is running, for screens that show it in their header — so
// what's being worked on is visible from anywhere. Returns an empty string
// when no session is running.
func ActiveTimerStr() string {
	s := session.Default.Snapshot()
	if !s.Running {
		return ""
	}
	total := int(s.Remaining.Seconds())
	if total < 0 {
		total = 0
	}
	clock := fmt.Sprintf("⏱ %02d:%02d", total/60, total%60)
	// Held and paused are different states internally — a hold lifts by itself
	// when a counting screen comes back, a pause doesn't — but both mean one
	// thing to the reader: the clock isn't moving. One word for both.
	if s.Paused || s.Held {
		clock += " (paused)"
	}
	// Hide mode: drop the task entirely, just show the clock (the "⌂" crumb
	// alone signals the hidden board). A break isn't identifying, so it's
	// still labelled.
	if s.Focused && s.Anonymous {
		return styles.DMutedStyle.Render(clock)
	}
	label := "break"
	if s.Focused {
		if s.CardTitle != "" {
			label = Truncate(s.CardTitle, 40)
		} else {
			label = "focus"
		}
	}
	// Break tints the whole crumb a muted green — an ambient "you're on break"
	// cue from any screen. The colour tracks mode, not the clock: a paused
	// break stays green (the "(paused)" text carries the stopped state), and
	// focus — the default — stays muted so the header keeps quiet.
	style := styles.DMutedStyle
	if !s.Focused {
		style = styles.DGreenMutedStyle
	}
	return style.Render(clock + " · " + label)
}

// BoardCrumb returns the "⌂ <current board>" header crumb from the cached
// current-board title, or an empty string if none is cached. In hide mode the
// name is dropped and just the "⌂" glyph remains.
func BoardCrumb() string {
	title, err := cache.QueryCachedBoardTitleSync()
	if err != nil || title == "" {
		return ""
	}
	return BoardCrumbFor(title)
}

// BoardCrumbFor renders the "⌂ <board>" header crumb for a given board title,
// for callers that track their own. In hide mode the name is dropped.
func BoardCrumbFor(title string) string {
	if title == "" {
		return ""
	}
	if session.Default.Snapshot().Anonymous {
		return styles.DMutedStyle.Render("⌂")
	}
	return styles.DMutedStyle.Render("⌂ " + title)
}

// ToggleHide flips the global hide mode — bound to "i" on every screen that
// shows a name in its header.
func ToggleHide() {
	session.Default.SetAnonymous(!session.Default.Snapshot().Anonymous)
}

// HideLabel is the "i" key's caption: "show" when names are currently hidden,
// "hide" otherwise.
func HideLabel() string {
	if session.Default.Snapshot().Anonymous {
		return "show"
	}
	return "hide"
}

// SessionKeyHints returns key/label pairs for the global session controls, to
// splice into a screen's KeyBar. "i" (hide/show) is always available; pause,
// reset and skip only where the clock is actually counting — offering to
// "pause" a held clock would promise something the key can't deliver.
func SessionKeyHints() []string {
	s := session.Default.Snapshot()
	if !s.Running || s.Held {
		return []string{"i", HideLabel()}
	}
	return []string{"space", "pause", "i", HideLabel(), "r", "reset", "s", "skip"}
}

// HideName returns "" when hide mode is on, else s unchanged. For plain-string
// call sites like the menu's "work on a task" subtitle — in hide mode the slot
// just goes blank rather than showing a redaction bar.
func HideName(s string) string {
	if session.Default.Snapshot().Anonymous {
		return ""
	}
	return s
}

// HeaderRight is the standard right-hand header content for screens that
// aren't a board/card view of their own: the active-session timer (when one is
// running) followed by the current-board crumb. The trailing spaces match the
// right margin other screens' headers add via their own spinner slot.
func HeaderRight() string {
	parts := make([]string, 0, 2)
	if t := ActiveTimerStr(); t != "" {
		parts = append(parts, t)
	}
	if b := BoardCrumb(); b != "" {
		parts = append(parts, b)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " ") + "  "
}

// ClampToWidth caps s — plain or ANSI-styled — to at most width cells, ending
// with "…" when cut, or "" when there's no room even for that. The shared
// building block behind every "don't let this line overflow and wrap the
// terminal" fix: the header's right side, menu rows, the weekly-progress bar.
func ClampToWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	return truncate.StringWithTail(s, uint(width), "…")
}

// RenderFrame is the final render step every full-screen View() ends with:
// it clamps every line of content to width, then pads/renders the block to
// exactly width x height. The per-line clamp matters because lipgloss's own
// Width() constraint word-wraps (rather than truncates) any line that's
// still too wide — one overlooked overflowing line (e.g. a key bar that's a
// single character too long for the terminal) adds an extra wrapped line to
// the whole block, which overflows the fixed-height alt-screen and scrolls
// everything above it — including the header — off the top of the terminal.
// Clamping here catches every such line regardless of which screen or
// component produced it, rather than requiring every call site to remember
// to clamp its own content.
func RenderFrame(content string, width, height int) string {
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		lines[i] = ClampToWidth(l, width)
	}
	return lipgloss.NewStyle().Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

// Truncate shortens s to at most max runes, ending with "…" when cut.
func Truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
