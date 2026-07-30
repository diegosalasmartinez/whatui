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

// Delivery status of an outgoing message, advanced by receipts. Incoming
// messages stay at StatusNone.
const (
	StatusNone      = 0
	StatusSent      = 1
	StatusDelivered = 2
	StatusRead      = 3
)

// Message is the app-level representation of a WhatsApp message.
type Message struct {
	ID            string
	ChatJID       string
	Sender        string
	SenderName    string // display name, e.g. "Mamá" or "Diego"
	Content       string
	Timestamp     time.Time
	IsFromMe      bool
	QuotedID      string         // non-empty if this is a reply
	QuotedContent string         // text of the quoted message, if available
	QuotedSender  string         // display name of the quoted sender, if available
	Reactions     map[string]int // emoji → count; populated only when loaded from DB
	MediaType     string         // "image"/"video" if the message has downloadable media, else ""
	MediaProto    []byte         // marshaled waE2E.Message, kept so the media can be downloaded on demand
	Status        int            // outgoing delivery status (StatusSent/Delivered/Read); StatusNone for incoming
}

// mediaKind reports the downloadable media type of a message ("image" or
// "video"), or "" if it has none we support opening.
func mediaKind(msg *waE2E.Message) string {
	switch {
	case msg.GetImageMessage() != nil:
		return "image"
	case msg.GetVideoMessage() != nil:
		return "video"
	default:
		return ""
	}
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
		Status:     StatusSent,
	}, nil
}

// SendReply sends text as a reply quoting an existing message and returns the
// saved Message with the quote fields populated for display. WhatsApp shows the
// quote from the ContextInfo: the quoted message's stanza ID, its sender
// (Participant), and a copy of its body.
func (c *Client) SendReply(ctx context.Context, chatJID, text, quotedID string) (Message, error) {
	recipient, err := types.ParseJID(chatJID)
	if err != nil {
		return Message{}, fmt.Errorf("parse jid: %w", err)
	}
	senderJID, senderName, quotedContent, mediaProto, err := c.store.QuotedInfo(ctx, chatJID, quotedID)
	if err != nil {
		return Message{}, fmt.Errorf("load quoted message: %w", err)
	}

	// Prefer the original proto (media, formatting); fall back to the plain text.
	quoted := &waE2E.Message{Conversation: proto.String(quotedContent)}
	if len(mediaProto) > 0 {
		var qm waE2E.Message
		if proto.Unmarshal(mediaProto, &qm) == nil {
			quoted = &qm
		}
	}

	msg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(text),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID:      proto.String(quotedID),
				Participant:   proto.String(senderJID),
				QuotedMessage: quoted,
			},
		},
	}
	resp, err := c.wac.SendMessage(ctx, recipient, msg)
	if err != nil {
		return Message{}, err
	}
	return Message{
		ID:            resp.ID,
		ChatJID:       chatJID,
		Sender:        c.wac.Store.ID.String(),
		SenderName:    "You",
		Content:       text,
		Timestamp:     resp.Timestamp,
		IsFromMe:      true,
		QuotedID:      quotedID,
		QuotedContent: quotedContent,
		QuotedSender:  senderName,
		Status:        StatusSent,
	}, nil
}

// extractText pulls plain text from a waE2E.Message, covering the common cases.
// For media and non-text messages it returns a bracketed placeholder so the
// message is visible in the pane rather than silently dropped.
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
	switch {
	case msg.GetImageMessage() != nil:
		caption := msg.GetImageMessage().GetCaption()
		if caption != "" {
			return "[Image] " + caption
		}
		return "[Image]"
	case msg.GetVideoMessage() != nil:
		caption := msg.GetVideoMessage().GetCaption()
		if caption != "" {
			return "[Video] " + caption
		}
		return "[Video]"
	case msg.GetAudioMessage() != nil:
		if msg.GetAudioMessage().GetPTT() {
			return "[Voice message]"
		}
		return "[Audio]"
	case msg.GetStickerMessage() != nil:
		return "[Sticker]"
	case msg.GetDocumentMessage() != nil:
		title := msg.GetDocumentMessage().GetTitle()
		if title != "" {
			return "[Document] " + title
		}
		return "[Document]"
	case msg.GetContactMessage() != nil:
		name := msg.GetContactMessage().GetDisplayName()
		if name != "" {
			return "[Contact] " + name
		}
		return "[Contact]"
	case msg.GetLocationMessage() != nil:
		name := msg.GetLocationMessage().GetName()
		if name != "" {
			return "[Location] " + name
		}
		return "[Location]"
	}
	return ""
}

// extractQuote pulls the quoted message ID, content, and sender from a
// WhatsApp ExtendedTextMessage's ContextInfo. Returns empty strings if the
// message is not a reply or the reply metadata is absent.
func extractQuote(msg *waE2E.Message) (quotedID, quotedContent, quotedSender string) {
	if msg == nil {
		return
	}
	ext := msg.GetExtendedTextMessage()
	if ext == nil {
		return
	}
	ctx := ext.GetContextInfo()
	if ctx == nil {
		return
	}
	quotedID = ctx.GetStanzaID()
	quotedContent = extractText(ctx.GetQuotedMessage())
	// Return full JID so the caller can resolve it to a display name.
	quotedSender = ctx.GetParticipant()
	return
}

// extractMentionedJIDs returns the list of JIDs mentioned (@tagged) in a message.
func extractMentionedJIDs(msg *waE2E.Message) []string {
	if msg == nil {
		return nil
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		return ext.GetContextInfo().GetMentionedJID()
	}
	return nil
}

// messageFromEvent converts a whatsmeow Message event to our Message type.
func messageFromEvent(evt *events.Message) Message {
	content := extractText(evt.Message)
	quotedID, quotedContent, quotedSender := extractQuote(evt.Message)

	senderName := evt.Info.PushName
	if evt.Info.IsFromMe {
		senderName = "You"
	}

	var mediaType string
	var mediaProto []byte
	if mediaType = mediaKind(evt.Message); mediaType != "" {
		mediaProto, _ = proto.Marshal(evt.Message)
	}

	return Message{
		ID:            evt.Info.ID,
		ChatJID:       evt.Info.Chat.String(),
		Sender:        evt.Info.Sender.String(),
		SenderName:    senderName,
		Content:       content,
		Timestamp:     evt.Info.Timestamp,
		IsFromMe:      evt.Info.IsFromMe,
		QuotedID:      quotedID,
		QuotedContent: quotedContent,
		QuotedSender:  quotedSender,
		MediaType:     mediaType,
		MediaProto:    mediaProto,
	}
}
