// Package ai turns conversation context and natural-language instructions into
// drafts, rewrites, and summaries. It is provider-agnostic: the daemon depends
// on the Provider interface (a single Complete call), and the Service builds the
// task-specific prompts on top. The model never sends messages — it only
// proposes text, which the user edits and sends through the normal flow.
package ai

import (
	"context"
	"time"
)

// ConversationMessage is one message of recent context passed to the model.
type ConversationMessage struct {
	Sender string // display name of the sender
	Text   string // message text (media shows as its placeholder, e.g. "[Image]")
	FromMe bool   // true if the user sent it
}

// Prompt is a single-turn completion request.
type Prompt struct {
	System    string
	User      string
	MaxTokens int64 // 0 uses the provider default
}

// Result is a completion plus observability metadata.
type Result struct {
	Text         string
	Model        string
	InputTokens  int
	OutputTokens int
	Latency      time.Duration
}

// ChatMatch is a chat found by the search_chats tool.
type ChatMatch struct {
	JID  string `json:"jid"`
	Name string `json:"name"`
	Kind string `json:"kind"` // "direct" or "group"
}

// Tools are the read-only capabilities the assistant may call. They are provided
// by the daemon (backed by the local store); the ai package only defines the shape.
type Tools interface {
	SearchChats(ctx context.Context, query string) ([]ChatMatch, error)
	RecentMessages(ctx context.Context, chatJID string, limit int) ([]ConversationMessage, error)
}

// ProposedMessage is the assistant's final output: a message it wants to send,
// for the user to confirm. The assistant never sends — it only proposes.
type ProposedMessage struct {
	ChatJID string
	Text    string
	// DelayMinutes schedules the send that many minutes from now when the user
	// asked to send later ("in 5 minutes", "tomorrow 9am"). 0 means send now.
	DelayMinutes int
}

// Provider is the boundary between the app and a specific LLM vendor.
type Provider interface {
	// Complete runs a single-turn completion (drafts, rewrites, summaries).
	Complete(ctx context.Context, p Prompt) (Result, error)
	// RunAssistant runs a tool-use loop: the model may call the read-only tools
	// to find a chat and read context, then proposes a message. It never sends.
	// style is the writing guidance to follow (a learned profile or the baseline).
	RunAssistant(ctx context.Context, instruction, style string, tools Tools) (*ProposedMessage, Result, error)
}
