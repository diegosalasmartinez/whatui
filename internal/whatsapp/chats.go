package whatsapp

import (
	"time"
)

// Chat is the app-level representation of a WhatsApp conversation.
type Chat struct {
	JID           string
	Name          string
	LastMessage   string
	LastMessageAt time.Time
	UnreadCount   int
}

// Chats returns the list of recent chats, sorted by most recent first.
// whatsmeow does not maintain a server-side chat list, so this is built from
// the local store. Populate it as messages arrive.
func (c *Client) Chats() ([]Chat, error) {
	// TODO: query whatsmeow's store for conversation history.
	// For now return an empty slice so the UI compiles and runs.
	return []Chat{}, nil
}
