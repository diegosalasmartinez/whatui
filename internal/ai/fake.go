package ai

import "context"

// FakeProvider is a Provider for tests: it records the prompts it receives and
// returns a preset result or error.
type FakeProvider struct {
	Result  Result
	Err     error
	Prompts []Prompt
}

func (f *FakeProvider) Complete(_ context.Context, p Prompt) (Result, error) {
	f.Prompts = append(f.Prompts, p)
	if f.Err != nil {
		return Result{}, f.Err
	}
	return f.Result, nil
}
