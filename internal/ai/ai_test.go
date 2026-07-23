package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestGenerateReplyTrimsAndPassesContext(t *testing.T) {
	fake := &FakeProvider{Result: Result{Text: "  Saturday works! 😊  "}}
	svc := NewService(fake)

	resp, err := svc.GenerateReply(context.Background(), GenerateReplyRequest{
		Instruction: "say yes",
		Messages:    []ConversationMessage{{Sender: "Maria", Text: "Free Saturday?"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "Saturday works! 😊" {
		t.Fatalf("draft = %q, want trimmed", resp.Text)
	}
	if len(fake.Prompts) != 1 {
		t.Fatalf("expected 1 prompt, got %d", len(fake.Prompts))
	}
	for _, want := range []string{"say yes", "Maria", "Free Saturday?"} {
		if !strings.Contains(fake.Prompts[0].User, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}

func TestGenerateReplyRejectsEmptyDraft(t *testing.T) {
	svc := NewService(&FakeProvider{Result: Result{Text: "   "}})
	if _, err := svc.GenerateReply(context.Background(), GenerateReplyRequest{}); err == nil {
		t.Fatal("expected an error for an empty draft")
	}
}

func TestGenerateReplyPropagatesProviderError(t *testing.T) {
	svc := NewService(&FakeProvider{Err: errors.New("boom")})
	if _, err := svc.GenerateReply(context.Background(), GenerateReplyRequest{}); err == nil {
		t.Fatal("expected the provider error to propagate")
	}
}

func TestRewriteDraftPassesDraftAndTransform(t *testing.T) {
	fake := &FakeProvider{Result: Result{Text: "on my way"}}
	svc := NewService(fake)

	resp, err := svc.RewriteDraft(context.Background(), RewriteRequest{
		Draft:     "I will be there in a bit",
		Transform: "make it shorter",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "on my way" {
		t.Fatalf("rewrite = %q", resp.Text)
	}
	for _, want := range []string{"I will be there in a bit", "make it shorter"} {
		if !strings.Contains(fake.Prompts[0].User, want) {
			t.Errorf("rewrite prompt missing %q", want)
		}
	}
}

func TestRunAssistantReturnsTrimmedProposal(t *testing.T) {
	fake := &FakeProvider{Proposal: &ProposedMessage{ChatJID: "123@s.whatsapp.net", Text: "  on my way  "}}
	svc := NewService(fake)

	prop, err := svc.RunAssistant(context.Background(), "tell mom I'm coming", nil)
	if err != nil {
		t.Fatal(err)
	}
	if prop.ChatJID != "123@s.whatsapp.net" || prop.Text != "on my way" {
		t.Fatalf("proposal = %+v", prop)
	}
	if len(fake.Instructions) != 1 {
		t.Fatal("instruction not recorded")
	}
}

func TestRunAssistantRejectsEmptyProposal(t *testing.T) {
	svc := NewService(&FakeProvider{Proposal: &ProposedMessage{ChatJID: "x", Text: "   "}})
	if _, err := svc.RunAssistant(context.Background(), "hi", nil); err == nil {
		t.Fatal("expected an error for an empty proposal")
	}
}

func TestSummarizeReturnsSummary(t *testing.T) {
	fake := &FakeProvider{Result: Result{Text: "They are planning a game night on Saturday."}}
	svc := NewService(fake)

	resp, err := svc.Summarize(context.Background(), SummarizeRequest{
		ContactName: "Boardgames",
		Messages:    []ConversationMessage{{Sender: "Karla", Text: "game night saturday?"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Text, "game night") {
		t.Fatalf("summary = %q", resp.Text)
	}
	if !strings.Contains(fake.Prompts[0].User, "game night saturday?") {
		t.Error("summary prompt missing the conversation")
	}
}
