// Package ai turns recent conversation context and a natural-language
// instruction into a draft reply. It is provider-agnostic: the daemon depends
// on the Provider interface, and the Anthropic implementation lives beside a
// fake used in tests. The model never sends messages — it only proposes a
// draft, which the user edits and sends through the normal flow.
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

// GenerateReplyRequest asks for a draft reply given recent context.
type GenerateReplyRequest struct {
	RequestID   string
	ContactName string // chat/contact name, for the prompt
	Instruction string // what the user wants the reply to say
	Messages    []ConversationMessage
}

// GenerateReplyResponse is the drafted reply plus observability metadata.
type GenerateReplyResponse struct {
	Text         string
	Model        string
	InputTokens  int
	OutputTokens int
	Latency      time.Duration
}

// Provider is the boundary between the app and a specific LLM vendor.
type Provider interface {
	GenerateReply(ctx context.Context, req GenerateReplyRequest) (GenerateReplyResponse, error)
}
