package ui

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	gowhisper "github.com/diegosalasmartinez/go-whisper"

	"github.com/diegosalas/whatui/internal/ipc"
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

// proposal is a message the assistant wants to send, awaiting confirmation.
type proposal struct {
	chatJID     string
	contactName string
	text        string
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
			return aiProposalReceived{chatJID: evt.ChatJID, text: evt.Text, err: evt.Error}
		case ipc.EvtTranscript:
			return transcriptReceived{text: evt.Text, err: evt.Error}
		default:
			log.Printf("ui: unhandled event type %q", evt.Type)
			return unknownEvent{}
		}
	}
}

// Root Bubble Tea model.
type App struct {
	client         *ipc.Client
	chatList       chatList
	msgPane        messagePane
	inputBox       inputBox
	statusBar      statusBar
	focus          panel
	activeChatJID  string       // JID of the chat currently loaded in the messages pane
	replyTo        *ipc.Message // message being replied to while composing, if any
	aiSeq          int          // counter for AI draft request IDs
	aiRewrite      bool         // true while the AI instruction targets an existing draft
	pendingDraft   string       // the draft being rewritten (restored on cancel)
	aiSummary      string       // non-empty shows the conversation-summary overlay
	pendingPropose *proposal    // non-nil shows the assistant confirmation overlay
	recorder       gowhisper.Recorder
	recording      bool
	recordCancel   context.CancelFunc // cancels the in-progress recording
	recordDiscard  bool               // set when the user cancels instead of stopping
	qrCode         string             // non-empty while waiting for QR scan
	width          int
	height         int
}

func NewApp(client *ipc.Client) App {
	return App{
		client:   client,
		chatList: chatList{focused: true, unread: make(map[string]bool)},
		msgPane:  messagePane{},
		inputBox: newInputBox(),
		statusBar: statusBar{
			mode:      modeNormal,
			connected: true,
		},
		focus:    panelChats,
		recorder: gowhisper.NewFFmpegRecorder(),
	}
}

func (a App) Init() tea.Cmd {
	return tea.Batch(
		waitForEvent(a.client.Events()),
		func() tea.Msg {
			_ = a.client.SendCommand(ipc.Command{Type: ipc.CmdLoadChats})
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
			a.pendingPropose = &proposal{
				chatJID:     msg.chatJID,
				contactName: a.chatList.nameFor(msg.chatJID),
				text:        msg.text,
			}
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
		return a, sendLoadMessages(a.client, jid)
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
			jid, text, name := p.chatJID, p.text, p.contactName
			a.pendingPropose = nil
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
			a.statusBar.notice = "editing — Enter to send to " + p.contactName
			return a, sendLoadMessages(a.client, p.chatJID)
		case "n", "esc":
			a.pendingPropose = nil
			a.statusBar.notice = "cancelled"
			return a, nil
		}
		return a, nil // ignore other keys while the proposal is up
	}
	if a.statusBar.mode == modeSearch {
		return a.handleSearchKey(msg)
	}
	if a.statusBar.mode == modeInsert {
		switch msg.String() {
		case "esc":
			a.statusBar.mode = modeNormal
			a.inputBox.blur()
			a.replyTo = nil
			a.statusBar.notice = ""
			return a, nil
		case "enter":
			text := a.inputBox.value()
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
			return a, nil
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
	case "r":
		if a.focus == panelMessages && a.activeChatJID != "" {
			if m, ok := a.msgPane.selectedMessage(); ok {
				rt := m
				a.replyTo = &rt
				a.statusBar.mode = modeInsert
				a.inputBox.focus()
				a.statusBar.notice = "↰ reply to " + replyLabel(m)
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
			return a, sendLoadMessages(a.client, a.chatList.selectedJID())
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
		content = overlay("Send to " + p.contactName + "?\n\n" + p.text + "\n\n" +
			styleMuted.Render("[y] send   [e] edit   [n] cancel"))
	case a.aiSummary != "":
		content = overlay(styleMuted.Render("Summary — press any key to close") + "\n\n" + a.aiSummary)
	}
	return lipgloss.JoinVertical(
		lipgloss.Left,
		content,
		a.inputBox.view(),
		a.statusBar.view(),
	)
}
