package whatsapp

import (
	"time"

	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
)

// Chat is the app-level representation of a WhatsApp conversation.
type Chat struct {
	JID           string
	Name          string
	LastMessage   string
	LastMessageAt time.Time
	UnreadCount   int
}

// chatsFromHistorySync builds a []Chat from a HistorySync proto payload.
func chatsFromHistorySync(data *waHistorySync.HistorySync, contactLookup func(types.JID) string) []Chat {
	convos := data.GetConversations()
	chats := make([]Chat, 0, len(convos))

	for _, conv := range convos {
		jidStr := conv.GetID()
		jid, err := types.ParseJID(jidStr)
		if err != nil {
			continue
		}

		name := nameFromConverstation(conv, jid, contactLookup)
		lastMsg := ""
		lastMsgAt := time.Unix(int64(conv.GetConversationTimestamp()), 0)
		if msgs := conv.GetMessages(); len(msgs) > 0 {
			lastMsg = extractText(msgs[0].GetMessage().GetMessage())
		}

		chats = append(chats, Chat{
			JID:           jidStr,
			Name:          name,
			LastMessage:   lastMsg,
			LastMessageAt: lastMsgAt,
			UnreadCount:   int(conv.GetUnreadCount()),
		})
	}

	return chats
}

// nameFromConverstation extracts a displayable name for the conversation
func nameFromConverstation(conv *waHistorySync.Conversation, jid types.JID, contactLookup func(types.JID) string) string {
	name := conv.GetDisplayName()
	if name == "" {
		name = conv.GetName()
	}
	if name == "" {
		name = contactLookup(jid)
	}
	if name == "" {
		name = jid.User // fall back to phone number
	}

	return name
}
