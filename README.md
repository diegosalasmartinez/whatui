# whatui

A terminal-based WhatsApp client for macOS. Scan a QR code once and read/send messages without leaving your terminal.

## How it works

Two binaries run side by side:

- **`whatuid`** — background daemon. Maintains the WhatsApp connection, saves all events to SQLite, auto-starts on login via launchd.
- **`whatui`** — the TUI. Open and close it freely; it loads instantly from the local database.

## Requirements

- macOS (uses launchd for the daemon)
- Go 1.25+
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

A QR code appears directly in your terminal. In WhatsApp: **Settings → Linked Devices → Link a Device** and scan it. The command exits on its own once pairing succeeds.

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

Stops and removes the daemon service and both binaries. Your data directory (`~/.whatui`) is left in place.

## Keybindings

### Normal mode

| Key | Action |
|-----|--------|
| `h` | Focus chat list |
| `l` | Focus message pane |
| `j` / `k` | Move down / up (chat list, or message selection) |
| `enter` | Open selected chat, or open the selected image/video |
| `g` / `G` | Top / bottom |
| `y` | Copy selected message text (message pane) |
| `r` | Reply to selected message, quoting it (message pane) |
| `/` | Search chats |
| `i` | Compose (insert mode) |
| `q` / `:q` | Quit |

In the message pane (`l` to focus it), `j`/`k` move a selection cursor. Press
`enter` on the selected message to open it: an image or video downloads and
opens in your default app; a message with a link opens it in the browser. Press
`y` to copy the message text, or `r` to reply quoting it (`esc` cancels).

### Search mode

| Key | Action |
|-----|--------|
| _type_ | Filter chats by name |
| `↑` / `↓` | Move through results |
| `enter` | Open selected chat |
| `esc` | Cancel search |

### Insert mode

| Key | Action |
|-----|--------|
| `enter` | Send message |
| `esc` | Cancel |

## Configuration

Edit `~/.whatui/config.toml` (seeded from the repo's `config.toml` on first install):

```toml
theme = "dark"

[notifications]
# Repeat a macOS notification + sound until you reply to these contacts.
# Match is by display name (case-insensitive). Works through Focus/DND via afplay.
contacts = ["Mom"]
interval_minutes = 5
active_from  = "11:00"  # don't notify before this time
active_until = "00:00"  # don't notify after this time (00:00 = midnight)

# Auto-reply when a message from a contact contains any trigger word.
# Repeat [[auto_reply]] for more rules; the first match wins.
[[auto_reply]]
contact  = "Alex"
triggers = ["lunch", "food", "hungry"]
response = "on my way"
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

Everything lives in `~/.whatui` (override with the `WHATUI_DATA_DIR` environment
variable). It stays out of `~/Documents` so the launchd daemon isn't blocked by
macOS file-access protections.

- `whatui.db` — WhatsApp session/device state. Do not delete (requires re-pairing).
- `whatui-data.db` — chats and messages. Safe to delete for a fresh start.
- `config.toml`, `whatuid.log`

Message history is capped at the 100 most recent messages per chat, so the
database stays small instead of growing without bound.

## Roadmap

- [ ] Theme switching
- [ ] Media messages (images, audio, stickers)
- [ ] Read receipts and typing indicators
- [ ] Search
- [ ] Configurable keybindings
