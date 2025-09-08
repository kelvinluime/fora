<p align="center">
      <img src="https://vhs.charm.sh/vhs-b2Nv9E37uREedL9CyMl2K.gif" alt="Made with VHS">
      <a href="https://vhs.charm.sh">
      <img src="https://stuff.charm.sh/vhs/badge.svg">
      </a>
      <br>
      <h1 align="center">Focora</h1>
      <p align="center">A Trello‑powered Pomodoro timer for your terminal.</p>
</p>

---

**Focora** is a terminal-based Pomodoro timer that integrates with Trello to help you stay focused and track your productivity. Built with Go, it combines the power of the Pomodoro Technique with seamless task management from your Trello boards.

## ✨ Features

- 🔗 **Trello Integration** - Connect directly to your Trello boards and cards
- ⏱️ **Customizable Timers** - Set your own focus and break durations
- 📊 **Progress Tracking** - Visual progress bars and session counters
- 💾 **Session History** - Local SQLite database stores all completed sessions
- 🎯 **System Tray Support** - Quick controls without switching windows
- ⌨️ **Keyboard Controls** - Navigate entirely with keyboard shortcuts
- 🎨 **Beautiful TUI** - Clean, responsive terminal interface

## 📦 Installation

### Build from Source

```bash
git clone https://github.com/kelvinluime/focora.git
cd focora
go build -o focora
```

## 🚀 Quick Start

### 1. Get Trello API Credentials

Before using Focora, you need Trello API credentials:

1. Go to [Trello Developer Portal](https://trello.com/app-key)
2. Copy your **API Key**
3. Click "Token" to generate a **Token** (make sure to authorize the application)

### 2. Create Configuration File

Create the configuration directory and file:

```bash
mkdir -p ~/.focora
```

Create `~/.focora/credential` with your Trello credentials:

```ini
[default]
trello_api_key=YOUR_API_KEY_HERE
trello_api_token=YOUR_TOKEN_HERE
```

### 3. Run Focora

```bash
./focora
```

That's it! Focora will automatically:
- Create the local database
- Load your Trello boards
- Guide you through selecting a board and task

## 🎮 How to Use

### Navigation

- **Arrow keys** or **j/k** - Navigate menus
- **Enter** - Select item
- **Esc** or **b** - Go back
- **q** or **Ctrl+C** - Quit

### Main Workflow

1. **Select Board** - Choose from your Trello boards
2. **Pick a Task** - Select a card to focus on
3. **Start Timer** - Begin your Pomodoro session
4. **Work & Rest** - Follow the focus/break cycle

### Timer Controls

| Key | Action |
|-----|--------|
| `p` | Pause/unpause timer |
| `r` | Reset timer to focus mode |
| `s` | Skip to next cycle (focus ↔ break) |
| `b` | Back to task selection |
| `q` | Quit application |

### Settings

Access settings from the main menu to configure:

- **Focus Duration** - Default: 25 minutes
- **Break Duration** - Default: 5 minutes

Settings are automatically saved and persist between sessions.

## 📊 Session Tracking

Focora automatically tracks your productivity:

- **Daily Goal** - Shows progress toward 4 focus sessions per day
- **Session History** - All completed sessions saved locally
- **Task Association** - Each session linked to specific Trello card

### Data Storage

All data is stored locally in `~/.focora/`:
- `credential` - Your Trello API credentials
- `focora.db` - SQLite database with session history and settings

## 🎯 Pomodoro Best Practices

Focora is designed around the traditional Pomodoro Technique:

1. **Choose a task** from your Trello board
2. **Focus for 25 minutes** without interruption
3. **Take a 5-minute break** to recharge
4. **Repeat the cycle** 4 times for optimal productivity

## 📄 License

This project is licensed under the MIT License - see the [LICENSE.md](LICENSE.md) file for details.


---

**Happy focusing! 🎯**