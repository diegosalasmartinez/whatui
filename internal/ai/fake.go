package ai

import "context"

// FakeProvider is a Provider for tests: it records what it receives and returns
// preset results or errors.
type FakeProvider struct {
	Result       Result
	Err          error
	Prompts      []Prompt
	Proposal     *ProposedMessage
	Instructions []string
}

func (f *FakeProvider) Complete(_ context.Context, p Prompt) (Result, error) {
	f.Prompts = append(f.Prompts, p)
	if f.Err != nil {
		return Result{}, f.Err
	}
	return f.Result, nil
}

func (f *FakeProvider) RunAssistant(_ context.Context, instruction, _ string, _ Tools) (*ProposedMessage, Result, error) {
	f.Instructions = append(f.Instructions, instruction)
	if f.Err != nil {
		return nil, Result{}, f.Err
	}
	return f.Proposal, Result{}, nil
}
