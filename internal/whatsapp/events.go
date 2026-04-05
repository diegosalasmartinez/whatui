package whatsapp

import (
	"context"
	"log"
	"sort"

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

// handleEvent is registered with whatsmeow and pipes relevant events into
// the channel. Keep this non-blocking — drop if the channel is full.
func (c *Client) handleEvent(raw interface{}) {
	switch v := raw.(type) {
	case *events.Message:
		if v.SourceWebMsg != nil {
			return // history messages are handled via HistorySync bulk event
		}
		msg := messageFromEvent(v)
		if msg.Content == "" {
			return // skip media, stickers, reactions — nothing to display
		}

		// Normalize LID JIDs to phone JIDs so the same contact doesn't appear twice.
		chatJID := c.normalizeJID(context.Background(), v.Info.Chat)
		msg.ChatJID = chatJID.String()

		name := c.nameForJID(chatJID, v.Info.PushName)
		log.Printf("message from %s (%s): %q", msg.ChatJID, name, msg.Content)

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

	case *events.HistorySync:
		log.Printf("history sync received: type=%v conversations=%d", v.Data.GetSyncType(), len(v.Data.GetConversations()))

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
			msgs := messagesFromHistorySync(chatJIDStr, conv.GetMessages())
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
