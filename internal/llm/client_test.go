package llm

import (
	"context"
	"errors"
	"iter"
	"testing"
)

// fakeProvider implements Provider for testing.
type fakeProvider struct {
	name   string
	events []StreamEvent
}

func (f *fakeProvider) Name() string { return f.name }

func (f *fakeProvider) Stream(ctx context.Context, req *Request) iter.Seq[StreamEvent] {
	return func(yield func(StreamEvent) bool) {
		for _, e := range f.events {
			if !yield(e) {
				return
			}
		}
	}
}

func TestClientStreamRoutesProvider(t *testing.T) {
	p := &fakeProvider{
		name: "test",
		events: []StreamEvent{
			{Type: EventTextDelta, Delta: "hi"},
			{Type: EventFinish, FinishReason: &FinishReason{Reason: "stop"}, Usage: &Usage{}},
		},
	}
	c := NewClient(WithProvider("test", p), WithDefaultProvider("test"))

	var got []StreamEvent
	for event := range c.Stream(context.Background(), &Request{Model: "m"}) {
		got = append(got, event)
	}
	if len(got) != 2 {
		t.Fatalf("got %d events", len(got))
	}
	if got[0].Delta != "hi" {
		t.Fatalf("got delta %q", got[0].Delta)
	}
}

func TestClientCompleteAccumulatesStream(t *testing.T) {
	p := &fakeProvider{
		name: "test",
		events: []StreamEvent{
			{Type: EventStreamStart},
			{Type: EventTextStart},
			{Type: EventTextDelta, Delta: "hello"},
			{Type: EventTextEnd},
			{Type: EventFinish, FinishReason: &FinishReason{Reason: "stop"}, Usage: &Usage{InputTokens: 5, OutputTokens: 3, TotalTokens: 8}},
		},
	}
	c := NewClient(WithProvider("test", p), WithDefaultProvider("test"))

	resp, err := c.Complete(context.Background(), &Request{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text() != "hello" {
		t.Fatalf("got %q", resp.Text())
	}
	if resp.Usage.TotalTokens != 8 {
		t.Fatalf("got total tokens %d", resp.Usage.TotalTokens)
	}
}

func TestClientCompleteReturnsError(t *testing.T) {
	p := &fakeProvider{
		name: "test",
		events: []StreamEvent{
			{Type: EventError, Error: &Error{Code: ErrRateLimit, Message: "slow down"}},
		},
	}
	c := NewClient(WithProvider("test", p), WithDefaultProvider("test"))

	_, err := c.Complete(context.Background(), &Request{Model: "m"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestClientMiddleware(t *testing.T) {
	p := &fakeProvider{
		name: "test",
		events: []StreamEvent{
			{Type: EventTextDelta, Delta: "hi"},
			{Type: EventFinish, FinishReason: &FinishReason{Reason: "stop"}, Usage: &Usage{}},
		},
	}

	var middlewareSawRequest bool
	mw := func(ctx context.Context, req *Request, next StreamFunc) iter.Seq[StreamEvent] {
		middlewareSawRequest = true
		return next(ctx, req)
	}

	c := NewClient(WithProvider("test", p), WithDefaultProvider("test"), WithMiddleware(mw))

	for range c.Stream(context.Background(), &Request{Model: "m"}) {
	}
	if !middlewareSawRequest {
		t.Fatal("middleware was not called")
	}
}

func TestClientNoProviderError(t *testing.T) {
	c := NewClient()
	_, err := c.Complete(context.Background(), &Request{Model: "m"})
	if err == nil {
		t.Fatal("expected error")
	}
	var llmErr *Error
	if !errors.As(err, &llmErr) {
		t.Fatalf("expected *Error, got %T", err)
	}
	if llmErr.Code != ErrConfiguration {
		t.Fatalf("got code %v, want ErrConfiguration", llmErr.Code)
	}
}

func TestClientExplicitProvider(t *testing.T) {
	p1 := &fakeProvider{name: "a", events: []StreamEvent{
		{Type: EventStreamStart},
		{Type: EventTextStart},
		{Type: EventTextDelta, Delta: "from-a"},
		{Type: EventTextEnd},
		{Type: EventFinish, FinishReason: &FinishReason{Reason: "stop"}, Usage: &Usage{}},
	}}
	p2 := &fakeProvider{name: "b", events: []StreamEvent{
		{Type: EventStreamStart},
		{Type: EventTextStart},
		{Type: EventTextDelta, Delta: "from-b"},
		{Type: EventTextEnd},
		{Type: EventFinish, FinishReason: &FinishReason{Reason: "stop"}, Usage: &Usage{}},
	}}
	c := NewClient(WithProvider("a", p1), WithProvider("b", p2), WithDefaultProvider("a"))

	resp, err := c.Complete(context.Background(), &Request{Model: "m", Provider: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text() != "from-b" {
		t.Fatalf("got %q, want from-b", resp.Text())
	}
}
