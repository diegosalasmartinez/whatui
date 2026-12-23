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
git clone https://github.com/diegosalasmartinez/whatui.git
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
| `a` | AI: draft a reply, or rewrite the current draft (requires API key) |
| `s` | AI: summarize the open conversation (requires API key) |
| `A` | AI assistant: send a message by describing it (requires API key) |
| `v` / `V` | Voice: dictate the assistant instruction (requires a whisper model) |
| `S` | Schedule a message to the open chat for a later time |
| `T` | Show scheduled messages (cancel with `d`) |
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
auto_watch_top = 5      # also watch the 5 direct contacts you message most (0 disables)

# Auto-reply when a message from a contact contains any trigger word.
# Repeat [[auto_reply]] for more rules; the first match wins.
[[auto_reply]]
contact  = "Alex"
triggers = ["lunch", "food", "hungry"]
response = "on my way"

# Learn your writing style from your own sent messages (needs AI enabled).
[style]
enabled = true
```

After editing, restart the daemon: `make update`

## Reply reminders

The daemon nudges you to reply to people who are waiting. It watches the
contacts you list under `[notifications]` plus — unless you set
`auto_watch_top = 0` — the direct contacts you message most, so the people you
actually talk to are covered without maintaining a list by hand. Watching counts
only chats you send to, so it tracks real conversations, not broadcasters.

While a watched contact is waiting and you haven't replied, within your active
hours, you get nudged three ways:

- a macOS notification with a sound (cuts through Focus/DND),
- a `⏰ N waiting: …` indicator in the status bar and a clock beside the chat in
  the list, and
- a terminal notification via OSC 9, so Warp or iTerm surfaces it even when the
  TUI isn't focused.

Opening the chat clears its in-app reminder; the macOS nudges stop once you
reply.

## Read receipts and presence

Your sent messages show delivery ticks — one for sent, two for delivered, two in
blue once read. Opening a chat sends read receipts for its incoming messages. For
the open chat, the status bar shows when the contact is typing (`escribiendo…`)
or online, and your own typing is sent while you compose.

Both are reciprocal on WhatsApp: sharing yours is what lets you see theirs. Turn
either off under `[presence]` (this also hides the other side's from you):

```toml
[presence]
send_read_receipts = true
share_presence     = true
```

## Scheduled messages

Open a chat and press `S` to queue a message for later. First enter when to send
it, then the text:

- a duration — `30m`, `2h`, `1h30m`, or in words: `in 5 minutes`, `1 hour 30 minutes`
- a number of days — `2d`, `3 days`
- a clock time — `18:00` (rolls to tomorrow if it has already passed today)
- `tomorrow`, optionally with a time — `tomorrow 9am`

The daemon owns the queue, so scheduled messages fire whether or not the TUI is
open, and survive a restart — anything past due when the daemon starts is sent
immediately. Press `T` to see what's pending and `d` to cancel the selected one.
This is plain scheduling in the daemon; no AI is involved.

## AI reply drafting

Press `a` in an open chat, describe the reply you want ("tell her Saturday works,
but friendly"), and the daemon sends the recent conversation to Claude and drops
an editable draft into the input box. Nothing is sent until you edit it and press
Enter — the model only proposes.

With a draft already in the input, `a` **rewrites** it instead — "make it shorter",
"translate to English", "more formal". Press `s` to get a short **summary** of the
open conversation in an overlay (any key closes it).

Press `A` for the **assistant**: describe a message in plain language from
anywhere ("tell mom I'll be home for dinner"). Claude uses read-only tools to
find the chat and read context, then proposes a message — you see a `Send to X?`
confirmation and choose `[y]` send, `[e]` edit it in the chat first, or `[n]`
cancel. The model never sends; confirming does, through the normal send path.

Ask it to send later and it schedules instead: "in five minutes ask Jeeson if he
wants to play Fortnite" proposes the message with a send time, and confirming
queues it (see [Scheduled messages](#scheduled-messages)). The same works by
voice with `v`.

### Learning your writing style

Instead of hand-writing rules like "don't use slang", the daemon learns how you
write. On a schedule it takes a sample of your own **sent** messages, derives a
short profile of your voice — language, tone, length, punctuation, emoji habits,
and the things you never say — and feeds it to the drafting, rewrite, and
assistant features so their output sounds like you.

The profile is saved to `~/.whatui/style-profile.txt`, which you can read to see
what it learned and edit if you want to steer it. Only your own sent messages are
analyzed, and only when AI is enabled; it's on by default and turned off with
`enabled = false` under `[style]`.

### Voice input

Press `v` to dictate the assistant instruction instead of typing it. Recording
starts immediately; press `v` again to stop (or `esc` to cancel). The audio is
transcribed on-device with [whisper.cpp](https://github.com/ggerganov/whisper.cpp)
and the transcript lands in the assistant input to review before running.

Voice is off unless a whisper model is available. Install the tools and a model:

```bash
brew install whisper-cpp ffmpeg
curl -L -o ~/.whatui/ggml-base.bin \
  https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin
make update
```

`~/.whatui/ggml-base.bin` is the default; override it in `~/.whatui/config.toml`:

```toml
[voice]
model = "/path/to/ggml-small.bin"
```

Recording runs in the TUI (which holds the microphone permission) and
transcription in the daemon. Audio is transcribed locally and the temporary
recording is deleted afterward. See
[go-whisper](https://github.com/diegosalasmartinez/go-whisper) — the recording
and transcription library, developed as a separate module.

By default the daemon shells out to `whisper-cli`. To link whisper.cpp directly
and load the model once for the daemon's lifetime, build with the tag:

```bash
make install TAGS=whisper_cgo
```

This needs the whisper-cpp headers and libraries at link time (Homebrew provides
them) and a native arm64 Go toolchain on Apple Silicon. The default build has
neither requirement, so leave the tag off unless you want the in-process backend.

It's opt-in and off unless an Anthropic API key is present. The daemon (not the
TUI) holds the key; because launchd doesn't inherit your shell environment, put
it in a file:

```bash
printf '%s' "$ANTHROPIC_API_KEY" > ~/.whatui/.anthropic_key
chmod 600 ~/.whatui/.anthropic_key
make update   # restart the daemon so it picks up the key
```

The model defaults to `claude-haiku-4-5` (fast and cheap for short drafts).
Override it in `~/.whatui/config.toml`:

```toml
[ai]
model = "claude-sonnet-5"   # or claude-opus-4-8
```

Only the active chat's recent messages are sent, and message content is not
written to the daemon log.

## Development

SQLite requires CGO and the Xcode Command Line Tools. CI runs these checks on macOS.

```bash
go vet ./...
go test ./...
go build ./...
```

## Project layout

```
cmd/
  whatuid/main.go   # daemon entry point
  whatui/main.go    # TUI entry point
internal/
  ipc/              # Unix socket protocol (daemon <-> TUI)
  whatsapp/         # WhatsApp protocol, persistence, events
  ui/               # BubbleTea TUI panels
  ai/               # Claude reply drafting (provider interface + Anthropic impl)
  config/           # TOML config loader
  notify/           # macOS notification + reply reminder
  paths/            # data-directory resolution (~/.whatui)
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
