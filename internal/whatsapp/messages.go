package whatsapp

import (
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// Message is the app-level representation of a WhatsApp message.
type Message struct {
	ID         string
	ChatJID    string
	Sender     string
	SenderName string // display name, e.g. "Mamá" or "Diego"
	Content    string
	Timestamp  time.Time
	IsFromMe   bool
	QuotedID   string // non-empty if this is a reply
}

// Send sends a plain-text message and returns the saved Message with the real
// ID and timestamp assigned by WhatsApp.
func (c *Client) Send(ctx context.Context, jid, text string) (Message, error) {
	recipient, err := types.ParseJID(jid)
	if err != nil {
		return Message{}, fmt.Errorf("parse jid: %w", err)
	}
	resp, err := c.wac.SendMessage(ctx, recipient, &waE2E.Message{
		Conversation: proto.String(text),
	})
	if err != nil {
		return Message{}, err
	}
	return Message{
		ID:         resp.ID,
		ChatJID:    jid,
		Sender:     c.wac.Store.ID.String(),
		SenderName: "You",
		Content:    text,
		Timestamp:  resp.Timestamp,
		IsFromMe:   true,
	}, nil
}

// extractText pulls plain text from a waE2E.Message, covering the common cases.
func extractText(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	if c := msg.GetConversation(); c != "" {
		return c
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		return ext.GetText()
	}
	return ""
}

// messageFromEvent converts a whatsmeow Message event to our Message type.
func messageFromEvent(evt *events.Message) Message {
	content := extractText(evt.Message)

	quotedID := ""
	if ext := evt.Message.GetExtendedTextMessage(); ext != nil {
		if ctx := ext.GetContextInfo(); ctx != nil {
			quotedID = ctx.GetStanzaID()
		}
	}

	senderName := evt.Info.PushName
	if evt.Info.IsFromMe {
		senderName = "You"
	}

	return Message{
		ID:         evt.Info.ID,
		ChatJID:    evt.Info.Chat.String(),
		Sender:     evt.Info.Sender.String(),
		SenderName: senderName,
		Content:    content,
		Timestamp:  evt.Info.Timestamp,
		IsFromMe:   evt.Info.IsFromMe,
		QuotedID:   quotedID,
	}
}
