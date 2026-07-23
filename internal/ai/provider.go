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

// Provider is the boundary between the app and a specific LLM vendor.
type Provider interface {
	Complete(ctx context.Context, p Prompt) (Result, error)
}
