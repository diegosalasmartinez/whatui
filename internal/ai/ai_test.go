package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestServiceTrimsAndReturnsDraft(t *testing.T) {
	fake := &FakeProvider{Response: GenerateReplyResponse{Text: "  Saturday works! 😊  "}}
	svc := NewService(fake)

	resp, err := svc.GenerateReply(context.Background(), GenerateReplyRequest{Instruction: "say yes"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "Saturday works! 😊" {
		t.Fatalf("draft = %q, want trimmed", resp.Text)
	}
	if len(fake.Requests) != 1 || fake.Requests[0].Instruction != "say yes" {
		t.Fatalf("provider did not receive the request: %+v", fake.Requests)
	}
}

func TestServiceRejectsEmptyDraft(t *testing.T) {
	svc := NewService(&FakeProvider{Response: GenerateReplyResponse{Text: "   "}})
	if _, err := svc.GenerateReply(context.Background(), GenerateReplyRequest{}); err == nil {
		t.Fatal("expected an error for an empty draft")
	}
}

func TestServicePropagatesProviderError(t *testing.T) {
	svc := NewService(&FakeProvider{Err: errors.New("boom")})
	if _, err := svc.GenerateReply(context.Background(), GenerateReplyRequest{}); err == nil {
		t.Fatal("expected the provider error to propagate")
	}
}

func TestBuildPromptIncludesContextAndInstruction(t *testing.T) {
	system, user := buildPrompt(GenerateReplyRequest{
		ContactName: "Maria",
		Instruction: "tell her Saturday works",
		Messages: []ConversationMessage{
			{Sender: "Maria", Text: "Free Saturday?"},
			{FromMe: true, Text: "maybe"},
		},
	})
	if !strings.Contains(system, "WhatsApp") {
		t.Error("system prompt should describe the WhatsApp reply role")
	}
	for _, want := range []string{"Maria", "Free Saturday?", "Me: maybe", "tell her Saturday works"} {
		if !strings.Contains(user, want) {
			t.Errorf("user prompt missing %q\n---\n%s", want, user)
		}
	}
}
