package ipc

import "time"

// SocketPath is the well-known Unix domain socket location.
const SocketPath = "/tmp/whatui-daemon.sock"

// ---- Shared data types ----

type Chat struct {
	JID           string    `json:"jid"`
	Name          string    `json:"name"`
	LastMessage   string    `json:"lastMessage"`
	LastMessageAt time.Time `json:"lastMessageAt"`
	UnreadCount   int       `json:"unreadCount"`
}

// ScheduledMessage mirrors whatsapp.ScheduledMessage for the wire.
type ScheduledMessage struct {
	ID       string    `json:"id"`
	ChatJID  string    `json:"chatJID"`
	ChatName string    `json:"chatName"`
	Text     string    `json:"text"`
	SendAt   time.Time `json:"sendAt"`
}

type Message struct {
	ID            string         `json:"id"`
	ChatJID       string         `json:"chatJID"`
	Sender        string         `json:"sender"`
	SenderName    string         `json:"senderName"`
	Content       string         `json:"content"`
	Timestamp     time.Time      `json:"timestamp"`
	IsFromMe      bool           `json:"isFromMe"`
	QuotedID      string         `json:"quotedID"`
	QuotedContent string         `json:"quotedContent,omitempty"`
	QuotedSender  string         `json:"quotedSender,omitempty"`
	Reactions     map[string]int `json:"reactions,omitempty"` // emoji → count
	MediaType     string         `json:"mediaType,omitempty"` // "image"/"video" if downloadable, else ""
	Status        int            `json:"status,omitempty"`    // outgoing delivery status: 1 sent, 2 delivered, 3 read
}

// Outgoing message delivery status, shown as ticks on the sender's own messages.
const (
	StatusSent      = 1
	StatusDelivered = 2
	StatusRead      = 3
)

// ---- Commands: TUI → Daemon ----

type Command struct {
	Type        string `json:"type"`
	ChatJID     string `json:"chatJID,omitempty"`
	JID         string `json:"jid,omitempty"`
	Text        string `json:"text,omitempty"`
	MessageID   string `json:"messageID,omitempty"`   // for downloadMedia
	QuotedID    string `json:"quotedID,omitempty"`    // for send: reply quoting this message
	Instruction string `json:"instruction,omitempty"` // for aiGenerateReply
	RequestID   string `json:"requestID,omitempty"`   // for aiGenerateReply: correlate the draft
	Path        string `json:"path,omitempty"`        // for transcribe: recorded WAV file
	SendAt      int64  `json:"sendAt,omitempty"`      // for scheduleMessage: unix send time
	ScheduledID string `json:"scheduledID,omitempty"` // for cancelScheduled
}

const (
	CmdLoadChats       = "loadChats"
	CmdLoadMessages    = "loadMessages"
	CmdSend            = "send"
	CmdDownloadMedia   = "downloadMedia"
	CmdAIGenerateReply = "aiGenerateReply" // + chatJID, instruction, requestID
	CmdAIRewrite       = "aiRewrite"       // + text (draft), instruction (transform), requestID
	CmdAISummarize     = "aiSummarize"     // + chatJID, requestID
	CmdAIAssistant     = "aiAssistant"     // + instruction, requestID
	CmdTranscribe      = "transcribe"      // + path (recorded WAV)
	CmdScheduleMessage = "scheduleMessage" // + jid, text, sendAt
	CmdLoadScheduled   = "loadScheduled"
	CmdCancelScheduled = "cancelScheduled" // + scheduledID
	CmdOpenChat        = "openChat"        // + chatJID: user opened a chat (mark read, subscribe presence)
	CmdTyping          = "typing"          // + chatJID, text ("composing"/"paused")
)

// ---- Events: Daemon → TUI ----

type Event struct {
	Type       string             `json:"type"`
	Chats      []Chat             `json:"chats,omitempty"`
	Messages   []Message          `json:"messages,omitempty"`
	Message    *Message           `json:"message,omitempty"`
	Chat       *Chat              `json:"chat,omitempty"`
	ChatJID    string             `json:"chatJID,omitempty"`
	MessageID  string             `json:"messageID,omitempty"` // for EvtReaction / EvtMediaReady
	Reactions  map[string]int     `json:"reactions,omitempty"` // for EvtReaction
	QRCode     string             `json:"qrCode,omitempty"`
	Path       string             `json:"path,omitempty"`       // for EvtMediaReady: local file to open
	Error      string             `json:"error,omitempty"`      // for EvtMediaReady / EvtAIDraftReady: failure reason
	RequestID  string             `json:"requestID,omitempty"`  // for EvtAIDraftReady: correlates with the command
	Text       string             `json:"text,omitempty"`       // for EvtAIDraftReady: the drafted reply
	Scheduled  []ScheduledMessage `json:"scheduled,omitempty"`  // for EvtScheduledLoaded
	SendAt     int64              `json:"sendAt,omitempty"`     // for EvtAIProposal: unix send time when the assistant scheduled it
	MessageIDs []string           `json:"messageIDs,omitempty"` // for EvtReceipt: messages that changed status
	Status     int                `json:"status,omitempty"`     // for EvtReceipt: new delivery status
	Typing     bool               `json:"typing,omitempty"`     // for EvtTyping: contact is composing
	Online     bool               `json:"online,omitempty"`     // for EvtPresence: contact is online
	LastSeen   int64              `json:"lastSeen,omitempty"`   // for EvtPresence: unix last-seen time (0 if hidden)
}

const (
	EvtChatsLoaded     = "chatsLoaded"
	EvtMessagesLoaded  = "messagesLoaded"
	EvtMessage         = "message"
	EvtChatUpdated     = "chatUpdated"
	EvtReaction        = "reaction"
	EvtQRCode          = "qrCode"
	EvtMediaReady      = "mediaReady"
	EvtAIDraftReady    = "aiDraftReady"    // draft/rewrite result (text goes into the input)
	EvtAISummary       = "aiSummary"       // conversation summary (text shown in an overlay)
	EvtAIProposal      = "aiProposal"      // assistant proposal: chatJID + text, for confirmation
	EvtTranscript      = "transcript"      // voice transcription result (text/error)
	EvtScheduledLoaded = "scheduledLoaded" // the current list of pending scheduled messages
	EvtReminder        = "reminder"        // a watched contact is waiting on a reply (+ chatJID, text=name)
	EvtReceipt         = "receipt"         // the user's sent messages advanced delivery status (+ chatJID, messageIDs, status)
	EvtTyping          = "typing"          // a contact started/stopped composing (+ chatJID, typing)
	EvtPresence        = "presence"        // a contact's online/last-seen changed (+ chatJID, online, lastSeen)
)
