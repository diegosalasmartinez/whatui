package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
)

const (
	assistantMaxTokens = 1024
	assistantMaxSteps  = 5
)

// assistantSystemPrompt builds the system prompt, embedding the current local
// time so the model can turn "tomorrow 9am" into a send delay. style is the
// writing guidance to follow (a learned profile or the neutral baseline).
func assistantSystemPrompt(now time.Time, style string) string {
	return `You help the user send a WhatsApp message described in natural language.
Use search_chats to find the recipient chat by name. Use get_recent_messages only if you need context to write the message.
Once you know the recipient chat and the message text, call propose_message with that chat's jid and the message text.
` + style + `
If the user asks to send later ("in 5 minutes", "in an hour", "tomorrow at 9am"), set send_in_minutes on propose_message to the number of minutes from now. The current local time is ` + now.Format("Monday 2006-01-02 15:04") + `. Omit send_in_minutes (or use 0) to send immediately.
You never send anything yourself — propose_message only proposes a message; the user reviews and sends or schedules it.
If no chat matches, reply with a short plain-text explanation instead of calling propose_message.`
}

// RunAssistant runs the tool-use loop and returns the proposed message. It never
// sends — propose_message is a terminal tool the caller intercepts.
func (p *anthropicProvider) RunAssistant(ctx context.Context, instruction, style string, tools Tools) (*ProposedMessage, Result, error) {
	messages := []anthropic.MessageParam{
		anthropic.NewUserMessage(anthropic.NewTextBlock(instruction)),
	}
	toolDefs := assistantTools()
	system := assistantSystemPrompt(time.Now(), style)
	usage := Result{Model: string(p.model)}

	for step := 0; step < assistantMaxSteps; step++ {
		msg, err := p.client.Messages.New(ctx, anthropic.MessageNewParams{
			Model:     p.model,
			MaxTokens: assistantMaxTokens,
			System:    []anthropic.TextBlockParam{{Text: system}},
			Messages:  messages,
			Tools:     toolDefs,
		})
		if err != nil {
			return nil, usage, fmt.Errorf("anthropic: %w", err)
		}
		usage.InputTokens += int(msg.Usage.InputTokens)
		usage.OutputTokens += int(msg.Usage.OutputTokens)
		usage.Model = string(msg.Model)
		messages = append(messages, msg.ToParam())

		if msg.StopReason != anthropic.StopReasonToolUse {
			// The model stopped without proposing — surface its text if any.
			if txt := assistantText(msg); txt != "" {
				return nil, usage, errors.New(txt)
			}
			return nil, usage, errors.New("the assistant did not propose a message")
		}

		var results []anthropic.ContentBlockParamUnion
		for _, block := range msg.Content {
			tu, ok := block.AsAny().(anthropic.ToolUseBlock)
			if !ok {
				continue
			}
			raw := tu.JSON.Input.Raw()
			switch tu.Name {
			case "propose_message":
				var in struct {
					ChatJID       string `json:"chat_jid"`
					Text          string `json:"text"`
					SendInMinutes int    `json:"send_in_minutes"`
				}
				if err := json.Unmarshal([]byte(raw), &in); err != nil {
					return nil, usage, fmt.Errorf("bad propose_message input: %w", err)
				}
				if in.ChatJID == "" || strings.TrimSpace(in.Text) == "" {
					return nil, usage, errors.New("the assistant proposed an incomplete message")
				}
				if in.SendInMinutes < 0 {
					in.SendInMinutes = 0
				}
				return &ProposedMessage{ChatJID: in.ChatJID, Text: in.Text, DelayMinutes: in.SendInMinutes}, usage, nil

			case "search_chats":
				var in struct {
					Query string `json:"query"`
				}
				_ = json.Unmarshal([]byte(raw), &in)
				matches, err := tools.SearchChats(ctx, in.Query)
				results = append(results, toolResult(tu.ID, formatMatches(matches), err))

			case "get_recent_messages":
				var in struct {
					ChatJID string `json:"chat_jid"`
					Limit   int    `json:"limit"`
				}
				_ = json.Unmarshal([]byte(raw), &in)
				if in.Limit <= 0 || in.Limit > 20 {
					in.Limit = 10
				}
				msgs, err := tools.RecentMessages(ctx, in.ChatJID, in.Limit)
				results = append(results, toolResult(tu.ID, formatMessages(msgs), err))

			default:
				results = append(results, anthropic.NewToolResultBlock(tu.ID, "unknown tool", true))
			}
		}
		if len(results) == 0 {
			return nil, usage, errors.New("the assistant made no actionable tool call")
		}
		messages = append(messages, anthropic.NewUserMessage(results...))
	}
	return nil, usage, errors.New("the assistant exceeded its tool-step limit")
}

func assistantTools() []anthropic.ToolUnionParam {
	search := anthropic.ToolParam{
		Name:        "search_chats",
		Description: anthropic.String("Find WhatsApp chats by contact or group name (case-insensitive substring match)."),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties: map[string]any{
				"query": map[string]any{"type": "string", "description": "Name to search for"},
			},
			Required: []string{"query"},
		},
	}
	recent := anthropic.ToolParam{
		Name:        "get_recent_messages",
		Description: anthropic.String("Read recent messages from a chat to get context before writing a reply."),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties: map[string]any{
				"chat_jid": map[string]any{"type": "string", "description": "The chat's jid from search_chats"},
				"limit":    map[string]any{"type": "integer", "description": "How many recent messages (max 20)"},
			},
			Required: []string{"chat_jid"},
		},
	}
	propose := anthropic.ToolParam{
		Name:        "propose_message",
		Description: anthropic.String("Propose the message to send. This does NOT send it — it returns the proposal to the user to review and confirm."),
		InputSchema: anthropic.ToolInputSchemaParam{
			Properties: map[string]any{
				"chat_jid":        map[string]any{"type": "string", "description": "The recipient chat's jid"},
				"text":            map[string]any{"type": "string", "description": "The message to send"},
				"send_in_minutes": map[string]any{"type": "integer", "description": "Minutes from now to send the message later; omit or 0 to send immediately"},
			},
			Required: []string{"chat_jid", "text"},
		},
	}
	return []anthropic.ToolUnionParam{
		{OfTool: &search},
		{OfTool: &recent},
		{OfTool: &propose},
	}
}

func toolResult(id, content string, err error) anthropic.ContentBlockParamUnion {
	if err != nil {
		return anthropic.NewToolResultBlock(id, "error: "+err.Error(), true)
	}
	return anthropic.NewToolResultBlock(id, content, false)
}

func formatMatches(matches []ChatMatch) string {
	if len(matches) == 0 {
		return "No chats matched."
	}
	b, _ := json.Marshal(matches)
	return string(b)
}

func formatMessages(msgs []ConversationMessage) string {
	if len(msgs) == 0 {
		return "No messages."
	}
	var b strings.Builder
	for _, m := range msgs {
		who := m.Sender
		if m.FromMe {
			who = "Me"
		} else if who == "" {
			who = "Them"
		}
		fmt.Fprintf(&b, "%s: %s\n", who, m.Text)
	}
	return b.String()
}

func assistantText(msg *anthropic.Message) string {
	var b strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.TextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return strings.TrimSpace(b.String())
}
