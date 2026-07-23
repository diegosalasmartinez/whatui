package ai

import (
	"context"
	"fmt"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const (
	defaultModel     = "claude-haiku-4-5" // fast and cheap; good enough for short drafts
	defaultMaxTokens = 512
)

type anthropicProvider struct {
	client     anthropic.Client
	model      anthropic.Model
	defaultMax int64
}

// NewAnthropicProvider builds a Provider backed by the Anthropic API. apiKey may
// be empty to let the SDK read ANTHROPIC_API_KEY from the environment; model may
// be empty to use the default. The client is created once and reused.
func NewAnthropicProvider(apiKey, model string) Provider {
	var opts []option.RequestOption
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	m := anthropic.Model(defaultModel)
	if model != "" {
		m = anthropic.Model(model)
	}
	return &anthropicProvider{
		client:     anthropic.NewClient(opts...),
		model:      m,
		defaultMax: defaultMaxTokens,
	}
}

func (p *anthropicProvider) Complete(ctx context.Context, prompt Prompt) (Result, error) {
	maxTokens := prompt.MaxTokens
	if maxTokens <= 0 {
		maxTokens = p.defaultMax
	}
	start := time.Now()
	msg, err := p.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     p.model,
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: prompt.System}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(prompt.User)),
		},
	})
	if err != nil {
		return Result{}, fmt.Errorf("anthropic: %w", err)
	}

	var text string
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.TextBlock); ok {
			text += t.Text
		}
	}
	return Result{
		Text:         text,
		Model:        string(msg.Model),
		InputTokens:  int(msg.Usage.InputTokens),
		OutputTokens: int(msg.Usage.OutputTokens),
		Latency:      time.Since(start),
	}, nil
}
