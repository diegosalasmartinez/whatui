package ai

import "context"

// FakeProvider is a Provider for tests: it records the requests it receives and
// returns a preset response or error.
type FakeProvider struct {
	Response GenerateReplyResponse
	Err      error
	Requests []GenerateReplyRequest
}

func (f *FakeProvider) GenerateReply(_ context.Context, req GenerateReplyRequest) (GenerateReplyResponse, error) {
	f.Requests = append(f.Requests, req)
	if f.Err != nil {
		return GenerateReplyResponse{}, f.Err
	}
	return f.Response, nil
}
