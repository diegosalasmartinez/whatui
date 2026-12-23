package ui

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	gowhisper "github.com/diegosalasmartinez/go-whisper"

	"github.com/diegosalasmartinez/whatui/internal/ipc"
	"github.com/mdp/qrterminal/v3"
)

type panel int

const (
	panelChats panel = iota
	panelMessages
)

type msgReceived struct{ msg ipc.Message }
type qrCodeReceived struct{ code string }
type chatsLoaded struct{ chats []ipc.Chat }
type chatUpdated struct{ chat ipc.Chat }
type messagesLoaded struct {
	chatJID  string
	messages []ipc.Message
}
type reactionReceived struct {
	chatJID   string
	messageID string
	reactions map[string]int
}
type mediaReady struct {
	path string
	err  string
}
type aiDraftReceived struct {
	text string
	err  string
}
type aiSummaryReceived struct {
	text string
	err  string
}
type aiProposalReceived struct {
	chatJID string
	text    string
	sendAt  int64
	err     string
}

type recordingDone struct {
	wav string
	err string
}
type transcriptReceived struct {
	text string
	err  string
}
type scheduledLoaded struct{ list []ipc.ScheduledMessage }
type reminderReceived struct {
	chatJID string
	name    string
}
type receiptReceived struct {
	chatJID    string
	messageIDs []string
	status     int
}
type typingReceived struct {
	chatJID string
	typing  bool
}
type presenceReceived struct {
	chatJID  string
	online   bool
	lastSeen int64
}

// proposal is a message the assistant wants to send, awaiting confirmation.
// A non-zero sendAt means the assistant scheduled it rather than sending now.
type proposal struct {
	chatJID     string
	contactName string
	text        string
	sendAt      time.Time
}
type unknownEvent struct{}
type daemonDisconnected struct{}
type reconnectFailed struct{}
type daemonReconnected struct{ client *ipc.Client }

func waitForEvent(ch <-chan ipc.Event) tea.Cmd {
	return func() tea.Msg {
		evt, ok := <-ch
		if !ok {
			return daemonDisconnected{}
		}
		switch evt.Type {
		case ipc.EvtQRCode:
			return qrCodeReceived{code: evt.QRCode}
		case ipc.EvtMessage:
			return msgReceived{msg: *evt.Message}
		case ipc.EvtChatsLoaded:
			return chatsLoaded{chats: evt.Chats}
		case ipc.EvtChatUpdated:
			return chatUpdated{chat: *evt.Chat}
		case ipc.EvtMessagesLoaded:
			return messagesLoaded{chatJID: evt.ChatJID, messages: evt.Messages}
		case ipc.EvtReaction:
			return reactionReceived{chatJID: evt.ChatJID, messageID: evt.MessageID, reactions: evt.Reactions}
		case ipc.EvtMediaReady:
			return mediaReady{path: evt.Path, err: evt.Error}
		case ipc.EvtAIDraftReady:
			return aiDraftReceived{text: evt.Text, err: evt.Error}
		case ipc.EvtAISummary:
			return aiSummaryReceived{text: evt.Text, err: evt.Error}
		case ipc.EvtAIProposal:
			return aiProposalReceived{chatJID: evt.ChatJID, text: evt.Text, sendAt: evt.SendAt, err: evt.Error}
		case ipc.EvtTranscript:
			return transcriptReceived{text: evt.Text, err: evt.Error}
		case ipc.EvtScheduledLoaded:
			return scheduledLoaded{list: evt.Scheduled}
		case ipc.EvtReminder:
			return reminderReceived{chatJID: evt.ChatJID, name: evt.Text}
		case ipc.EvtReceipt:
			return receiptReceived{chatJID: evt.ChatJID, messageIDs: evt.MessageIDs, status: evt.Status}
		case ipc.EvtTyping:
			return typingReceived{chatJID: evt.ChatJID, typing: evt.Typing}
		case ipc.EvtPresence:
			return presenceReceived{chatJID: evt.ChatJID, online: evt.Online, lastSeen: evt.LastSeen}
		default:
			log.Printf("ui: unhandled event type %q", evt.Type)
			return unknownEvent{}
		}
	}
}

// Root Bubble Tea model.
type App struct {
	client            *ipc.Client
	chatList          chatList
	msgPane           messagePane
	inputBox          inputBox
	statusBar         statusBar
	focus             panel
	activeChatJID     string                 // JID of the chat currently loaded in the messages pane
	replyTo           *ipc.Message           // message being replied to while composing, if any
	aiSeq             int                    // counter for AI draft request IDs
	aiRewrite         bool                   // true while the AI instruction targets an existing draft
	pendingDraft      string                 // the draft being rewritten (restored on cancel)
	aiSummary         string                 // non-empty shows the conversation-summary overlay
	pendingPropose    *proposal              // non-nil shows the assistant confirmation overlay
	scheduled         []ipc.ScheduledMessage // pending scheduled messages, kept in sync with the daemon
	showSchedule      bool                   // true shows the scheduled-messages overlay
	scheduleCursor    int                    // selected row in the scheduled overlay
	scheduleWhenSet   bool                   // in modeSchedule: true once the time is entered, awaiting text
	scheduleAt        time.Time              // parsed send time captured in the first schedule step
	pendingScheduleAt time.Time              // set while editing a scheduled proposal: Enter schedules for this time, not now
	reminders         map[string]string      // chat JID → contact name, for contacts waiting on a reply
	chatTyping        bool                   // the open chat's contact is composing
	chatOnline        bool                   // the open chat's contact is online
	chatLastSeen      int64                  // the open chat's contact's last-seen unix time
	recorder          gowhisper.Recorder
	recording         bool
	recordCancel      context.CancelFunc // cancels the in-progress recording
	recordDiscard     bool               // set when the user cancels instead of stopping
	qrCode            string             // non-empty while waiting for QR scan
	width             int
	height            int
}

func NewApp(client *ipc.Client) App {
	return App{
		client:   client,
		chatList: chatList{focused: true, unread: make(map[string]bool), reminders: make(map[string]bool)},
		msgPane:  messagePane{},
		inputBox: newInputBox(),
		statusBar: statusBar{
			mode:      modeNormal,
			connected: true,
		},
		focus:     panelChats,
		recorder:  gowhisper.NewFFmpegRecorder(),
		reminders: make(map[string]string),
	}
}

func (a App) Init() tea.Cmd {
	return tea.Batch(
		waitForEvent(a.client.Events()),
		func() tea.Msg {
			_ = a.client.SendCommand(ipc.Command{Type: ipc.CmdLoadChats})
			return nil
		},
		func() tea.Msg {
			_ = a.client.SendCommand(ipc.Command{Type: ipc.CmdLoadScheduled})
			return nil
		},
	)
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.layout()
		a.msgPane.scrollToSelected()
		return a, nil

	case qrCodeReceived:
		a.qrCode = msg.code
		return a, waitForEvent(a.client.Events())

	case chatsLoaded:
		if len(msg.chats) > 0 {
			a.qrCode = "" // pairing complete — history sync arrived with real chats
		}
		wasEmpty := len(a.chatList.chats) == 0
		for _, chat := range msg.chats {
			a.upsertChat(chat)
			// Seed the unread indicator from what WhatsApp reports, but never
			// re-flag a chat the user already opened this session.
			if _, tracked := a.chatList.unread[chat.JID]; !tracked {
				a.chatList.unread[chat.JID] = chat.UnreadCount > 0
			}
		}
		cmds := []tea.Cmd{waitForEvent(a.client.Events())}
		if wasEmpty {
			cmds = append(cmds, sendLoadMessages(a.client, a.chatList.selectedJID()))
		}
		return a, tea.Batch(cmds...)

	case msgReceived:
		if msg.msg.ChatJID == a.activeChatJID {
			a.msgPane.appendMessage(msg.msg)
			if !msg.msg.IsFromMe && a.chatTyping {
				a.chatTyping = false // they sent it, so they've stopped typing
				a.refreshPresence()
			}
		} else if !msg.msg.IsFromMe {
			// An incoming message in a chat we're not looking at: flag it.
			a.chatList.unread[msg.msg.ChatJID] = true
		}
		return a, waitForEvent(a.client.Events())

	case chatUpdated:
		a.upsertChat(msg.chat)
		return a, waitForEvent(a.client.Events())

	case messagesLoaded:
		a.msgPane.setMessages(msg.messages)
		a.activeChatJID = msg.chatJID
		a.chatList.unread[msg.chatJID] = false // opening a chat marks it read
		// Presence is per-chat; drop the previous chat's state until fresh events arrive.
		a.chatTyping, a.chatOnline, a.chatLastSeen = false, false, 0
		a.refreshPresence()
		if _, ok := a.reminders[msg.chatJID]; ok {
			delete(a.reminders, msg.chatJID)
			delete(a.chatList.reminders, msg.chatJID)
			a.refreshReminderStatus()
		}
		return a, waitForEvent(a.client.Events())

	case reactionReceived:
		if msg.chatJID == a.activeChatJID {
			for i, m := range a.msgPane.messages {
				if m.ID == msg.messageID {
					a.msgPane.messages[i].Reactions = msg.reactions
					break
				}
			}
		}
		return a, waitForEvent(a.client.Events())

	case mediaReady:
		if msg.err != "" {
			a.statusBar.notice = "media: " + msg.err
			return a, waitForEvent(a.client.Events())
		}
		a.statusBar.notice = ""
		return a, tea.Batch(waitForEvent(a.client.Events()), openExternal(msg.path))

	case aiDraftReceived:
		if msg.err != "" {
			a.statusBar.notice = "AI: " + msg.err
			return a, waitForEvent(a.client.Events())
		}
		// Drop the draft into the input box and switch to insert mode so the
		// user edits and sends it through the normal flow — nothing auto-sends.
		a.inputBox.setValue(msg.text)
		a.statusBar.notice = "AI draft ready — edit and Enter to send"
		a.statusBar.mode = modeInsert
		a.focus = panelMessages
		a.inputBox.focus()
		a.chatList.focused = false
		a.msgPane.focused = true
		return a, waitForEvent(a.client.Events())

	case aiSummaryReceived:
		if msg.err != "" {
			a.statusBar.notice = "AI: " + msg.err
		} else {
			a.aiSummary = msg.text
			a.statusBar.notice = ""
		}
		return a, waitForEvent(a.client.Events())

	case aiProposalReceived:
		if msg.err != "" {
			a.statusBar.notice = "AI: " + msg.err
		} else {
			p := &proposal{
				chatJID:     msg.chatJID,
				contactName: a.chatList.nameFor(msg.chatJID),
				text:        msg.text,
			}
			if msg.sendAt > 0 {
				p.sendAt = time.Unix(msg.sendAt, 0)
			}
			a.pendingPropose = p
			a.statusBar.notice = ""
		}
		return a, waitForEvent(a.client.Events())

	case recordingDone:
		// Local message from the recorder command — do NOT re-arm waitForEvent
		// (the IPC listener chain is independent).
		a.recording = false
		a.recordCancel = nil
		if a.recordDiscard {
			a.recordDiscard = false
			if msg.wav != "" {
				os.Remove(msg.wav)
			}
			return a, nil
		}
		if msg.err != "" {
			a.statusBar.notice = "voice: " + msg.err
			return a, nil
		}
		a.statusBar.notice = "transcribing…"
		return a, sendTranscribe(a.client, msg.wav)

	case transcriptReceived:
		if msg.err != "" {
			a.statusBar.notice = "voice: " + msg.err
			return a, waitForEvent(a.client.Events())
		}
		// Drop the transcript into the assistant input to review, then Enter runs it.
		a.inputBox.setValue(msg.text)
		a.statusBar.mode = modeAssistant
		a.focus = panelMessages
		a.inputBox.focus()
		a.chatList.focused = false
		a.msgPane.focused = true
		a.statusBar.notice = "review and Enter to run the assistant"
		return a, waitForEvent(a.client.Events())

	case scheduledLoaded:
		a.scheduled = msg.list
		if a.scheduleCursor >= len(a.scheduled) {
			a.scheduleCursor = len(a.scheduled) - 1
		}
		if a.scheduleCursor < 0 {
			a.scheduleCursor = 0
		}
		return a, waitForEvent(a.client.Events())

	case receiptReceived:
		if msg.chatJID == a.activeChatJID {
			ids := make(map[string]bool, len(msg.messageIDs))
			for _, id := range msg.messageIDs {
				ids[id] = true
			}
			for i, m := range a.msgPane.messages {
				if ids[m.ID] && m.IsFromMe && msg.status > m.Status {
					a.msgPane.messages[i].Status = msg.status
				}
			}
		}
		return a, waitForEvent(a.client.Events())

	case typingReceived:
		if msg.chatJID == a.activeChatJID {
			a.chatTyping = msg.typing
			a.refreshPresence()
		}
		return a, waitForEvent(a.client.Events())

	case presenceReceived:
		if msg.chatJID == a.activeChatJID {
			a.chatOnline = msg.online
			a.chatLastSeen = msg.lastSeen
			a.refreshPresence()
		}
		return a, waitForEvent(a.client.Events())

	case reminderReceived:
		if msg.chatJID == a.activeChatJID {
			return a, waitForEvent(a.client.Events())
		}
		newReminder := a.reminders[msg.chatJID] == ""
		a.reminders[msg.chatJID] = msg.name
		a.chatList.reminders[msg.chatJID] = true
		a.refreshReminderStatus()
		cmds := []tea.Cmd{waitForEvent(a.client.Events())}
		// Ping the terminal (Warp/iTerm) only on the first reminder for a chat,
		// so the repeating daemon reminders don't spam desktop notifications.
		if newReminder {
			cmds = append(cmds, desktopNotify(msg.name+" is waiting for a reply"))
		}
		return a, tea.Batch(cmds...)

	case unknownEvent:
		return a, waitForEvent(a.client.Events())

	case daemonDisconnected:
		log.Println("ui: daemon disconnected, reconnecting...")
		a.statusBar.connected = false
		return a, reconnectCmd()

	case reconnectFailed:
		return a, reconnectCmd()

	case daemonReconnected:
		log.Println("ui: daemon reconnected")
		a.client = msg.client
		a.statusBar.connected = true
		cmds := []tea.Cmd{
			waitForEvent(a.client.Events()),
			func() tea.Msg {
				_ = a.client.SendCommand(ipc.Command{Type: ipc.CmdLoadChats})
				return nil
			},
		}
		if jid := a.chatList.selectedJID(); jid != "" {
			cmds = append(cmds, sendLoadMessages(a.client, jid))
		}
		return a, tea.Batch(cmds...)

	case tea.KeyMsg:
		return a.handleKey(msg)
	}

	if a.statusBar.mode == modeInsert {
		var cmd tea.Cmd
		a.inputBox, cmd = a.inputBox.update(msg)
		return a, cmd
	}

	return a, nil
}

func (a *App) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		a.statusBar.mode = modeNormal
		a.chatList.query = ""
		a.statusBar.query = ""
		for i, c := range a.chatList.chats {
			if c.JID == a.activeChatJID {
				a.chatList.cursor = i
				break
			}
		}
		return a, nil
	case "enter":
		jid := a.chatList.selectedJID()
		if jid == "" {
			return a, nil
		}
		a.statusBar.mode = modeNormal
		a.chatList.query = ""
		a.statusBar.query = ""
		for i, c := range a.chatList.chats {
			if c.JID == jid {
				a.chatList.cursor = i
				break
			}
		}
		return a, tea.Batch(sendLoadMessages(a.client, jid), sendOpenChat(a.client, jid))
	case "backspace":
		if len(a.chatList.query) > 0 {
			runes := []rune(a.chatList.query)
			a.chatList.query = string(runes[:len(runes)-1])
			a.statusBar.query = a.chatList.query
			a.chatList.cursor = 0
		}
		return a, nil
	case "down":
		a.chatList.moveDown()
		return a, nil
	case "up":
		a.chatList.moveUp()
		return a, nil
	default:
		// Everything else is query text — including j/k, which only navigate
		// in normal mode. Use the arrow keys to move through results here.
		if !msg.Alt && len(msg.Runes) > 0 {
			a.chatList.query += string(msg.Runes)
			a.statusBar.query = a.chatList.query
			a.chatList.cursor = 0
		}
		return a, nil
	}
}

// handleScheduleKey drives the two-step schedule composer: first the send time,
// then the message text. esc cancels either step.
func (a *App) handleScheduleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		a.statusBar.mode = modeNormal
		a.scheduleWhenSet = false
		a.inputBox.reset()
		a.inputBox.blur()
		a.statusBar.notice = ""
		return a, nil
	case "enter":
		if !a.scheduleWhenSet {
			when, err := parseScheduleTime(a.inputBox.value(), time.Now())
			if err != nil {
				a.statusBar.notice = "schedule: " + err.Error()
				return a, nil
			}
			a.scheduleAt = when
			a.scheduleWhenSet = true
			a.inputBox.reset()
			a.statusBar.notice = "Schedule for " + formatScheduleTime(when) + " — type the message"
			return a, nil
		}
		text := strings.TrimSpace(a.inputBox.value())
		jid, when := a.activeChatJID, a.scheduleAt
		a.statusBar.mode = modeNormal
		a.scheduleWhenSet = false
		a.inputBox.reset()
		a.inputBox.blur()
		if text == "" || jid == "" {
			a.statusBar.notice = ""
			return a, nil
		}
		a.statusBar.notice = "scheduled for " + formatScheduleTime(when)
		return a, sendScheduleMessage(a.client, jid, text, when)
	}
	var cmd tea.Cmd
	a.inputBox, cmd = a.inputBox.update(msg)
	return a, cmd
}

func (a *App) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// While recording: V/enter stop and transcribe, esc discards.
	if a.recording {
		switch msg.String() {
		case "esc":
			a.recordDiscard = true
			if a.recordCancel != nil {
				a.recordCancel()
			}
			a.statusBar.notice = "cancelled"
		case "v", "V", "enter":
			if a.recordCancel != nil {
				a.recordCancel()
			}
			a.statusBar.notice = "transcribing…"
		}
		return a, nil
	}
	// The summary overlay is modal: any key dismisses it.
	if a.aiSummary != "" {
		a.aiSummary = ""
		return a, nil
	}
	// The assistant proposal is modal: y sends, e edits in context, n/esc cancels.
	if a.pendingPropose != nil {
		p := a.pendingPropose
		switch msg.String() {
		case "y":
			jid, text, name, at := p.chatJID, p.text, p.contactName, p.sendAt
			a.pendingPropose = nil
			if !at.IsZero() {
				a.statusBar.notice = "scheduled for " + name + " at " + formatScheduleTime(at)
				return a, sendScheduleMessage(a.client, jid, text, at)
			}
			go func() { _ = a.client.SendCommand(ipc.Command{Type: ipc.CmdSend, JID: jid, Text: text}) }()
			a.statusBar.notice = "sent to " + name
			return a, nil
		case "e":
			a.pendingPropose = nil
			a.inputBox.setValue(p.text)
			a.statusBar.mode = modeInsert
			a.focus = panelMessages
			a.inputBox.focus()
			a.chatList.focused = false
			a.msgPane.focused = true
			if !p.sendAt.IsZero() {
				a.pendingScheduleAt = p.sendAt
				a.statusBar.notice = "editing — Enter to schedule for " + p.contactName + " at " + formatScheduleTime(p.sendAt)
			} else {
				a.statusBar.notice = "editing — Enter to send to " + p.contactName
			}
			return a, sendLoadMessages(a.client, p.chatJID)
		case "n", "esc":
			a.pendingPropose = nil
			a.statusBar.notice = "cancelled"
			return a, nil
		}
		return a, nil // ignore other keys while the proposal is up
	}
	// The scheduled-messages overlay is modal: j/k select, d cancels, esc closes.
	if a.showSchedule {
		switch msg.String() {
		case "esc", "q", "T":
			a.showSchedule = false
		case "j", "down":
			if a.scheduleCursor < len(a.scheduled)-1 {
				a.scheduleCursor++
			}
		case "k", "up":
			if a.scheduleCursor > 0 {
				a.scheduleCursor--
			}
		case "d", "x":
			if a.scheduleCursor < len(a.scheduled) {
				id := a.scheduled[a.scheduleCursor].ID
				a.statusBar.notice = "cancelled scheduled message"
				return a, sendCancelScheduled(a.client, id)
			}
		}
		return a, nil
	}
	if a.statusBar.mode == modeSearch {
		return a.handleSearchKey(msg)
	}
	if a.statusBar.mode == modeSchedule {
		return a.handleScheduleKey(msg)
	}
	if a.statusBar.mode == modeInsert {
		switch msg.String() {
		case "esc":
			a.statusBar.mode = modeNormal
			a.inputBox.blur()
			a.replyTo = nil
			a.pendingScheduleAt = time.Time{}
			a.statusBar.notice = ""
			return a, sendTyping(a.client, a.activeChatJID, false)
		case "enter":
			text := strings.TrimSpace(a.inputBox.value())
			// Editing a scheduled proposal keeps its send time — Enter reschedules,
			// it does not send now.
			if text != "" && a.activeChatJID != "" && !a.pendingScheduleAt.IsZero() {
				at := a.pendingScheduleAt
				cmd := sendScheduleMessage(a.client, a.activeChatJID, text, at)
				a.inputBox.reset()
				a.replyTo = nil
				a.pendingScheduleAt = time.Time{}
				a.statusBar.notice = "scheduled for " + formatScheduleTime(at)
				return a, tea.Batch(cmd, sendTyping(a.client, a.activeChatJID, false))
			}
			if text != "" && a.activeChatJID != "" {
				cmd := ipc.Command{Type: ipc.CmdSend, JID: a.activeChatJID, Text: text}
				if a.replyTo != nil {
					cmd.QuotedID = a.replyTo.ID
				}
				go func() { _ = a.client.SendCommand(cmd) }()
				a.inputBox.reset()
			}
			a.replyTo = nil
			a.statusBar.notice = ""
			return a, sendTyping(a.client, a.activeChatJID, false)
		}
		var cmd tea.Cmd
		a.inputBox, cmd = a.inputBox.update(msg)
		return a, cmd
	}
	if a.statusBar.mode == modeAI {
		switch msg.String() {
		case "esc":
			if a.aiRewrite {
				a.inputBox.setValue(a.pendingDraft) // don't lose the draft
			} else {
				a.inputBox.reset()
			}
			a.aiRewrite = false
			a.pendingDraft = ""
			a.statusBar.mode = modeNormal
			a.inputBox.blur()
			a.statusBar.notice = ""
			return a, nil
		case "enter":
			instruction := a.inputBox.value()
			rewrite, draft := a.aiRewrite, a.pendingDraft
			a.aiRewrite = false
			a.pendingDraft = ""
			a.inputBox.reset()
			a.inputBox.blur()
			a.statusBar.mode = modeNormal
			if instruction == "" {
				if rewrite {
					a.inputBox.setValue(draft)
				}
				a.statusBar.notice = ""
				return a, nil
			}
			a.aiSeq++
			reqID := fmt.Sprintf("ai-%d", a.aiSeq)
			if rewrite {
				a.statusBar.notice = "rewriting…"
				return a, sendAIRewrite(a.client, draft, instruction, reqID)
			}
			if a.activeChatJID == "" {
				a.statusBar.notice = ""
				return a, nil
			}
			a.statusBar.notice = "generating reply…"
			return a, sendAIGenerateReply(a.client, a.activeChatJID, instruction, reqID)
		}
		var cmd tea.Cmd
		a.inputBox, cmd = a.inputBox.update(msg)
		return a, cmd
	}
	if a.statusBar.mode == modeAssistant {
		switch msg.String() {
		case "esc":
			a.statusBar.mode = modeNormal
			a.inputBox.blur()
			a.inputBox.reset()
			a.statusBar.notice = ""
			return a, nil
		case "enter":
			instruction := a.inputBox.value()
			a.inputBox.reset()
			a.inputBox.blur()
			a.statusBar.mode = modeNormal
			if instruction != "" {
				a.aiSeq++
				reqID := fmt.Sprintf("ai-%d", a.aiSeq)
				a.statusBar.notice = "thinking…"
				return a, sendAIAssistant(a.client, instruction, reqID)
			}
			a.statusBar.notice = ""
			return a, nil
		}
		var cmd tea.Cmd
		a.inputBox, cmd = a.inputBox.update(msg)
		return a, cmd
	}

	switch msg.String() {
	case "q", ":q":
		return a, tea.Quit
	case "A":
		a.statusBar.mode = modeAssistant
		a.focus = panelMessages
		a.inputBox.reset()
		a.inputBox.focus()
		a.chatList.focused = false
		a.msgPane.focused = true
		a.statusBar.notice = "Assistant: what should I do? (e.g. tell mom I'm on my way)"
	case "v", "V":
		ctx, cancel := context.WithCancel(context.Background())
		a.recordCancel = cancel
		a.recording = true
		a.recordDiscard = false
		a.statusBar.notice = "recording… v to stop, esc to cancel"
		return a, recordVoice(a.recorder, ctx)
	case "a":
		// With a draft in the input, transform it; otherwise draft a new reply.
		if strings.TrimSpace(a.inputBox.value()) != "" {
			a.aiRewrite = true
			a.pendingDraft = a.inputBox.value()
			a.inputBox.reset()
			a.statusBar.mode = modeAI
			a.focus = panelMessages
			a.inputBox.focus()
			a.chatList.focused = false
			a.msgPane.focused = true
			a.statusBar.notice = "AI: how should I change the draft?"
		} else if a.activeChatJID != "" {
			a.aiRewrite = false
			a.statusBar.mode = modeAI
			a.focus = panelMessages
			a.inputBox.reset()
			a.inputBox.focus()
			a.chatList.focused = false
			a.msgPane.focused = true
			a.statusBar.notice = "AI: describe the reply, Enter to draft"
		}
	case "s":
		if a.activeChatJID != "" {
			a.aiSeq++
			reqID := fmt.Sprintf("ai-%d", a.aiSeq)
			a.statusBar.notice = "summarizing…"
			return a, sendAISummarize(a.client, a.activeChatJID, reqID)
		}
	case "S":
		if a.activeChatJID != "" {
			a.statusBar.mode = modeSchedule
			a.scheduleWhenSet = false
			a.scheduleAt = time.Time{}
			a.focus = panelMessages
			a.inputBox.reset()
			a.inputBox.focus()
			a.chatList.focused = false
			a.msgPane.focused = true
			a.statusBar.notice = "Schedule — when? (e.g. 30m, 2h, 18:00, tomorrow 9am)"
		}
	case "T":
		a.showSchedule = true
		a.scheduleCursor = 0
		return a, sendLoadScheduled(a.client)
	case "/":
		a.statusBar.mode = modeSearch
		a.statusBar.query = ""
		a.chatList.query = ""
		a.chatList.cursor = 0
		a.focus = panelChats
		a.chatList.focused = true
		a.msgPane.focused = false
	case "i":
		a.statusBar.mode = modeInsert
		a.focus = panelMessages
		a.inputBox.focus()
		a.chatList.focused = false
		a.msgPane.focused = true
		return a, sendTyping(a.client, a.activeChatJID, true)
	case "r":
		if a.focus == panelMessages && a.activeChatJID != "" {
			if m, ok := a.msgPane.selectedMessage(); ok {
				rt := m
				a.replyTo = &rt
				a.statusBar.mode = modeInsert
				a.inputBox.focus()
				a.statusBar.notice = "↰ reply to " + replyLabel(m)
				return a, sendTyping(a.client, a.activeChatJID, true)
			}
		}
	case "h":
		a.focus = panelChats
		a.chatList.focused = true
		a.msgPane.focused = false
	case "l":
		a.focus = panelMessages
		a.chatList.focused = false
		a.msgPane.focused = true
	case "j":
		if a.focus == panelChats {
			a.chatList.moveDown()
		} else {
			a.msgPane.selectDown()
		}
	case "k":
		if a.focus == panelChats {
			a.chatList.moveUp()
		} else {
			a.msgPane.selectUp()
		}
	case "enter":
		if a.focus == panelChats {
			jid := a.chatList.selectedJID()
			return a, tea.Batch(sendLoadMessages(a.client, jid), sendOpenChat(a.client, jid))
		}
		if m, ok := a.msgPane.selectedMessage(); ok {
			if m.MediaType != "" {
				a.statusBar.notice = "opening " + m.MediaType + "…"
				return a, sendDownloadMedia(a.client, m.ChatJID, m.ID)
			}
			if url := firstURL(m.Content); url != "" {
				return a, openExternal(url)
			}
		}
	case "y":
		if a.focus == panelMessages {
			if m, ok := a.msgPane.selectedMessage(); ok && m.Content != "" {
				a.statusBar.notice = "copied"
				return a, copyToClipboard(m.Content)
			}
		}
	case "g":
		if a.focus == panelChats {
			a.chatList.top()
		} else {
			a.msgPane.selectTop()
		}
	case "G":
		if a.focus == panelChats {
			a.chatList.bottom()
		} else {
			a.msgPane.selectBottom()
		}
	}
	return a, nil
}

// reconnectCmd waits 2 seconds then tries to re-dial the daemon.
// Returns daemonReconnected on success, reconnectFailed to retry again.
func reconnectCmd() tea.Cmd {
	return func() tea.Msg {
		time.Sleep(2 * time.Second)
		client, err := ipc.Dial()
		if err != nil {
			return reconnectFailed{}
		}
		return daemonReconnected{client: client}
	}
}

// sendLoadMessages sends a loadMessages command to the daemon.
// The response arrives asynchronously via the event channel.
func sendLoadMessages(client *ipc.Client, chatJID string) tea.Cmd {
	if chatJID == "" {
		return nil
	}
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{Type: ipc.CmdLoadMessages, ChatJID: chatJID}); err != nil {
			log.Printf("ui: sendLoadMessages %s: %v", chatJID, err)
		}
		return nil
	}
}

// sendOpenChat tells the daemon the user opened a chat, so it can send read
// receipts and subscribe to the contact's presence.
func sendOpenChat(client *ipc.Client, chatJID string) tea.Cmd {
	if chatJID == "" {
		return nil
	}
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{Type: ipc.CmdOpenChat, ChatJID: chatJID}); err != nil {
			log.Printf("ui: sendOpenChat %s: %v", chatJID, err)
		}
		return nil
	}
}

// sendDownloadMedia asks the daemon to download a message's original media.
// The daemon replies asynchronously with an EvtMediaReady carrying the path.
func sendDownloadMedia(client *ipc.Client, chatJID, msgID string) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{Type: ipc.CmdDownloadMedia, ChatJID: chatJID, MessageID: msgID}); err != nil {
			log.Printf("ui: sendDownloadMedia %s: %v", msgID, err)
		}
		return nil
	}
}

// sendAIGenerateReply asks the daemon to draft a reply for the chat. The draft
// arrives asynchronously as an aiDraftReady event.
func sendAIGenerateReply(client *ipc.Client, chatJID, instruction, reqID string) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{
			Type:        ipc.CmdAIGenerateReply,
			ChatJID:     chatJID,
			Instruction: instruction,
			RequestID:   reqID,
		}); err != nil {
			log.Printf("ui: sendAIGenerateReply: %v", err)
		}
		return nil
	}
}

// recordVoice records microphone audio until ctx is cancelled, then reports the
// WAV path (or error) as a recordingDone message.
func recordVoice(rec gowhisper.Recorder, ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		wav, err := rec.Record(ctx)
		if err != nil {
			return recordingDone{err: err.Error()}
		}
		return recordingDone{wav: wav}
	}
}

// sendTranscribe asks the daemon to transcribe a recorded WAV; the text comes
// back as a transcript event.
func sendTranscribe(client *ipc.Client, wavPath string) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{Type: ipc.CmdTranscribe, Path: wavPath}); err != nil {
			log.Printf("ui: sendTranscribe: %v", err)
		}
		return nil
	}
}

// sendAIAssistant asks the daemon to run the natural-language assistant; the
// proposal comes back as an aiProposal event for the user to confirm.
func sendAIAssistant(client *ipc.Client, instruction, reqID string) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{
			Type:        ipc.CmdAIAssistant,
			Instruction: instruction,
			RequestID:   reqID,
		}); err != nil {
			log.Printf("ui: sendAIAssistant: %v", err)
		}
		return nil
	}
}

// sendAIRewrite asks the daemon to transform a draft; the result comes back as
// an aiDraftReady event, just like a fresh draft.
func sendAIRewrite(client *ipc.Client, draft, transform, reqID string) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{
			Type:        ipc.CmdAIRewrite,
			Text:        draft,
			Instruction: transform,
			RequestID:   reqID,
		}); err != nil {
			log.Printf("ui: sendAIRewrite: %v", err)
		}
		return nil
	}
}

// sendAISummarize asks the daemon to summarize a chat; the summary comes back as
// an aiSummary event.
func sendAISummarize(client *ipc.Client, chatJID, reqID string) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{
			Type:      ipc.CmdAISummarize,
			ChatJID:   chatJID,
			RequestID: reqID,
		}); err != nil {
			log.Printf("ui: sendAISummarize: %v", err)
		}
		return nil
	}
}

// sendScheduleMessage queues a message to be sent at the given time. The daemon
// broadcasts the updated pending list back as a scheduledLoaded event.
func sendScheduleMessage(client *ipc.Client, jid, text string, at time.Time) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{
			Type:   ipc.CmdScheduleMessage,
			JID:    jid,
			Text:   text,
			SendAt: at.Unix(),
		}); err != nil {
			log.Printf("ui: sendScheduleMessage: %v", err)
		}
		return nil
	}
}

// sendLoadScheduled asks the daemon for the current pending scheduled messages.
func sendLoadScheduled(client *ipc.Client) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{Type: ipc.CmdLoadScheduled}); err != nil {
			log.Printf("ui: sendLoadScheduled: %v", err)
		}
		return nil
	}
}

// sendCancelScheduled cancels a pending scheduled message by ID.
func sendCancelScheduled(client *ipc.Client, id string) tea.Cmd {
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{Type: ipc.CmdCancelScheduled, ScheduledID: id}); err != nil {
			log.Printf("ui: sendCancelScheduled: %v", err)
		}
		return nil
	}
}

// refreshReminderStatus rebuilds the status-bar reminder indicator from the
// pending reminders, e.g. "2 waiting: Novia, Jeferson".
func (a *App) refreshReminderStatus() {
	if len(a.reminders) == 0 {
		a.statusBar.reminder = ""
		return
	}
	names := make([]string, 0, len(a.reminders))
	for _, n := range a.reminders {
		names = append(names, stripZWJ(n))
	}
	sort.Strings(names)
	a.statusBar.reminder = fmt.Sprintf("%d waiting: %s", len(names), strings.Join(names, ", "))
}

// refreshPresence sets the status-bar presence indicator for the open chat:
// typing takes priority over online, which takes priority over a last-seen time.
func (a *App) refreshPresence() {
	switch {
	case a.chatTyping:
		a.statusBar.presence = "escribiendo…"
	case a.chatOnline:
		a.statusBar.presence = "en línea"
	case a.chatLastSeen > 0:
		a.statusBar.presence = "últ. vez " + time.Unix(a.chatLastSeen, 0).Format("15:04")
	default:
		a.statusBar.presence = ""
	}
}

// sendTyping tells the daemon to broadcast the user's composing/paused state.
func sendTyping(client *ipc.Client, chatJID string, composing bool) tea.Cmd {
	if chatJID == "" {
		return nil
	}
	state := "paused"
	if composing {
		state = "composing"
	}
	return func() tea.Msg {
		if err := client.SendCommand(ipc.Command{Type: ipc.CmdTyping, ChatJID: chatJID, Text: state}); err != nil {
			log.Printf("ui: sendTyping %s: %v", chatJID, err)
		}
		return nil
	}
}

// desktopNotify asks the terminal to raise a native notification via the OSC 9
// sequence (supported by iTerm2 and Warp). It is best-effort — terminals that
// don't understand it simply ignore the sequence.
func desktopNotify(text string) tea.Cmd {
	return func() tea.Msg {
		os.Stdout.WriteString("\x1b]9;" + text + "\x07")
		return nil
	}
}

// openExternal opens a file path or URL in the OS default application
// (macOS `open`: files in their default app, URLs in the default browser).
func openExternal(target string) tea.Cmd {
	return func() tea.Msg {
		if err := exec.Command("open", target).Start(); err != nil {
			log.Printf("ui: open %s: %v", target, err)
		}
		return nil
	}
}

// copyToClipboard writes text to the macOS clipboard via pbcopy.
func copyToClipboard(text string) tea.Cmd {
	return func() tea.Msg {
		cmd := exec.Command("pbcopy")
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			log.Printf("ui: pbcopy: %v", err)
		}
		return nil
	}
}

// urlRe matches the first http(s) URL in a message; trailing punctuation is
// trimmed by firstURL so a link at the end of a sentence still opens cleanly.
var urlRe = regexp.MustCompile(`https?://[^\s]+`)

// firstURL returns the first link in s, or "" if there is none.
func firstURL(s string) string {
	return strings.TrimRight(urlRe.FindString(s), ".,;:!?)]}'\"")
}

// clockRe matches a "HH:MM" wall-clock time.
var clockRe = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)

// unitRe matches one "<number><unit>" clause of a duration phrase, e.g. "5 min"
// or "2h". Clauses can be chained: "1 hour 30 minutes".
var unitRe = regexp.MustCompile(`(\d+)\s*(seconds?|secs?|s|minutes?|mins?|m|hours?|hrs?|h|days?|d)`)

// parseScheduleTime turns a short human time into an absolute send time relative
// to now. It accepts duration phrases ("30m", "1 hour 30 minutes", "in 5 min"),
// whole days ("2d"), a wall-clock time ("18:00", rolled to tomorrow if already
// past), and "tomorrow" with an optional time (defaults to 09:00).
func parseScheduleTime(s string, now time.Time) (time.Time, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return time.Time{}, fmt.Errorf("enter a time")
	}
	// "in 5 minutes" reads the same as "5 minutes".
	if rest, ok := strings.CutPrefix(s, "in "); ok {
		s = strings.TrimSpace(rest)
	}

	if rest, ok := strings.CutPrefix(s, "tomorrow"); ok {
		clock := strings.TrimSpace(rest)
		h, m := 9, 0
		if clock != "" {
			var err error
			if h, m, err = parseClock(clock); err != nil {
				return time.Time{}, err
			}
		}
		d := now.AddDate(0, 0, 1)
		return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, now.Location()), nil
	}

	if clockRe.MatchString(s) {
		h, m, err := parseClock(s)
		if err != nil {
			return time.Time{}, err
		}
		at := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
		if !at.After(now) {
			at = at.AddDate(0, 0, 1) // already passed today — mean tomorrow
		}
		return at, nil
	}

	if d, ok := parseDurationPhrase(s); ok {
		if d <= 0 {
			return time.Time{}, fmt.Errorf("time must be in the future")
		}
		return now.Add(d), nil
	}

	return time.Time{}, fmt.Errorf("unrecognized time %q", s)
}

// parseDurationPhrase sums the "<number><unit>" clauses in s (e.g. "1h30m",
// "1 hour 30 minutes", "45s"). It returns false unless the whole string is
// clauses, so "soon" or "5 apples" is rejected rather than silently parsed.
func parseDurationPhrase(s string) (time.Duration, bool) {
	matches := unitRe.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return 0, false
	}
	if leftover := strings.TrimSpace(unitRe.ReplaceAllString(s, " ")); leftover != "" {
		return 0, false
	}
	var total time.Duration
	for _, m := range matches {
		n, _ := strconv.Atoi(m[1])
		switch unit := m[2]; {
		case strings.HasPrefix(unit, "s"):
			total += time.Duration(n) * time.Second
		case unit == "m" || strings.HasPrefix(unit, "min"):
			total += time.Duration(n) * time.Minute
		case strings.HasPrefix(unit, "h"):
			total += time.Duration(n) * time.Hour
		case strings.HasPrefix(unit, "d"):
			total += time.Duration(n) * 24 * time.Hour
		}
	}
	return total, true
}

// parseClock parses "HH:MM" into hours and minutes, validating the ranges.
func parseClock(s string) (int, int, error) {
	m := clockRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, 0, fmt.Errorf("use HH:MM")
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	if h > 23 || min > 59 {
		return 0, 0, fmt.Errorf("invalid time")
	}
	return h, min, nil
}

// formatScheduleTime renders a send time compactly: just the clock if it's
// today, otherwise weekday + clock.
func formatScheduleTime(t time.Time) string {
	now := time.Now()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}

// replyLabel builds a short "sender: preview" label for the reply indicator.
func replyLabel(m ipc.Message) string {
	who := stripZWJ(m.SenderName)
	if who == "" {
		who = "message"
	}
	preview := stripZWJ(strings.ReplaceAll(m.Content, "\n", " "))
	if r := []rune(preview); len(r) > 30 {
		preview = string(r[:30]) + "…"
	}
	if preview == "" {
		return who
	}
	return who + ": " + preview
}

func (a *App) upsertChat(chat ipc.Chat) {
	selectedJID := a.chatList.selectedJID()

	found := false
	for i, c := range a.chatList.chats {
		if c.JID == chat.JID {
			// Preserve the existing name if the update doesn't carry one.
			if chat.Name == "" {
				chat.Name = c.Name
			}
			a.chatList.chats[i] = chat
			found = true
			break
		}
	}
	if !found {
		a.chatList.chats = append(a.chatList.chats, chat)
	}

	sort.Slice(a.chatList.chats, func(i, j int) bool {
		return a.chatList.chats[i].LastMessageAt.After(a.chatList.chats[j].LastMessageAt)
	})

	// Restore cursor to the same chat after re-sort.
	for i, c := range a.chatList.chats {
		if c.JID == selectedJID {
			a.chatList.cursor = i
			return
		}
	}
}

func (a *App) layout() {
	statusH := 1
	inputH := 5
	contentH := a.height - statusH - inputH

	chatW := 28
	msgW := a.width - chatW

	a.chatList.width = chatW
	a.chatList.height = contentH
	a.msgPane.width = msgW
	a.msgPane.height = contentH
	a.inputBox.resize(a.width)
	a.statusBar.width = a.width
}

// scheduleOverlay renders the pending scheduled messages with the current
// selection highlighted.
func (a App) scheduleOverlay() string {
	header := styleMuted.Render("Scheduled messages — [j/k] move   [d] cancel   [esc] close")
	if len(a.scheduled) == 0 {
		return header + "\n\n" + styleMuted.Render("Nothing scheduled. Open a chat and press S to schedule a message.")
	}
	var b strings.Builder
	b.WriteString(header + "\n\n")
	for i, sm := range a.scheduled {
		name := stripZWJ(sm.ChatName)
		if name == "" {
			name = sm.ChatJID
		}
		preview := stripZWJ(strings.ReplaceAll(sm.Text, "\n", " "))
		if r := []rune(preview); len(r) > 48 {
			preview = string(r[:48]) + "…"
		}
		line := fmt.Sprintf("%s  %s — %s", formatScheduleTime(sm.SendAt), name, preview)
		if i == a.scheduleCursor {
			b.WriteString(styleModeSearch.Render("▸ "+line) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}
	return b.String()
}

func (a App) View() string {
	if a.qrCode != "" {
		var b strings.Builder
		qrterminal.GenerateHalfBlock(a.qrCode, qrterminal.L, &b)
		return "Open WhatsApp on your phone → Settings → Linked Devices → Link a Device\n\n" + b.String()
	}
	content := lipgloss.JoinHorizontal(
		lipgloss.Top,
		a.chatList.view(),
		a.msgPane.view(),
	)
	// Overlays replace the chat/message panes while they're up.
	contentH := a.height - 6 // status(1) + input(5)
	if contentH < 3 {
		contentH = 3
	}
	overlay := func(body string) string {
		return stylePanelFocused.Width(a.width-2).Height(contentH-2).Padding(0, 1).Render(body)
	}
	switch {
	case a.pendingPropose != nil:
		p := a.pendingPropose
		title := "Send to " + p.contactName + "?"
		hint := "[y] send   [e] edit   [n] cancel"
		if !p.sendAt.IsZero() {
			title = "Schedule for " + p.contactName + " at " + formatScheduleTime(p.sendAt) + "?"
			hint = "[y] schedule   [e] edit   [n] cancel"
		}
		content = overlay(title + "\n\n" + p.text + "\n\n" + styleMuted.Render(hint))
	case a.aiSummary != "":
		content = overlay(styleMuted.Render("Summary — press any key to close") + "\n\n" + a.aiSummary)
	case a.showSchedule:
		content = overlay(a.scheduleOverlay())
	}
	return lipgloss.JoinVertical(
		lipgloss.Left,
		content,
		a.inputBox.view(),
		a.statusBar.view(),
	)
}
