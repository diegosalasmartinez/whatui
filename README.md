# whatui

A terminal-based WhatsApp client for macOS. Scan a QR code once and read/send messages without leaving your terminal.

## How it works

Two binaries run side by side:

- **`whatuid`** — background daemon. Maintains the WhatsApp connection, saves all events to SQLite, auto-starts on login via launchd.
- **`whatui`** — the TUI. Open and close it freely; it loads instantly from the local database.

## Requirements

- macOS (uses launchd for the daemon)
- Go 1.21+
- Xcode command line tools (needed for SQLite's CGO dependency): `xcode-select --install`
- A WhatsApp account

## Install

```bash
git clone https://github.com/diegosalas/whatui
cd whatui
make install
```

This builds both binaries, registers the daemon as a launchd service (auto-starts on login), and installs `whatui` to `~/.local/bin`.

If `~/.local/bin` is not in your `PATH`, the installer will print the one-liner to add it.

### First-time pairing

```bash
make pair
```

A QR code appears directly in your terminal. In WhatsApp: **Settings → Linked Devices → Link a Device** and scan it. Once paired, press `Ctrl+C`.

Then start the background daemon and open the TUI:

```bash
make install
whatui
```

The session is saved — the daemon reconnects on every login from then on.

## Update

```bash
git pull
make update
```

Rebuilds both binaries and restarts the daemon.

## Uninstall

```bash
make uninstall
```

Stops and removes the daemon service and the `whatui` binary. Your databases (`whatui.db`, `whatui-data.db`) are left in place.

## Keybindings

### Normal mode

| Key | Action |
|-----|--------|
| `h` | Focus chat list |
| `l` | Focus message pane |
| `j` / `k` | Move down / up |
| `enter` | Open selected chat |
| `g` / `G` | Top / bottom |
| `i` | Compose (insert mode) |
| `q` / `:q` | Quit |

### Insert mode

| Key | Action |
|-----|--------|
| `enter` | Send message |
| `esc` | Cancel |

## Configuration

Copy or edit `config.toml` in the project directory:

```toml
theme = "dark"   # dark | light | catppuccin | gruvbox

[notifications]
# Repeat a macOS notification + sound until you reply to these contacts.
# Match is by display name (case-insensitive). Works through Focus/DND via afplay.
contacts = ["Marcia"]
interval_minutes = 5
active_from  = "11:00"  # don't notify before this time
active_until = "00:00"  # don't notify after this time (00:00 = midnight)
```

After editing, restart the daemon: `make update`

## Project layout

```
cmd/
  whatuid/main.go   # daemon entry point
  whatui/main.go    # TUI entry point
internal/
  ipc/              # Unix socket protocol (daemon <-> TUI)
  whatsapp/         # WhatsApp protocol, persistence, events
  ui/               # BubbleTea TUI panels
  config/           # TOML config loader
  notify/           # macOS notification + reply reminder
support/
  daemon.plist.tmpl # launchd plist template (Makefile fills in paths)
```

## Data

Two SQLite databases live in the project directory:

- `whatui.db` — WhatsApp session/device state. Do not delete (requires re-pairing).
- `whatui-data.db` — chats and messages. Safe to delete for a fresh start.

## Roadmap

- [ ] Theme switching
- [ ] Media messages (images, audio, stickers)
- [ ] Read receipts and typing indicators
- [ ] Search
- [ ] Configurable keybindings
