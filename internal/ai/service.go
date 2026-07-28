package ai

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	maxDraftRunes   = 2000
	maxSummaryRunes = 4000
)

// Service builds task-specific prompts, calls the provider, and validates the
// result. It never sends a message — output goes back to the TUI for the user.
type Service struct {
	provider    Provider
	styleSource func() string // returns the learned style profile, or "" for the baseline
}

func NewService(provider Provider) *Service {
	return &Service{provider: provider}
}

// SetStyleSource installs a callback that returns the current learned writing
// style. When it returns a non-empty profile, prompts follow it instead of the
// neutral baseline. Safe to leave unset.
func (s *Service) SetStyleSource(fn func() string) {
	s.styleSource = fn
}

// styleText resolves the style guidance for a prompt: the learned profile when
// available, otherwise the neutral baseline.
func (s *Service) styleText() string {
	if s.styleSource == nil {
		return styleGuidance
	}
	return styleInstructions(s.styleSource())
}

// ExtractStyle derives a writing-style profile from a sample of the user's own
// sent messages. Used by the style learner; it does not send anything.
func (s *Service) ExtractStyle(ctx context.Context, samples []string) (string, error) {
	if len(samples) == 0 {
		return "", errors.New("no messages to learn from")
	}
	system, user := buildStyleExtractionPrompt(samples)
	r, err := s.provider.Complete(ctx, Prompt{System: system, User: user, MaxTokens: 512})
	if err != nil {
		return "", err
	}
	profile := strings.TrimSpace(r.Text)
	if profile == "" {
		return "", errors.New("model returned an empty style profile")
	}
	return profile, nil
}

// GenerateReplyRequest asks for a draft reply given recent context.
type GenerateReplyRequest struct {
	RequestID   string
	ContactName string
	Instruction string
	Messages    []ConversationMessage
}

// GenerateReply drafts a new reply from an instruction and recent context.
func (s *Service) GenerateReply(ctx context.Context, req GenerateReplyRequest) (Result, error) {
	system, user := buildReplyPrompt(req, s.styleText())
	r, err := s.provider.Complete(ctx, Prompt{System: system, User: user, MaxTokens: 512})
	if err != nil {
		return Result{}, err
	}
	return validateDraft(r)
}

// RewriteRequest asks to transform an existing draft (shorter, friendlier, translated, …).
type RewriteRequest struct {
	RequestID string
	Draft     string
	Transform string
}

// RewriteDraft rewrites the given draft according to the transform instruction.
func (s *Service) RewriteDraft(ctx context.Context, req RewriteRequest) (Result, error) {
	system, user := buildRewritePrompt(req, s.styleText())
	r, err := s.provider.Complete(ctx, Prompt{System: system, User: user, MaxTokens: 512})
	if err != nil {
		return Result{}, err
	}
	return validateDraft(r)
}

// SummarizeRequest asks for a short summary of a conversation.
type SummarizeRequest struct {
	RequestID   string
	ContactName string
	Messages    []ConversationMessage
}

// Summarize returns a concise summary of the conversation.
func (s *Service) Summarize(ctx context.Context, req SummarizeRequest) (Result, error) {
	system, user := buildSummarizePrompt(req)
	r, err := s.provider.Complete(ctx, Prompt{System: system, User: user, MaxTokens: 1024})
	if err != nil {
		return Result{}, err
	}
	r.Text = strings.TrimSpace(r.Text)
	if r.Text == "" {
		return Result{}, errors.New("model returned an empty summary")
	}
	if rr := []rune(r.Text); len(rr) > maxSummaryRunes {
		r.Text = strings.TrimSpace(string(rr[:maxSummaryRunes]))
	}
	return r, nil
}

// RunAssistant runs the natural-language assistant and returns a message it
// proposes to send. The caller shows it to the user for confirmation before
// sending — this never sends anything.
func (s *Service) RunAssistant(ctx context.Context, instruction string, tools Tools) (*ProposedMessage, error) {
	prop, _, err := s.provider.RunAssistant(ctx, instruction, s.styleText(), tools)
	if err != nil {
		return nil, err
	}
	if prop == nil || prop.ChatJID == "" || strings.TrimSpace(prop.Text) == "" {
		return nil, errors.New("the assistant produced no usable proposal")
	}
	prop.Text = strings.TrimSpace(prop.Text)
	return prop, nil
}

// validateDraft rejects clearly unusable output; the real control is the user
// editing and sending, so this only guards against empty/garbage/oversized text.
func validateDraft(r Result) (Result, error) {
	r.Text = strings.TrimSpace(r.Text)
	if r.Text == "" {
		return Result{}, errors.New("model returned an empty draft")
	}
	if !utf8.ValidString(r.Text) {
		return Result{}, errors.New("model returned invalid text")
	}
	if rr := []rune(r.Text); len(rr) > maxDraftRunes {
		r.Text = strings.TrimSpace(string(rr[:maxDraftRunes]))
	}
	return r, nil
}
