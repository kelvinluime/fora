<h1 align="center">Fora</h1>
<p align="center">A Trello‑powered Pomodoro timer for your terminal.</p>

---

**Fora** is a terminal-based Pomodoro timer that integrates with Trello to help you stay focused and track your productivity. Built with Go, it combines the power of the Pomodoro Technique with seamless task management from your Trello boards.

## Features

- **Trello Integration** — Connect directly to your Trello boards and cards
- **Customizable Timers** — Set your own focus and break durations
- **Description Editor** — Edit Trello card descriptions in a built-in vim-like editor
- **Version History** — Browse and revert to any previous version of a card description
- **Activity Heatmap** — GitHub-style heatmap with streaks, stats, and weekly digest
- **Session Tracking** — Local SQLite database stores all completed sessions
- **Weekly Goals** — Set and track a weekly focus session target
- **Monday Commitment** — Weekly commitment prompt with smart prefill based on past performance
- **Task Management** — Add, archive, and move cards between columns without leaving the app
- **System Tray** — Quick controls (pause, skip, reset) without switching windows
- **Keyboard-driven** — Navigate entirely with keyboard shortcuts

## Installation

### Homebrew (macOS)

```bash
brew trust --formula kelvinluime/tap/fora
brew install kelvinluime/tap/fora
```

Homebrew builds Fora from source, so you need Apple's Command Line Tools, even if you have Xcode. If they're missing, run `xcode-select --install` first.

### Build from Source

```bash
git clone https://github.com/kelvinluime/fora.git
cd fora
go build -o fora
```

### Docker

Run Fora in headless mode (no system tray, all TUI features available):

```bash
make docker
```

Individual commands:
- `make docker-build` — Build the image only
- `make docker-run` — Run the container only

## Quick Start

### 1. Get Trello API Credentials

1. Go to [Trello Developer Portal](https://trello.com/app-key)
2. Copy your **API Key**
3. Click **Token** to generate a token (authorize the application)

### 2. Create Configuration File

```bash
mkdir -p ~/.fora
```

Create `~/.fora/credential`:

```ini
[default]
trello_api_key=YOUR_API_KEY_HERE
trello_api_token=YOUR_TOKEN_HERE
```

Alternatively, set environment variables:

```bash
export TRELLO_API_KEY=your_key
export TRELLO_API_TOKEN=your_token
```

### 3. Run Fora

```bash
./fora
```

Fora will create the local database, load your Trello boards, and guide you through selecting a board and task.

## Navigation

| Key | Action |
|-----|--------|
| `↑` / `k` | Move up |
| `↓` / `j` | Move down |
| `Enter` | Select |
| `Esc` / `b` | Go back |
| `q` / `Ctrl+C` | Quit |

## Task Selection

| Key | Action |
|-----|--------|
| `Enter` | View description |
| `n` | Add a new card |
| `c` | Archive selected card |
| `,` | Move card to the previous column |
| `.` | Move card to the next column |

Cards show due dates with color coding. Overdue cards are highlighted.

The session controls (`Space`, `r`, `s`) aren't on this screen: the clock isn't
counting here, so there's nothing to pause. They live on the timer screen and on
the active card's notes — the two places the clock runs.

## Timer

| Key | Action |
|-----|--------|
| `p` | Pause / resume |
| `r` | Reset to focus mode |
| `s` | Skip to next cycle (focus ↔ break) |
| `b` | Back to task selection |
| `q` | Quit |

The timer displays:
- Current mode (focus or break)
- Time remaining
- Sessions completed today vs. daily goal
- Session chain counter (shown with 🔥 after 3+ consecutive sessions)

During breaks, Fora suggests a random activity (stretching, hydration, eye rest, etc.).

The clock only counts on the timer screen and on the notes for the card you're
working on — so the screen you're on always tells you whether time is accruing,
and browsing boards or settings never banks focus time. Elsewhere the header
shows the stopped clock marked `(paused)`; it picks up again by itself when you
come back, with no need to press `Space` unless you paused it yourself.

## Description Editor

Press `Enter` on any task to open its Trello card description in a vim-style editor (or `Space` to start the timer directly). Editing the notes of the card you're currently working on keeps the timer counting — it's the same task. Opening another card's notes holds the clock.

### Modes

| Mode | How to enter |
|------|-------------|
| Normal | Default / `Esc` |
| Insert | `i`, `a`, `I`, `A`, `o`, `O` |
| Search | `/` |
| Command | `:` |

### Normal Mode

| Key | Action |
|-----|--------|
| `h` / `j` / `k` / `l` | Move cursor |
| `w` / `e` | Word forward |
| `0` / `$` | Line start / end |
| `gg` / `G` | File start / end |
| `x` | Delete character |
| `dd` | Delete line |
| `u` | Undo |
| `n` / `N` | Next / previous search match |
| `Space` | Pause / resume the running session |
| `v` | Open version history |
| `?` / `:help` | Show full help |

Numeric prefixes work (e.g. `5j` moves down 5 lines).

### Command Mode

| Command | Action |
|---------|--------|
| `:w` | Save |
| `:wq` | Save and close |
| `:q` | Close (prompts if unsaved) |
| `:q!` | Close without saving |

Changes are auto-saved when leaving insert mode.

## Version History

Press `v` in the description editor to browse all previous versions of a card description.

| Key | Action |
|-----|--------|
| `j` / `k` | Navigate versions |
| `Tab` | Toggle focus between list and preview |
| `Enter` | Revert to selected version |
| `b` / `Esc` | Back to editor |

## Activity Screen

Access from the main menu. Shows your focus history over the past year.

- **Heatmap** — GitHub-style grid, 4-level color intensity per day
- **Streaks** — Current and all-time best streaks
- **Weekly digest** — Sessions, time spent, pace, best day, top task
- **Intention rate** — Percentage of sessions where you completed your stated goal

## Settings

Access from the main menu to configure:

| Setting | Default | Description |
|---------|---------|-------------|
| Focus duration | 25 min | Length of each focus session |
| Break duration | 5 min | Length of each break |
| Weekly focus goal | 20 sessions | Target sessions per week (drives daily goal) |

Settings persist between sessions.

## Monday Commitment

Every Monday, Fora prompts you to set a session target for the week. It prefills a suggested number based on last week's performance:

- Met your goal → suggests the same count
- 70–99% of goal → suggests the goal
- Below 70% → suggests 80% of the goal

Press `Esc` to skip; Fora won't ask again until next Monday.

## Session Tracking

All completed sessions are saved locally in `~/.fora/fora.db`:

- **Card and board** associated with each session
- **Duration** and end time
- **Intention and outcome** notes
- **Chain length** (consecutive sessions without a long break)

## Data Storage

All data is stored locally in `~/.fora/`:

| File | Contents |
|------|----------|
| `credential` | Trello API key and token |
| `fora.db` | SQLite database (sessions, settings, cache) |

## License

MIT — see [LICENSE.md](LICENSE.md).
