# whatui

A terminal-based WhatsApp client. Scan a QR code and read/send messages without leaving your terminal.

## How it works

Two binaries:
- **`whatuid`** — background daemon, maintains the WhatsApp connection, saves all messages to SQLite. Run it once and leave it.
- **`whatui`** — the TUI. Opens and closes freely. Loads instantly from the daemon's DB.

## Requirements

- Go 1.21+
- CGO enabled (required by `go-sqlite3`)
- A WhatsApp account

## First-time setup

```bash
git clone https://github.com/diegosalas/whatui
cd whatui

# Build the daemon binary
go build -o whatuid ./cmd/whatuid/

# Register it as a background service (auto-starts on login, restarts on crash)
cp com.diegosalas.whatuid.plist ~/Library/LaunchAgents/
launchctl load ~/Library/LaunchAgents/com.diegosalas.whatuid.plist
```

On first run the daemon will display a QR code in `whatuid.log`. Scan it with WhatsApp (Linked Devices → Link a Device). Session is saved — daemon reconnects automatically from then on.

## Running the TUI

```bash
go run ./cmd/whatui/
```

Or build it:

```bash
go build -o whatui ./cmd/whatui/
./whatui
```

## Development workflow

After making changes to the daemon:

```bash
whatuid-restart   # rebuild + restart daemon (alias in ~/.zshrc)
```

After making changes to the TUI:

```bash
go run ./cmd/whatui/
```

Watch daemon logs:

```bash
whatuid-logs   # alias for: tail -f whatuid.log
```

TUI logs go to `whatui.log`.

## Managing the daemon manually

```bash
# Start
launchctl load ~/Library/LaunchAgents/com.diegosalas.whatuid.plist

# Stop
launchctl unload ~/Library/LaunchAgents/com.diegosalas.whatuid.plist

# Check if running
launchctl list | grep whatuid
```

## Keybindings

### Normal mode

| Key | Action |
|-----|--------|
| `h` | Focus chat list |
| `l` | Focus message pane |
| `j` / `k` | Move down / up |
| `enter` | Open selected chat |
| `g` | Go to top |
| `G` | Go to bottom |
| `i` | Compose message (insert mode) |
| `q` / `:q` | Quit |

### Insert mode

| Key | Action |
|-----|--------|
| `enter` | Send message |
| `esc` | Cancel / back to normal |

## Configuration

Edit `config.toml` in the project root:

```toml
theme = "dark"   # dark | light | catppuccin | gruvbox
```

## Project layout

```
cmd/
  whatuid/main.go   # daemon entry point
  whatui/main.go    # TUI entry point
internal/
  ipc/              # Unix socket protocol (daemon ↔ TUI)
  whatsapp/         # WhatsApp protocol, persistence, events
  ui/               # BubbleTea TUI panels
  config/           # TOML config loader
```

## Data

Two SQLite databases in the project directory:

- `whatui.db` — WhatsApp session/device state (do not delete)
- `whatui-data.db` — chats and messages (safe to delete for a fresh start, requires re-pairing)

## Roadmap

- [ ] Theme switching
- [ ] Media messages (images, audio, stickers)
- [ ] Read receipts and typing indicators
- [ ] Message reactions
- [ ] Search
- [ ] Configurable keybindings
- [ ] Custom actions / hooks triggered by message patterns
