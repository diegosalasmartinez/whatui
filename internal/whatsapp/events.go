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
		msg := messageFromEvent(v)
		name := c.nameForJID(v.Info.Chat, v.Info.PushName)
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

		chats := chatsFromHistorySync(v.Data, func(jid types.JID) string {
			return c.nameForJID(jid, "")
		})
		log.Printf("history sync parsed: %d chats", len(chats))
		if len(chats) == 0 {
			return
		}
		// Sort by most recent first.
		sort.Slice(chats, func(i, j int) bool {
			return chats[i].LastMessageAt.After(chats[j].LastMessageAt)
		})
		select {
		case c.eventsCh <- ChatsLoadedEvent{Chats: chats}:
		default:
			log.Println("warning: eventsCh full, dropping ChatsLoadedEvent")
		}
	}
}
