# CLAUDE.md — whatui

## Project

**whatui** is a terminal-based WhatsApp client in Go. Goal: scan a QR code and read/send WhatsApp messages from the terminal, like weechat or irssi but for WhatsApp.

## Architecture

Two binaries:
- **`whatuid`** — daemon: maintains WhatsApp connection, saves all events to SQLite, runs via launchd
- **`whatui`** — TUI: connects to daemon via Unix socket, loads DB instantly on open

```
cmd/
  whatuid/main.go               # daemon entry point
  whatui/main.go                # TUI entry point
internal/
  config/config.go              # TOML config loader (theme, keybinds, ai)
  paths/paths.go                # data-dir resolution (~/.whatui, WHATUI_DATA_DIR)
  ai/                           # AI features (daemon-side; imports only the Anthropic SDK)
    provider.go                 # Provider interface (Complete + RunAssistant) + types
    anthropic.go                # Anthropic Complete (drafts/rewrites/summaries)
    assistant.go                # Anthropic tool-use loop (search_chats/get_recent_messages/propose_message)
    service.go                  # orchestration + output validation
    prompts.go                  # system/user prompt construction
    fake.go                     # fake Provider for tests
  style/
    learner.go                  # learns the user's writing style from sent messages; feeds it to ai.Service
  ipc/
    protocol.go                 # shared types: Command, Event, Chat, Message + constants
    server.go                   # daemon side: listen on socket, fan-out events, dispatch commands
    client.go                   # TUI side: dial socket, stream events, send commands
  whatsapp/
    client.go                   # whatsmeow wrapper: connect, send, load chats/messages
    auth.go                     # QR code auth flow
    events.go                   # event definitions + whatsmeow event → internal event
    chats.go                    # Chat struct + history sync conversion
    messages.go                 # Message struct + send
    store.go                    # SQLite persistence (whatui-data.db)
  ui/
    app.go                      # root BubbleTea model + keybindings + layout
    chatlist.go                 # left panel: chat list with unread badges
    messages.go                 # right panel: message history
    input.go                    # bottom input (bubbles/textarea)
    statusbar.go                # mode + connection indicator
    styles.go                   # lipgloss color palette and styles
```

## IPC Protocol

Socket: `/tmp/whatui-daemon.sock` — newline-delimited JSON

**Commands (TUI → daemon):** `loadChats`, `loadMessages` (+ chatJID), `send` (+ jid, text, optional quotedID for replies), `downloadMedia` (+ chatJID, messageID), `aiGenerateReply` (+ chatJID, instruction), `aiRewrite` (+ text, instruction), `aiSummarize` (+ chatJID), `aiAssistant` (+ instruction), `transcribe` (+ path to a recorded WAV), `scheduleMessage` (+ jid, text, sendAt unix), `loadScheduled`, `cancelScheduled` (+ scheduledID), `openChat` (+ chatJID: marks read / subscribes presence), `typing` (+ chatJID, text="composing"/"paused") — AI commands carry a requestID

**Events (daemon → TUI):** `chatsLoaded`, `messagesLoaded`, `message`, `chatUpdated`, `reaction`, `qrCode`, `mediaReady` (+ path/error), `aiDraftReady` (+ text/error — draft & rewrite), `aiSummary` (+ text/error), `aiProposal` (+ chatJID, text, error), `transcript` (+ text/error), `scheduledLoaded` (+ scheduled: the full pending list, broadcast on every add/cancel/send), `reminder` (+ chatJID, text=contact name — a watched contact is waiting on a reply), `receipt` (+ chatJID, messageIDs, status — the user's sent messages advanced to delivered/read), `typing` (+ chatJID, typing — a contact is composing), `presence` (+ chatJID, online, lastSeen — a contact's online state)

**Read receipts & presence** (`[presence]` config, both default on): incoming `events.Receipt` advance a sent message's `status` (delivered/read → blue ticks); opening a chat (`openChat` command) marks its incoming messages read via `MarkChatRead` (grouped by sender). Typing/online is reciprocal — the daemon sends its own presence available at startup and subscribes to a contact on open (DMs only), which is what makes WhatsApp forward the contact's `ChatPresence` (typing) and `Presence` (online/last-seen); those surface in the status bar for the open chat. The user's own typing is sent on entering/leaving insert mode. `send_read_receipts` and `share_presence` gate each direction; turning them off also hides the other side's (WhatsApp reciprocity).

**Scheduled messages** (`S`/`T`): a daemon-side scheduler (`server.go` `runScheduler`) ticks every 30s, sends anything past due through the same `deliver` path as a normal send, and self-heals on restart (past-due rows fire immediately). Persisted in the `scheduled_messages` table so the queue outlives the TUI and daemon. Failed sends retry up to 5 times, then drop.

`S` parses the time locally (`parseScheduleTime` in `app.go`): durations (`30m`, `1 hour 30 minutes`, `in 5 min`), days (`2d`), clock (`18:00`), `tomorrow [time]`. The **assistant** (`A`/`V`) can also schedule: `propose_message` takes an optional `send_in_minutes`, so "in 5 min tell X…" yields a proposal with a send time; confirming (`y`) routes through `scheduleMessage` instead of `send`. The scheduler itself is rule-based — the model only picks the delay when the user explicitly invokes the assistant.

The `ui` package imports only `ipc`, never `whatsapp` or `ai`. AI lives daemon-side and never sends: draft/rewrite land in the input, summaries and assistant proposals show overlays, and confirming a proposal (`y`) reuses the normal `send` command. `ai.Provider` = `Complete` (drafts/rewrites/summaries) + `RunAssistant` (tool loop). The tool loop's read-only tools (`search_chats`, `get_recent_messages`) and terminal `propose_message` are executed by an `ai.Tools` implementation the daemon supplies (backed by the store), so the `ai` package stays vendor-only.

**Writing-style learning** (`internal/style`): `Learner` periodically samples the user's own sent messages (`Client.RecentSentTexts`), asks the model for a concise style profile via `ai.Service.ExtractStyle`, persists it to `~/.whatui/style-profile.txt`, and exposes it through `Learner.Current`. `main.go` wires `aiService.SetStyleSource(learner.Current)`, so drafts/rewrites/assistant follow the learned profile (`ai.styleInstructions`) instead of the hardcoded neutral `styleGuidance` baseline. No import cycle: `style` imports `ai`; `ai` only holds a `func() string`. Refreshes at startup (if stale) and every `interval_hours`. Opt-in via `[style] enabled` (on by default), needs AI enabled; only the user's outgoing text is analyzed.

**Voice input** (`V`): the TUI records (it holds the mic permission via the terminal; the launchd daemon would not) using `go-whisper`'s `Recorder`, sends the temp WAV path over `transcribe`, and the daemon transcribes it with `go-whisper`'s `Transcriber` (whisper.cpp). The transcript lands in the assistant input to review. The WAV is deleted after transcription; no audio is kept.

## Key Types

- `ipc.Chat` — JID, Name, LastMessage, LastMessageAt, UnreadCount
- `ipc.Message` — ID, ChatJID, Sender, SenderName, Content, Timestamp, IsFromMe, QuotedID
- `ipc.Event` — single struct, type discriminated by `Type` string field
- `ipc.Command` — single struct, type discriminated by `Type` string field
- `ui.App` — root BubbleTea model; holds chatList, msgPane, inputBox, statusBar, focus, width, height

## Databases

All runtime files (databases, `config.toml`, `whatuid.log`) live in the **data
directory** — `~/.whatui` by default, overridable via the `WHATUI_DATA_DIR` env
var. Paths are resolved by `internal/paths`. This lives outside `~/Documents` on
purpose: that folder is TCC-protected on macOS, and a launchd agent can't read it
without a Full Disk Access grant. `internal/ui` never touches the DB (socket only).

| File | Purpose |
|------|---------|
| `~/.whatui/whatui.db` | whatsmeow device/session store (do not touch manually) |
| `~/.whatui/whatui-data.db` | app store: `chats` + `messages` + `scheduled_messages` tables |
| `~/.whatui/style-profile.txt` | learned writing-style profile (regenerated by the daemon; user-editable) |

**Message retention:** `store.go` self-prunes to `MessageLimit` (100) newest
messages per chat on every insert — the DB is bounded, not an infinite log.

`messages` schema: `(id, chat_jid) PK, sender, sender_name, content, timestamp, is_from_me, quoted_id, status` (`status`: outgoing delivery 1 sent / 2 delivered / 3 read)
`chats` schema: `jid PK, name, last_message, last_message_at, unread_count`
`scheduled_messages` schema: `id PK, chat_jid, text, send_at, created_at, attempts` — pending future sends, drained by the daemon scheduler

**Reply reminders** (`internal/notify`): the daemon nudges the user to reply to watched contacts. Watched = the config `contacts` list plus the top `auto_watch_top` direct contacts by the user's own sent-message count (`Client.TopSentContacts`). Computed at startup and refreshed every 6h in place via `refreshWatched` → `Notifier.SetWatched` (guarded by the notifier mutex), so a long-running daemon stays current without a restart — mirroring the style learner's loop. Each reminder fires within active hours as a macOS banner and via `Notifier.OnRemind`, which the server broadcasts as an `EvtReminder`. The TUI surfaces it three ways: a status-bar `⏰ N waiting` indicator, a clock badge on the chat in the list, and an OSC 9 desktop notification (`desktopNotify`, first reminder per chat only). Opening the chat clears the in-app reminder; the macOS loop stops on reply (`OnOutgoing`).

## Keybindings (normal mode)

| Key | Action |
|-----|--------|
| `h` / `l` | switch focus: chats ↔ messages |
| `j` / `k` | move down/up in focused panel (chat list, or message selection) |
| `enter` | load messages for selected chat; in the message pane, open the selected image/video, or the message's link in the browser |
| `g` / `G` | top / bottom |
| `y` | copy selected message text to clipboard (message pane) |
| `r` | reply to selected message, quoting it (message pane; `esc` cancels) |
| `a` | AI: draft a reply, or rewrite the current draft if the input has text (needs API key; `esc` cancels) |
| `s` | AI: summarize the open conversation in an overlay (needs API key; any key closes) |
| `A` | AI assistant: describe a message to send; tool loop finds the chat, then a confirm overlay (`y`/`e`/`n`). Ask to send later ("in 5 min tell X…") and it proposes a scheduled send instead |
| `v` / `V` | voice: record an assistant instruction (press again to stop, `esc` cancels); transcribed on-device, lands in the assistant input |
| `S` | schedule a message to the open chat: enter a time (`30m`, `2h`, `18:00`, `tomorrow 9am`), then the text; the daemon sends it later (`esc` cancels) |
| `T` | show pending scheduled messages in an overlay (`j`/`k` move, `d` cancels the selected one, `esc` closes) |
| `/` | search chats |
| `i` | enter insert mode (compose) |
| `q` / `:q` | quit |

**Search mode:** type to filter chats by name, `↑`/`↓` to move through results, `enter` to open, `esc` to cancel. `j`/`k` are query text here, not navigation.

**Insert mode:** `esc` to cancel, `enter` to send.

## Data Flow

```
Daemon startup:  NewClient → Connect (QR if needed) → ipc.Server.Listen
Incoming msg:    whatsmeow event → handleEvent() → save to store → broadcast to TUI clients
TUI startup:     ipc.Dial() → SendCommand(loadChats) → receives chatsLoaded event
Chat open:       SendCommand(loadMessages) → receives messagesLoaded event
Outgoing msg:    i + type + enter → SendCommand(send) → daemon → whatsmeow
```

## Rendering Notes

**Emoji in terminal:** WhatsApp names and messages often contain ZWJ sequences (👨‍👩‍👧‍👦), skin-tone modifiers (👍🏼), and variation selectors. Most terminal emulators render these components separately, producing box characters (□) and wrong column widths that break panel layout.

**Rule:** always pass WhatsApp text through `stripZWJ()` (defined in `internal/ui/chatlist.go`) before display or before measuring with `runewidth.StringWidth`. This strips the invisible combiners so the emoji display as their base form (👍 instead of 👍🏼) without corrupting the layout.

**All three places this applies in the UI — every one must use `stripZWJ` + `runewidth.Truncate`:**
1. Chat list names — `chatlist.go` `view()`
2. Message content words — `messages.go` `view()` word-wrap loop
3. Message header sender names — `messages.go` `view()` header line

## Build & Run

```bash
# Daemon (keep running, manages WhatsApp connection)
go build -o whatuid ./cmd/whatuid/
./whatuid

# TUI (open/close freely)
go run ./cmd/whatui/
```

## Development Commands (aliases in ~/.zshrc)

```bash
whatuid-restart   # rebuild daemon binary + restart launchd service
whatuid-logs      # tail -f whatuid.log
```

## launchd Service

Plist: `~/Library/LaunchAgents/com.diegosalas.whatuid.plist`
- Auto-starts on login
- Auto-restarts on crash (`KeepAlive: true`)
- Logs to `whatuid.log`

```bash
launchctl load   ~/Library/LaunchAgents/com.diegosalas.whatuid.plist   # start
launchctl unload ~/Library/LaunchAgents/com.diegosalas.whatuid.plist   # stop
launchctl list | grep whatuid                                           # check
```

## Dependencies

- `go.mau.fi/whatsmeow` — WhatsApp multi-device protocol
- `charmbracelet/bubbletea` — TUI framework (Elm architecture)
- `charmbracelet/lipgloss` — terminal styling
- `charmbracelet/bubbles` — textarea widget
- `mattn/go-sqlite3` — SQLite driver (requires CGO)
- `mdp/qrterminal/v3` — QR code rendering
- `BurntSushi/toml` — config parsing
- `anthropics/anthropic-sdk-go` — Claude API (AI reply drafting)
- `diegosalasmartinez/go-whisper` — mic recording + whisper.cpp transcription (separate module; local `replace` until published)

## Current State

**Working:** QR auth, real-time message receive, send text and quoted replies, chat list with unread badges, message history (last 100/chat), reactions, quoted replies, @mention name resolution, reply reminders (auto-watch frequent contacts, in-TUI + macOS + OSC alerts), read receipts (delivery ticks + mark-read on open), typing/presence indicators, config-driven auto-replies, scheduled messages (`S`/`T`, daemon-side, survives restart), writing-style learning (daemon derives your voice from sent messages and feeds it to the AI features), opening image/video originals in the OS viewer and links in the browser (select + enter), AI reply drafting/rewrite/summary + natural-language assistant with tool calling + on-device voice input (opt-in, `a`/`s`/`A`/`V`), vi navigation, SQLite persistence, display names (incl. LID→phone→contact resolution), daemon+TUI split via Unix socket IPC.

**Not yet implemented:**
- Theme switching (config field exists, styles not wired)
- Keybind config override (field exists, not wired)
- Inline media rendering (images open externally; audio/stickers/documents show as placeholders)
- Group member info
- Message search (chat-name search works; full-text over history does not)
