package whatsapp

import (
	"context"
	"log"
	"sort"
	"time"

	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Event is the sum type of everything the UI cares about.
type Event interface{ isEvent() }

// MessageEvent wraps an incoming message.
type MessageEvent struct {
	Message Message
}

func (MessageEvent) isEvent() {}

// ChatsLoadedEvent is fired when the recent chat list is ready.
type ChatsLoadedEvent struct {
	Chats []Chat
}

func (ChatsLoadedEvent) isEvent() {}

// ChatUpdatedEvent is fired when a new message updates a chat's metadata.
type ChatUpdatedEvent struct {
	Chat Chat
}

func (ChatUpdatedEvent) isEvent() {}

// ReactionEvent is fired when a reaction is added or removed from a message.
type ReactionEvent struct {
	ChatJID   string
	MessageID string
	Reactions map[string]int // full current emoji → count for the target message
}

func (ReactionEvent) isEvent() {}

// QRCodeEvent is fired when the daemon needs the user to scan a QR code to pair.
type QRCodeEvent struct{ Code string }

func (QRCodeEvent) isEvent() {}

// ReceiptEvent reports that the user's own sent messages advanced to a delivery
// status (delivered or read) — the blue-tick update.
type ReceiptEvent struct {
	ChatJID    string
	MessageIDs []string
	Status     int
}

func (ReceiptEvent) isEvent() {}

// TypingEvent reports whether a contact is currently composing in a chat.
type TypingEvent struct {
	ChatJID string
	Typing  bool
}

func (TypingEvent) isEvent() {}

// PresenceEvent reports a contact's online state and last-seen time.
type PresenceEvent struct {
	ChatJID  string
	Online   bool
	LastSeen time.Time
}

func (PresenceEvent) isEvent() {}

// msgType returns a short string describing the kind of WhatsApp message,
// used for logging when a message has no displayable text.
func msgType(v *events.Message) string {
	m := v.Message
	if m == nil {
		return "nil"
	}
	switch {
	case m.GetConversation() != "":
		return "text"
	case m.GetExtendedTextMessage() != nil:
		return "extended_text"
	case m.GetImageMessage() != nil:
		return "image"
	case m.GetVideoMessage() != nil:
		return "video"
	case m.GetAudioMessage() != nil:
		return "audio"
	case m.GetStickerMessage() != nil:
		return "sticker"
	case m.GetDocumentMessage() != nil:
		return "document"
	case m.GetReactionMessage() != nil:
		return "reaction"
	case m.GetContactMessage() != nil:
		return "contact"
	case m.GetLocationMessage() != nil:
		return "location"
	case m.GetProtocolMessage() != nil:
		return "protocol"
	default:
		return "unknown"
	}
}

// handleEvent is registered with whatsmeow and pipes relevant events into
// the channel. Keep this non-blocking — drop if the channel is full.
func (c *Client) handleEvent(raw interface{}) {
	switch v := raw.(type) {
	case *events.Message:
		rawJID := v.Info.Chat.String()

		if v.SourceWebMsg != nil {
			log.Printf("[msg] skip jid=%s id=%s reason=history_sync", rawJID, v.Info.ID)
			return
		}

		// Skip status broadcasts (stories), broadcast lists, and newsletters.
		// These must be caught here — not just in SaveMessage — so we never fire
		// ChatUpdatedEvent for them, which would create ghost chats in the TUI.
		if v.Info.Chat.Server == types.BroadcastServer || v.Info.Chat.Server == types.NewsletterServer {
			log.Printf("[msg] skip jid=%s id=%s reason=broadcast_or_newsletter", rawJID, v.Info.ID)
			return
		}

		if rxn := v.Message.GetReactionMessage(); rxn != nil {
			targetID := rxn.GetKey().GetID()
			emoji := rxn.GetText()
			sender := v.Info.Sender.String()
			chatJID := c.normalizeJID(context.Background(), v.Info.Chat).String()
			log.Printf("[reaction] jid=%s target=%s from=%s emoji=%q", chatJID, targetID, sender, emoji)
			if err := c.store.SaveReaction(context.Background(), targetID, chatJID, sender, emoji); err != nil {
				log.Printf("save reaction: %v", err)
				return
			}
			all, err := c.store.LoadReactionsForChat(context.Background(), chatJID)
			if err != nil {
				log.Printf("load reactions: %v", err)
				return
			}
			select {
			case c.eventsCh <- ReactionEvent{ChatJID: chatJID, MessageID: targetID, Reactions: all[targetID]}:
			default:
			}
			return
		}

		msg := messageFromEvent(v)
		c.enrichMessage(&msg, v.Message)
		if msg.Content == "" {
			log.Printf("[msg] skip jid=%s id=%s from=%s(%s) reason=no_text type=%s",
				rawJID, v.Info.ID, v.Info.Sender.User, v.Info.PushName, msgType(v))
			return
		}

		// Suppress the echo WhatsApp sends back for messages we just sent.
		// The IPC server already saved the message and notified the TUI.
		if c.wasSentByUs(msg.ID) {
			log.Printf("[msg] skip jid=%s id=%s reason=echo_suppressed", rawJID, v.Info.ID)
			return
		}

		// Normalize LID JIDs to phone JIDs so the same contact doesn't appear twice.
		chatJID := c.normalizeJID(context.Background(), v.Info.Chat)
		msg.ChatJID = chatJID.String()

		name := c.nameForJID(chatJID, v.Info.PushName)
		log.Printf("[msg] recv jid=%s name=%q from=%s(%s) content=%q",
			msg.ChatJID, name, v.Info.Sender.User, v.Info.PushName, msg.Content)

		// Persist to local store.
		if err := c.store.SaveMessage(context.Background(), msg, name); err != nil {
			log.Printf("save message: %v", err)
		}

		select {
		case c.eventsCh <- MessageEvent{Message: msg}:
		default:
		}
		select {
		case c.eventsCh <- ChatUpdatedEvent{Chat: Chat{
			JID:           msg.ChatJID,
			Name:          name,
			LastMessage:   msg.Content,
			LastMessageAt: msg.Timestamp,
		}}:
		default:
		}

	case *events.Receipt:
		var status int
		switch v.Type {
		case types.ReceiptTypeDelivered:
			status = StatusDelivered
		case types.ReceiptTypeRead, types.ReceiptTypePlayed:
			status = StatusRead
		default:
			return // sender/read-self receipts don't affect our tick display
		}
		ctx := context.Background()
		chatJID := c.normalizeJID(ctx, v.Chat).String()
		ids := make([]string, len(v.MessageIDs))
		for i, id := range v.MessageIDs {
			ids[i] = string(id)
		}
		if err := c.store.UpdateMessageStatus(ctx, chatJID, ids, status); err != nil {
			log.Printf("update receipt status: %v", err)
			return
		}
		select {
		case c.eventsCh <- ReceiptEvent{ChatJID: chatJID, MessageIDs: ids, Status: status}:
		default:
		}

	case *events.ChatPresence:
		chatJID := c.normalizeJID(context.Background(), v.Chat).String()
		select {
		case c.eventsCh <- TypingEvent{ChatJID: chatJID, Typing: v.State == types.ChatPresenceComposing}:
		default:
		}

	case *events.Presence:
		chatJID := c.normalizeJID(context.Background(), v.From).String()
		select {
		case c.eventsCh <- PresenceEvent{ChatJID: chatJID, Online: !v.Unavailable, LastSeen: v.LastSeen}:
		default:
		}

	case *events.HistorySync:
		syncType := v.Data.GetSyncType()
		log.Printf("history sync received: type=%v conversations=%d", syncType, len(v.Data.GetConversations()))

		// Full history dumps contain years of old data — skip them.
		if syncType == waHistorySync.HistorySync_FULL {
			log.Printf("history sync: skipping full dump")
			return
		}

		ctx := context.Background()

		// Build a normalization map (raw conv ID → canonical JID) once so we
		// don't call normalizeJID twice for each conversation (chats + messages).
		convos := v.Data.GetConversations()
		normJID := make(map[string]string, len(convos))
		for _, conv := range convos {
			raw := conv.GetID()
			if jid, err := types.ParseJID(raw); err == nil {
				normJID[raw] = c.normalizeJID(ctx, jid).String()
			} else {
				normJID[raw] = raw
			}
		}

		chats := chatsFromHistorySync(v.Data, func(jid types.JID) string {
			return c.nameForJID(jid, "")
		})
		log.Printf("history sync parsed: %d chats", len(chats))
		if len(chats) == 0 {
			return
		}

		// Apply normalized JIDs to parsed chats.
		for i, chat := range chats {
			if norm, ok := normJID[chat.JID]; ok {
				chats[i].JID = norm
			}
		}

		// Sort by most recent first.
		sort.Slice(chats, func(i, j int) bool {
			return chats[i].LastMessageAt.After(chats[j].LastMessageAt)
		})

		// Build a name lookup from the normalized JIDs.
		chatNames := make(map[string]string, len(chats))
		for _, chat := range chats {
			chatNames[chat.JID] = chat.Name
		}

		// Save all chats and their recent messages.
		for _, chat := range chats {
			if err := c.store.SaveChat(ctx, chat); err != nil {
				log.Printf("save history chat %s: %v", chat.JID, err)
			}
		}
		for _, conv := range convos {
			chatJIDStr := normJID[conv.GetID()]
			msgs := messagesFromHistorySync(chatJIDStr, chatNames[chatJIDStr], func(jid types.JID) string {
				return c.nameForJID(jid, "")
			}, conv.GetMessages())
			chatName := chatNames[chatJIDStr]
			for _, msg := range msgs {
				if err := c.store.SaveMessage(ctx, msg, chatName); err != nil {
					log.Printf("save history message %s: %v", msg.ID, err)
				}
			}
		}

		select {
		case c.eventsCh <- ChatsLoadedEvent{Chats: chats}:
		default:
			log.Println("warning: eventsCh full, dropping ChatsLoadedEvent")
		}
	}
}
