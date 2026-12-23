package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	gowhisper "github.com/diegosalasmartinez/go-whisper"
	"github.com/google/uuid"

	"github.com/diegosalasmartinez/whatui/internal/ai"
	"github.com/diegosalasmartinez/whatui/internal/config"
	"github.com/diegosalasmartinez/whatui/internal/notify"
	"github.com/diegosalasmartinez/whatui/internal/whatsapp"
)

// Server bridges whatsapp.Client events to connected TUI clients over a Unix socket.
type Server struct {
	wac         *whatsapp.Client
	notifier    *notify.Notifier
	autoReplies []config.AutoReplyRule
	ai          *ai.Service           // nil when AI features are disabled (no API key)
	transcriber gowhisper.Transcriber // nil when voice input is disabled (no model)
	presence    config.PresenceConfig
	mu          sync.Mutex
	clients     map[*serverConn]struct{}
	pendingQR   string // non-empty while waiting for the user to scan the QR code
}

type serverConn struct {
	conn   net.Conn
	sendCh chan Event
}

func NewServer(wac *whatsapp.Client, notifier *notify.Notifier, autoReplies []config.AutoReplyRule, aiService *ai.Service, transcriber gowhisper.Transcriber, presence config.PresenceConfig) *Server {
	s := &Server{
		wac:         wac,
		notifier:    notifier,
		autoReplies: autoReplies,
		ai:          aiService,
		transcriber: transcriber,
		presence:    presence,
		clients:     make(map[*serverConn]struct{}),
	}
	// Surface reply reminders to connected TUIs, on top of the macOS banner.
	notifier.OnRemind = func(chatJID, name string) {
		s.broadcast(Event{Type: EvtReminder, ChatJID: chatJID, Text: name})
	}
	return s
}

// Listen binds the Unix socket and blocks until ctx is cancelled.
func (s *Server) Listen(ctx context.Context) error {
	os.Remove(SocketPath)
	ln, err := net.Listen("unix", SocketPath)
	if err != nil {
		return err
	}
	defer ln.Close()
	defer os.Remove(SocketPath)

	go s.pumpEvents(ctx)
	go s.runScheduler(ctx)

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
				log.Printf("ipc: accept error: %v", err)
				return err
			}
		}
		sc := &serverConn{conn: conn, sendCh: make(chan Event, 64)}
		s.addClient(sc)
		go s.handleConn(sc)
	}
}

// pumpEvents reads from the whatsapp event channel and broadcasts to all TUI clients.
func (s *Server) pumpEvents(ctx context.Context) {
	ch := s.wac.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case raw, ok := <-ch:
			if !ok {
				return
			}
			evt := convertEvent(raw)
			if evt == nil {
				continue
			}
			s.broadcast(*evt)
			// Keep pendingQR in sync so late-connecting TUI clients get the code.
			s.mu.Lock()
			switch evt.Type {
			case EvtQRCode:
				s.pendingQR = evt.QRCode
			case EvtChatsLoaded, EvtMessage:
				s.pendingQR = ""
			}
			s.mu.Unlock()
			if evt.Type == EvtMessage && evt.Message != nil {
				if evt.Message.IsFromMe {
					s.notifier.OnOutgoing(evt.Message.ChatJID)
				} else {
					s.notifier.OnIncoming(evt.Message.ChatJID, evt.Message.SenderName)
					s.checkAutoReply(evt.Message)
				}
			}
		}
	}
}

// checkAutoReply fires the first matching auto-reply rule for an incoming message.
func (s *Server) checkAutoReply(msg *Message) {
	senderLower := strings.ToLower(msg.SenderName)
	contentLower := strings.ToLower(msg.Content)
	for _, rule := range s.autoReplies {
		if !strings.Contains(senderLower, strings.ToLower(rule.Contact)) {
			continue
		}
		for _, trigger := range rule.Triggers {
			if strings.Contains(contentLower, strings.ToLower(trigger)) {
				log.Printf("[auto-reply] matched rule contact=%q trigger=%q jid=%s", rule.Contact, trigger, msg.ChatJID)
				go func(jid, response string) {
					sent, err := s.wac.Send(context.Background(), jid, response)
					if err != nil {
						log.Printf("[auto-reply] send failed: %v", err)
						return
					}
					s.wac.MarkSent(sent.ID)
					s.notifier.OnOutgoing(jid)
					if err := s.wac.SaveSentMessage(context.Background(), sent); err != nil {
						log.Printf("[auto-reply] save failed: %v", err)
					}
				}(msg.ChatJID, rule.Response)
				return // only fire one rule per message
			}
		}
	}
}

// deliver sends a message (a reply when quotedID is set), records it, and stops
// any reply reminder for the chat. It returns the events describing the send but
// does not dispatch them — the caller decides whether to unicast or broadcast.
func (s *Server) deliver(ctx context.Context, jid, text, quotedID string) (Message, Chat, error) {
	var msg whatsapp.Message
	var err error
	if quotedID != "" {
		msg, err = s.wac.SendReply(ctx, jid, text, quotedID)
	} else {
		msg, err = s.wac.Send(ctx, jid, text)
	}
	if err != nil {
		return Message{}, Chat{}, err
	}
	s.wac.MarkSent(msg.ID)
	s.notifier.OnOutgoing(msg.ChatJID)
	if err := s.wac.SaveSentMessage(ctx, msg); err != nil {
		log.Printf("ipc: save sent message: %v", err)
	}
	m := convertMessage(msg)
	chat := Chat{JID: msg.ChatJID, LastMessage: msg.Content, LastMessageAt: msg.Timestamp}
	return m, chat, nil
}

// maxScheduleAttempts caps retries for a scheduled message whose send keeps
// failing (e.g. the account is offline), so a permanent failure can't loop.
const maxScheduleAttempts = 5

// runScheduler sends due messages on a fixed cadence. It catches up on anything
// already past-due at startup, so a message queued while the daemon was down
// goes out as soon as it comes back.
func (s *Server) runScheduler(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	s.fireDue(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.fireDue(ctx)
		}
	}
}

func (s *Server) fireDue(ctx context.Context) {
	due, err := s.wac.DueScheduled(ctx, time.Now())
	if err != nil {
		log.Printf("scheduler: list due: %v", err)
		return
	}
	changed := false
	for _, sm := range due {
		m, chat, err := s.deliver(ctx, sm.ChatJID, sm.Text, "")
		if err != nil {
			if sm.Attempts+1 >= maxScheduleAttempts {
				log.Printf("scheduler: dropping %s after %d failed attempts: %v", sm.ID, sm.Attempts+1, err)
				_ = s.wac.DeleteScheduled(ctx, sm.ID)
				changed = true
			} else {
				log.Printf("scheduler: send %s to %s failed (attempt %d): %v", sm.ID, sm.ChatJID, sm.Attempts+1, err)
				_ = s.wac.IncrementScheduledAttempt(ctx, sm.ID)
			}
			continue
		}
		_ = s.wac.DeleteScheduled(ctx, sm.ID)
		changed = true
		log.Printf("scheduler: sent %s to %s", sm.ID, sm.ChatJID)
		s.broadcast(Event{Type: EvtMessage, Message: &m})
		s.broadcast(Event{Type: EvtChatUpdated, Chat: &chat})
	}
	if changed {
		s.broadcastScheduled(ctx)
	}
}

// broadcastScheduled pushes the current pending list to every connected client
// so all TUIs stay in sync after a schedule, cancel, or send.
func (s *Server) broadcastScheduled(ctx context.Context) {
	list, err := s.wac.ListScheduled(ctx)
	if err != nil {
		log.Printf("scheduler: list scheduled: %v", err)
		return
	}
	s.broadcast(Event{Type: EvtScheduledLoaded, Scheduled: convertScheduledList(list)})
}

func (s *Server) broadcast(evt Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.clients {
		select {
		case c.sendCh <- evt:
		default:
			log.Printf("ipc: client buffer full, dropping event")
		}
	}
}

func (s *Server) handleConn(sc *serverConn) {
	defer s.removeClient(sc)
	defer close(sc.sendCh)

	// If pairing is in progress, send the current QR code immediately so the
	// TUI doesn't miss it due to connecting after the first broadcast.
	s.mu.Lock()
	qr := s.pendingQR
	s.mu.Unlock()
	if qr != "" {
		select {
		case sc.sendCh <- Event{Type: EvtQRCode, QRCode: qr}:
		default:
		}
	}

	// Writer goroutine: encodes events from sendCh to the connection.
	go func() {
		enc := json.NewEncoder(sc.conn)
		for evt := range sc.sendCh {
			if err := enc.Encode(evt); err != nil {
				return
			}
		}
	}()

	// Reader: decodes commands from the TUI.
	scanner := bufio.NewScanner(sc.conn)
	for scanner.Scan() {
		var cmd Command
		if err := json.Unmarshal(scanner.Bytes(), &cmd); err != nil {
			log.Printf("ipc: bad command: %v", err)
			continue
		}
		s.dispatch(cmd, sc)
	}
}

func (s *Server) dispatch(cmd Command, sc *serverConn) {
	ctx := context.Background()
	switch cmd.Type {
	case CmdLoadChats:
		go func() {
			chats, err := s.wac.LoadChatsSync(ctx)
			if err != nil {
				log.Printf("ipc: loadChats: %v", err)
				return
			}
			ipcChats := make([]Chat, len(chats))
			for i, c := range chats {
				ipcChats[i] = convertChat(c)
			}
			select {
			case sc.sendCh <- Event{Type: EvtChatsLoaded, Chats: ipcChats}:
			default:
			}
		}()

	case CmdLoadMessages:
		go func() {
			msgs, err := s.wac.LoadMessages(ctx, cmd.ChatJID)
			if err != nil {
				log.Printf("ipc: loadMessages %s: %v", cmd.ChatJID, err)
				return
			}
			rxns, err := s.wac.LoadReactionsForChat(ctx, cmd.ChatJID)
			if err != nil {
				log.Printf("ipc: loadReactions %s: %v", cmd.ChatJID, err)
			}
			ipcMsgs := make([]Message, len(msgs))
			for i, m := range msgs {
				ipcMsgs[i] = convertMessage(m)
				if rxns != nil {
					ipcMsgs[i].Reactions = rxns[m.ID]
				}
			}
			select {
			case sc.sendCh <- Event{Type: EvtMessagesLoaded, ChatJID: cmd.ChatJID, Messages: ipcMsgs}:
			default:
			}
		}()

	case CmdSend:
		go func() {
			m, chat, err := s.deliver(ctx, cmd.JID, cmd.Text, cmd.QuotedID)
			if err != nil {
				log.Printf("ipc: send to %s: %v", cmd.JID, err)
				return
			}
			select {
			case sc.sendCh <- Event{Type: EvtMessage, Message: &m}:
			default:
			}
			select {
			case sc.sendCh <- Event{Type: EvtChatUpdated, Chat: &chat}:
			default:
			}
		}()

	case CmdScheduleMessage:
		go func() {
			sm := whatsapp.ScheduledMessage{
				ID:      uuid.NewString(),
				ChatJID: cmd.JID,
				Text:    cmd.Text,
				SendAt:  time.Unix(cmd.SendAt, 0),
			}
			if err := s.wac.SaveScheduled(ctx, sm); err != nil {
				log.Printf("ipc: schedule message to %s: %v", sm.ChatJID, err)
				return
			}
			log.Printf("scheduled message %s to %s for %s", sm.ID, sm.ChatJID, sm.SendAt.Format(time.RFC3339))
			s.broadcastScheduled(ctx)
		}()

	case CmdLoadScheduled:
		go func() {
			list, err := s.wac.ListScheduled(ctx)
			if err != nil {
				log.Printf("ipc: load scheduled: %v", err)
				return
			}
			select {
			case sc.sendCh <- Event{Type: EvtScheduledLoaded, Scheduled: convertScheduledList(list)}:
			default:
			}
		}()

	case CmdCancelScheduled:
		go func() {
			if err := s.wac.DeleteScheduled(ctx, cmd.ScheduledID); err != nil {
				log.Printf("ipc: cancel scheduled %s: %v", cmd.ScheduledID, err)
				return
			}
			s.broadcastScheduled(ctx)
		}()

	case CmdOpenChat:
		go func() {
			if s.presence.SendReadReceipts {
				if err := s.wac.MarkChatRead(ctx, cmd.ChatJID); err != nil {
					log.Printf("ipc: mark read %s: %v", cmd.ChatJID, err)
				}
			}
			// Typing/online is a direct-chat concept; groups don't expose it.
			if s.presence.SharePresence && !strings.HasSuffix(cmd.ChatJID, "@g.us") {
				if err := s.wac.SubscribePresence(ctx, cmd.ChatJID); err != nil {
					log.Printf("ipc: subscribe presence %s: %v", cmd.ChatJID, err)
				}
			}
		}()

	case CmdTyping:
		if s.presence.SharePresence {
			go func() {
				if err := s.wac.SendTyping(ctx, cmd.ChatJID, cmd.Text == "composing"); err != nil {
					log.Printf("ipc: send typing %s: %v", cmd.ChatJID, err)
				}
			}()
		}

	case CmdDownloadMedia:
		go func() {
			evt := Event{Type: EvtMediaReady, MessageID: cmd.MessageID}
			path, err := s.wac.DownloadMediaToFile(ctx, cmd.ChatJID, cmd.MessageID)
			if err != nil {
				log.Printf("ipc: downloadMedia %s: %v", cmd.MessageID, err)
				evt.Error = err.Error()
			} else {
				evt.Path = path
			}
			select {
			case sc.sendCh <- evt:
			default:
			}
		}()

	case CmdAIGenerateReply:
		go s.generateAIDraft(ctx, cmd, sc)

	case CmdAIRewrite:
		go s.rewriteAIDraft(ctx, cmd, sc)

	case CmdAISummarize:
		go s.summarizeAI(ctx, cmd, sc)

	case CmdAIAssistant:
		go s.runAIAssistant(ctx, cmd, sc)

	case CmdTranscribe:
		go s.transcribe(ctx, cmd, sc)
	}
}

// transcribe converts the recorded WAV (captured by the TUI) into text and
// returns it as a transcript event. It removes the temp file when done.
func (s *Server) transcribe(ctx context.Context, cmd Command, sc *serverConn) {
	evt := Event{Type: EvtTranscript}
	send := func() {
		select {
		case sc.sendCh <- evt:
		default:
		}
	}
	if cmd.Path != "" {
		defer os.Remove(cmd.Path)
	}
	if s.transcriber == nil {
		evt.Error = "voice is not configured — set [voice] model in config.toml"
		send()
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	text, err := s.transcriber.Transcribe(reqCtx, cmd.Path)
	if err != nil {
		log.Printf("[voice] transcribe: %v", err)
		evt.Error = "transcription failed"
		send()
		return
	}
	log.Printf("[voice] transcribed %d chars", len(text))
	evt.Text = text
	send()
}

// wacTools implements ai.Tools with read-only access to the local store.
type wacTools struct{ wac *whatsapp.Client }

func (t wacTools) SearchChats(ctx context.Context, query string) ([]ai.ChatMatch, error) {
	chats, err := t.wac.LoadChatsSync(ctx)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	var out []ai.ChatMatch
	for _, c := range chats {
		if !strings.Contains(strings.ToLower(c.Name), q) {
			continue
		}
		kind := "direct"
		if strings.HasSuffix(c.JID, "@g.us") {
			kind = "group"
		}
		out = append(out, ai.ChatMatch{JID: c.JID, Name: c.Name, Kind: kind})
		if len(out) >= 10 {
			break
		}
	}
	return out, nil
}

func (t wacTools) RecentMessages(ctx context.Context, chatJID string, limit int) ([]ai.ConversationMessage, error) {
	msgs, err := t.wac.LoadMessages(ctx, chatJID)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	out := make([]ai.ConversationMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, ai.ConversationMessage{Sender: m.SenderName, Text: m.Content, FromMe: m.IsFromMe})
	}
	return out, nil
}

// runAIAssistant runs the natural-language assistant (tool loop) and returns a
// proposed message for the user to confirm. It does not send anything.
func (s *Server) runAIAssistant(ctx context.Context, cmd Command, sc *serverConn) {
	evt := Event{Type: EvtAIProposal, RequestID: cmd.RequestID}
	send := func() {
		select {
		case sc.sendCh <- evt:
		default:
		}
	}
	if s.ai == nil {
		evt.Error = "AI is not configured — set ANTHROPIC_API_KEY"
		send()
		return
	}
	// The tool loop makes several round-trips, so allow more time than a draft.
	reqCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	prop, err := s.ai.RunAssistant(reqCtx, cmd.Instruction, wacTools{wac: s.wac})
	if err != nil {
		log.Printf("[ai] assistant req=%s: %v", cmd.RequestID, err)
		evt.Error = err.Error()
		send()
		return
	}
	evt.ChatJID = prop.ChatJID
	evt.Text = prop.Text
	if prop.DelayMinutes > 0 {
		evt.SendAt = time.Now().Add(time.Duration(prop.DelayMinutes) * time.Minute).Unix()
		log.Printf("[ai] assistant req=%s proposed to %s (scheduled +%dm)", cmd.RequestID, prop.ChatJID, prop.DelayMinutes)
	} else {
		log.Printf("[ai] assistant req=%s proposed to %s", cmd.RequestID, prop.ChatJID)
	}
	send()
}

// rewriteAIDraft transforms the draft carried in cmd.Text (per cmd.Instruction)
// and returns it as an aiDraftReady event — same path as a fresh draft.
func (s *Server) rewriteAIDraft(ctx context.Context, cmd Command, sc *serverConn) {
	evt := Event{Type: EvtAIDraftReady, RequestID: cmd.RequestID}
	send := func() {
		select {
		case sc.sendCh <- evt:
		default:
		}
	}
	if s.ai == nil {
		evt.Error = "AI is not configured — set ANTHROPIC_API_KEY"
		send()
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	resp, err := s.ai.RewriteDraft(reqCtx, ai.RewriteRequest{
		RequestID: cmd.RequestID,
		Draft:     cmd.Text,
		Transform: cmd.Instruction,
	})
	if err != nil {
		log.Printf("[ai] rewrite req=%s failed: %v", cmd.RequestID, err)
		evt.Error = "AI request failed"
		send()
		return
	}
	log.Printf("[ai] rewrite req=%s model=%s in=%d out=%d latency=%s",
		cmd.RequestID, resp.Model, resp.InputTokens, resp.OutputTokens, resp.Latency)
	evt.Text = resp.Text
	send()
}

// summarizeAI summarizes the chat's recent messages into an aiSummary event.
func (s *Server) summarizeAI(ctx context.Context, cmd Command, sc *serverConn) {
	evt := Event{Type: EvtAISummary, RequestID: cmd.RequestID}
	send := func() {
		select {
		case sc.sendCh <- evt:
		default:
		}
	}
	if s.ai == nil {
		evt.Error = "AI is not configured — set ANTHROPIC_API_KEY"
		send()
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	msgs, err := s.wac.LoadMessages(reqCtx, cmd.ChatJID)
	if err != nil {
		log.Printf("ipc: ai summarize loadMessages %s: %v", cmd.ChatJID, err)
		evt.Error = "could not load the conversation"
		send()
		return
	}
	const summaryMessages = 50
	if len(msgs) > summaryMessages {
		msgs = msgs[len(msgs)-summaryMessages:]
	}
	conv := make([]ai.ConversationMessage, 0, len(msgs))
	for _, m := range msgs {
		conv = append(conv, ai.ConversationMessage{Sender: m.SenderName, Text: m.Content, FromMe: m.IsFromMe})
	}

	resp, err := s.ai.Summarize(reqCtx, ai.SummarizeRequest{
		RequestID:   cmd.RequestID,
		ContactName: s.chatName(reqCtx, cmd.ChatJID),
		Messages:    conv,
	})
	if err != nil {
		log.Printf("[ai] summarize req=%s failed: %v", cmd.RequestID, err)
		evt.Error = "AI request failed"
		send()
		return
	}
	log.Printf("[ai] summarize req=%s model=%s in=%d out=%d latency=%s",
		cmd.RequestID, resp.Model, resp.InputTokens, resp.OutputTokens, resp.Latency)
	evt.Text = resp.Text
	send()
}

// generateAIDraft builds recent-conversation context for the chat and asks the
// AI service for a draft reply, sending an aiDraftReady event back to the
// requesting client. It never sends a message — the user does that after editing.
func (s *Server) generateAIDraft(ctx context.Context, cmd Command, sc *serverConn) {
	evt := Event{Type: EvtAIDraftReady, RequestID: cmd.RequestID}
	send := func() {
		select {
		case sc.sendCh <- evt:
		default:
		}
	}

	if s.ai == nil {
		evt.Error = "AI is not configured — set ANTHROPIC_API_KEY"
		send()
		return
	}

	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	msgs, err := s.wac.LoadMessages(reqCtx, cmd.ChatJID)
	if err != nil {
		log.Printf("ipc: ai loadMessages %s: %v", cmd.ChatJID, err)
		evt.Error = "could not load the conversation"
		send()
		return
	}
	const contextMessages = 12
	if len(msgs) > contextMessages {
		msgs = msgs[len(msgs)-contextMessages:]
	}
	conv := make([]ai.ConversationMessage, 0, len(msgs))
	for _, m := range msgs {
		conv = append(conv, ai.ConversationMessage{Sender: m.SenderName, Text: m.Content, FromMe: m.IsFromMe})
	}

	resp, err := s.ai.GenerateReply(reqCtx, ai.GenerateReplyRequest{
		RequestID:   cmd.RequestID,
		ContactName: s.chatName(reqCtx, cmd.ChatJID),
		Instruction: cmd.Instruction,
		Messages:    conv,
	})
	if err != nil {
		log.Printf("[ai] draft req=%s failed: %v", cmd.RequestID, err)
		evt.Error = "AI request failed"
		send()
		return
	}
	log.Printf("[ai] draft req=%s model=%s in=%d out=%d latency=%s",
		cmd.RequestID, resp.Model, resp.InputTokens, resp.OutputTokens, resp.Latency)
	evt.Text = resp.Text
	send()
}

// chatName returns the display name for a chat JID, or "" if not found.
func (s *Server) chatName(ctx context.Context, jid string) string {
	chats, err := s.wac.LoadChatsSync(ctx)
	if err != nil {
		return ""
	}
	for _, c := range chats {
		if c.JID == jid {
			return c.Name
		}
	}
	return ""
}

func (s *Server) addClient(sc *serverConn) {
	s.mu.Lock()
	s.clients[sc] = struct{}{}
	s.mu.Unlock()
}

func (s *Server) removeClient(sc *serverConn) {
	s.mu.Lock()
	delete(s.clients, sc)
	s.mu.Unlock()
}

func convertChat(c whatsapp.Chat) Chat {
	return Chat{
		JID:           c.JID,
		Name:          c.Name,
		LastMessage:   c.LastMessage,
		LastMessageAt: c.LastMessageAt,
		UnreadCount:   c.UnreadCount,
	}
}

func convertMessage(m whatsapp.Message) Message {
	return Message{
		ID:            m.ID,
		ChatJID:       m.ChatJID,
		Sender:        m.Sender,
		SenderName:    m.SenderName,
		Content:       m.Content,
		Timestamp:     m.Timestamp,
		IsFromMe:      m.IsFromMe,
		QuotedID:      m.QuotedID,
		QuotedContent: m.QuotedContent,
		QuotedSender:  m.QuotedSender,
		Reactions:     m.Reactions,
		MediaType:     m.MediaType,
		Status:        m.Status,
	}
}

func convertScheduled(sm whatsapp.ScheduledMessage) ScheduledMessage {
	return ScheduledMessage{
		ID:       sm.ID,
		ChatJID:  sm.ChatJID,
		ChatName: sm.ChatName,
		Text:     sm.Text,
		SendAt:   sm.SendAt,
	}
}

func convertScheduledList(in []whatsapp.ScheduledMessage) []ScheduledMessage {
	out := make([]ScheduledMessage, len(in))
	for i, sm := range in {
		out[i] = convertScheduled(sm)
	}
	return out
}

// convertEvent maps whatsapp.Event to ipc.Event.
func convertEvent(raw whatsapp.Event) *Event {
	switch e := raw.(type) {
	case whatsapp.MessageEvent:
		m := convertMessage(e.Message)
		return &Event{Type: EvtMessage, Message: &m}
	case whatsapp.ChatUpdatedEvent:
		c := convertChat(e.Chat)
		return &Event{Type: EvtChatUpdated, Chat: &c}
	case whatsapp.ChatsLoadedEvent:
		ipcChats := make([]Chat, len(e.Chats))
		for i, c := range e.Chats {
			ipcChats[i] = convertChat(c)
		}
		return &Event{Type: EvtChatsLoaded, Chats: ipcChats}
	case whatsapp.ReactionEvent:
		return &Event{Type: EvtReaction, ChatJID: e.ChatJID, MessageID: e.MessageID, Reactions: e.Reactions}
	case whatsapp.ReceiptEvent:
		return &Event{Type: EvtReceipt, ChatJID: e.ChatJID, MessageIDs: e.MessageIDs, Status: e.Status}
	case whatsapp.TypingEvent:
		return &Event{Type: EvtTyping, ChatJID: e.ChatJID, Typing: e.Typing}
	case whatsapp.PresenceEvent:
		var lastSeen int64
		if !e.LastSeen.IsZero() {
			lastSeen = e.LastSeen.Unix()
		}
		return &Event{Type: EvtPresence, ChatJID: e.ChatJID, Online: e.Online, LastSeen: lastSeen}
	case whatsapp.QRCodeEvent:
		return &Event{Type: EvtQRCode, QRCode: e.Code}
	default:
		return nil
	}
}
