package whatsapp

import (
	"log"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// messagesFromHistorySync extracts text messages from a conversation's history payload.
// chatName is the resolved display name for the conversation (used as sender name in DMs).
// nameLookup resolves a JID to a display name (used for quoted senders and @mentions).
func messagesFromHistorySync(chatJID, chatName string, nameLookup func(types.JID) string, histMsgs []*waHistorySync.HistorySyncMsg) []Message {
	if chatJID == "status@broadcast" {
		return nil
	}
	isDM := !strings.HasSuffix(chatJID, "@g.us")
	msgs := make([]Message, 0, len(histMsgs))
	for _, hm := range histMsgs {
		webMsg := hm.GetMessage()
		if webMsg == nil {
			continue
		}
		content := extractText(webMsg.GetMessage())
		if content == "" {
			continue // skip media, stickers, etc.
		}
		fromMe := webMsg.GetKey().GetFromMe()
		sender := webMsg.GetKey().GetParticipant()
		if sender == "" {
			sender = chatJID
		}
		senderName := webMsg.GetPushName()
		if fromMe {
			senderName = "You"
		} else if senderName == "" {
			// For DMs the only other participant is the contact — use the chat name.
			if isDM && chatName != "" {
				senderName = chatName
			} else if jid, err := types.ParseJID(sender); err == nil && nameLookup != nil {
				// For groups resolve the participant JID (often a @lid) through
				// lid_map + the contact store instead of showing the raw number.
				senderName = nameLookup(jid)
			} else if atIdx := strings.Index(sender, "@"); atIdx > 0 {
				senderName = sender[:atIdx]
			} else {
				senderName = sender
			}
		}
		var mediaType string
		var mediaProto []byte
		if mediaType = mediaKind(webMsg.GetMessage()); mediaType != "" {
			mediaProto, _ = proto.Marshal(webMsg.GetMessage())
		}
		quotedID, quotedContent, quotedSender := extractQuote(webMsg.GetMessage())
		if quotedSender != "" && nameLookup != nil {
			if jid, err := types.ParseJID(quotedSender); err == nil {
				quotedSender = nameLookup(jid)
			}
		}
		// Replace @phone mentions with @name in content.
		if nameLookup != nil {
			for _, jidStr := range extractMentionedJIDs(webMsg.GetMessage()) {
				if jid, err := types.ParseJID(jidStr); err == nil {
					name := nameLookup(jid)
					content = strings.ReplaceAll(content, "@"+jid.User, "@"+name)
				}
			}
		}
		msgs = append(msgs, Message{
			ID:            webMsg.GetKey().GetID(),
			ChatJID:       chatJID,
			Sender:        sender,
			SenderName:    senderName,
			Content:       content,
			Timestamp:     time.Unix(int64(webMsg.GetMessageTimestamp()), 0),
			IsFromMe:      fromMe,
			QuotedID:      quotedID,
			QuotedContent: quotedContent,
			QuotedSender:  quotedSender,
			MediaType:     mediaType,
			MediaProto:    mediaProto,
		})
	}
	return msgs
}

// Chat is the app-level representation of a WhatsApp conversation.
type Chat struct {
	JID           string
	Name          string
	LastMessage   string
	LastMessageAt time.Time
	UnreadCount   int
}

// chatsFromHistorySync builds a []Chat from a HistorySync proto payload.
// Only includes chats with activity in the last year to avoid flooding the
// list with years of old, empty conversations.
func chatsFromHistorySync(data *waHistorySync.HistorySync, contactLookup func(types.JID) string) []Chat {
	convos := data.GetConversations()
	chats := make([]Chat, 0, len(convos))
	cutoff := time.Now().AddDate(-1, 0, 0)

	for _, conv := range convos {
		ts := conv.GetConversationTimestamp()
		if ts == 0 {
			continue
		}
		lastMsgAt := time.Unix(int64(ts), 0)
		if lastMsgAt.Before(cutoff) {
			continue
		}

		jidStr := conv.GetID()
		jid, err := types.ParseJID(jidStr)
		if err != nil {
			continue
		}

		name := nameFromConversation(conv, jid, contactLookup)
		lastMsg := ""
		for _, hm := range conv.GetMessages() {
			if text := extractText(hm.GetMessage().GetMessage()); text != "" {
				lastMsg = text
				break
			}
		}
		// Skip conversations where every synced message is non-text (story views,
		// reactions, protocol messages, etc.). They clutter the list with no content.
		if len(conv.GetMessages()) > 0 && lastMsg == "" {
			continue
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

// nameFromConversation extracts a displayable name for the conversation
func nameFromConversation(conv *waHistorySync.Conversation, jid types.JID, contactLookup func(types.JID) string) string {
	displayName := conv.GetDisplayName()
	convName := conv.GetName()
	pnJID := conv.GetPnJID()

	name := displayName
	if name == "" {
		name = convName
	}
	// For DMs: the push name on any incoming history message is the contact's name.
	// WhatsApp often omits DisplayName/Name from the proto but includes pushName on messages.
	pushNameUsed := ""
	if name == "" && jid.Server != types.GroupServer {
		for _, hm := range conv.GetMessages() {
			webMsg := hm.GetMessage()
			if webMsg == nil || webMsg.GetKey().GetFromMe() {
				continue
			}
			if pn := webMsg.GetPushName(); pn != "" {
				name = pn
				pushNameUsed = pn
				break
			}
		}
	}
	contactName := ""
	if name == "" {
		contactName = contactLookup(jid)
		name = contactName
	}
	if name == "" {
		name = jid.User // fall back to phone number
	}

	log.Printf("[name] jid=%s server=%s displayName=%q convName=%q pnJID=%q pushName=%q contact=%q → %q",
		jid, jid.Server, displayName, convName, pnJID, pushNameUsed, contactName, name)

	return name
}
