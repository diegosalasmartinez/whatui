package ai

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

const maxDraftRunes = 2000

// Service coordinates draft generation: it calls the provider and validates the
// result before returning it. It never sends a message — the draft goes back to
// the TUI for the user to edit and send through the normal flow.
type Service struct {
	provider Provider
}

func NewService(provider Provider) *Service {
	return &Service{provider: provider}
}

// GenerateReply returns a validated draft. The real safety control is the user
// confirming and sending; validation here only rejects clearly unusable output.
func (s *Service) GenerateReply(ctx context.Context, req GenerateReplyRequest) (GenerateReplyResponse, error) {
	resp, err := s.provider.GenerateReply(ctx, req)
	if err != nil {
		return GenerateReplyResponse{}, err
	}
	resp.Text = strings.TrimSpace(resp.Text)
	if resp.Text == "" {
		return GenerateReplyResponse{}, errors.New("model returned an empty draft")
	}
	if !utf8.ValidString(resp.Text) {
		return GenerateReplyResponse{}, errors.New("model returned invalid text")
	}
	if r := []rune(resp.Text); len(r) > maxDraftRunes {
		resp.Text = strings.TrimSpace(string(r[:maxDraftRunes]))
	}
	return resp, nil
}
