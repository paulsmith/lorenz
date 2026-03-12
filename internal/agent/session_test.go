package agent

import (
	"context"
	"encoding/json"
	"iter"
	"testing"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestReasoningEffortString(t *testing.T) {
	tests := []struct {
		effort ReasoningEffort
		want   string
	}{
		{ReasoningDefault, ""},
		{ReasoningLow, "low"},
		{ReasoningMedium, "medium"},
		{ReasoningHigh, "high"},
	}
	for _, tt := range tests {
		got := tt.effort.String()
		if got != tt.want {
			t.Errorf("ReasoningEffort(%d).String() = %q, want %q", tt.effort, got, tt.want)
		}
	}
}

func TestNewSessionDefaults(t *testing.T) {
	client := llm.NewClient()
	sess := New(client, t.TempDir(), SessionConfig{})

	if sess.config.DefaultCommandTimeout == 0 {
		t.Fatal("expected default command timeout")
	}
	if sess.config.MaxCommandTimeout == 0 {
		t.Fatal("expected max command timeout")
	}
	if sess.config.LoopDetectionWindow == 0 {
		t.Fatal("expected default loop detection window")
	}
	if sess.config.ConsecutiveErrorLimit == 0 {
		t.Fatal("expected default consecutive error limit")
	}
	if sess.config.MaxSubagentDepth == 0 {
		t.Fatal("expected default max subagent depth")
	}
	if sess.config.EventBufferSize == 0 {
		t.Fatal("expected default event buffer size")
	}
}

// mockProvider implements llm.Provider for testing the agent loop.
type mockProvider struct {
	responses []llm.Response
	callCount int
}

func (m *mockProvider) Name() string { return "mock" }

func (m *mockProvider) Stream(_ context.Context, req *llm.Request) iter.Seq[llm.StreamEvent] {
	idx := m.callCount
	m.callCount++
	if idx >= len(m.responses) {
		return func(yield func(llm.StreamEvent) bool) {
			yield(llm.StreamEvent{
				Type:  llm.EventError,
				Error: &llm.Error{Code: llm.ErrServer, Message: "no more responses"},
			})
		}
	}
	resp := m.responses[idx]
	return func(yield func(llm.StreamEvent) bool) {
		yield(llm.StreamEvent{
			Type: llm.EventStreamStart,
			ResponseMeta: &llm.ResponseMeta{
				ID: resp.ID, Model: resp.Model, Provider: "mock",
			},
		})
		text := resp.Message.Text()
		if text != "" {
			if !yield(llm.StreamEvent{Type: llm.EventTextStart}) {
				return
			}
			if !yield(llm.StreamEvent{Type: llm.EventTextDelta, Delta: text}) {
				return
			}
			if !yield(llm.StreamEvent{Type: llm.EventTextEnd}) {
				return
			}
		}
		for _, tc := range resp.Message.ToolCalls() {
			if !yield(llm.StreamEvent{Type: llm.EventToolCallStart, ToolCall: &tc}) {
				return
			}
			if !yield(llm.StreamEvent{Type: llm.EventToolCallDelta, Delta: string(tc.Arguments)}) {
				return
			}
			if !yield(llm.StreamEvent{Type: llm.EventToolCallEnd, ToolCall: &tc}) {
				return
			}
		}
		yield(llm.StreamEvent{
			Type:         llm.EventFinish,
			FinishReason: &llm.FinishReason{Reason: "stop"},
			Usage:        &resp.Usage,
		})
	}
}

func newTestClient(responses ...llm.Response) *llm.Client {
	mock := &mockProvider{responses: responses}
	return llm.NewClient(
		llm.WithProvider("mock", mock),
		llm.WithDefaultProvider("mock"),
	)
}

func collectEvents(ch <-chan SessionEvent, timeout time.Duration) []SessionEvent {
	var events []SessionEvent
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return events
			}
			events = append(events, ev)
			if ev.Kind == EventSessionEnd || ev.Kind == EventError {
				return events
			}
		case <-timer.C:
			return events
		}
	}
}

func TestSubmitTextOnlyResponse(t *testing.T) {
	client := newTestClient(llm.Response{
		Message: llm.Message{
			Role:    llm.RoleAssistant,
			Content: []llm.ContentPart{{Kind: llm.KindText, Text: "Hello!"}},
		},
		Usage: llm.Usage{InputTokens: 10, OutputTokens: 5},
	})

	sess := New(client, t.TempDir(), SessionConfig{Model: "mock"})
	sess.Submit("hi")

	events := collectEvents(sess.Events(), 5*time.Second)

	var hasTextDelta, hasSessionEnd bool
	for _, ev := range events {
		if ev.Kind == EventAssistantTextDelta && ev.Data.Text == "Hello!" {
			hasTextDelta = true
		}
		if ev.Kind == EventSessionEnd {
			hasSessionEnd = true
		}
	}
	if !hasTextDelta {
		t.Fatal("expected text delta event")
	}
	if !hasSessionEnd {
		t.Fatal("expected session end event")
	}
	time.Sleep(50 * time.Millisecond)
	if sess.State() != StateIdle {
		t.Fatalf("expected StateIdle, got %v", sess.State())
	}
}

func TestSubmitWithToolCall(t *testing.T) {
	dir := t.TempDir()

	client := newTestClient(
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindText, Text: "I'll create the file."},
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID:        "call_1",
						Name:      "write_file",
						Arguments: json.RawMessage(`{"file_path":"test.txt","content":"hello world"}`),
					}},
				},
			},
		},
		llm.Response{
			Message: llm.Message{
				Role:    llm.RoleAssistant,
				Content: []llm.ContentPart{{Kind: llm.KindText, Text: "Done!"}},
			},
		},
	)

	sess := New(client, dir, SessionConfig{Model: "mock"})
	sess.Submit("create a file")

	events := collectEvents(sess.Events(), 5*time.Second)

	var hasToolCallStart, hasToolCallEnd bool
	for _, ev := range events {
		if ev.Kind == EventToolCallStart && ev.Data.ToolName == "write_file" {
			hasToolCallStart = true
		}
		if ev.Kind == EventToolCallEnd && ev.Data.ToolCallID == "call_1" {
			hasToolCallEnd = true
		}
	}
	if !hasToolCallStart {
		t.Fatal("expected tool call start event")
	}
	if !hasToolCallEnd {
		t.Fatal("expected tool call end event")
	}
}

func TestSubmitRoundLimit(t *testing.T) {
	makeToolResponse := func(id string) llm.Response {
		return llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID: id, Name: "shell",
						Arguments: json.RawMessage(`{"command":"echo hi"}`),
					}},
				},
			},
		}
	}
	client := newTestClient(
		makeToolResponse("c1"),
		makeToolResponse("c2"),
		makeToolResponse("c3"),
		makeToolResponse("c4"),
		makeToolResponse("c5"),
	)

	sess := New(client, t.TempDir(), SessionConfig{
		Model:                 "mock",
		MaxToolRoundsPerInput: 2,
	})
	sess.Submit("do something")

	events := collectEvents(sess.Events(), 5*time.Second)

	toolCallCount := 0
	for _, ev := range events {
		if ev.Kind == EventToolCallEnd {
			toolCallCount++
		}
	}
	if toolCallCount > 2 {
		t.Fatalf("expected at most 2 tool rounds, got %d", toolCallCount)
	}
}

func TestSubmitAbort(t *testing.T) {
	client := newTestClient(llm.Response{
		Message: llm.Message{
			Role: llm.RoleAssistant,
			Content: []llm.ContentPart{
				{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
					ID: "c1", Name: "shell",
					Arguments: json.RawMessage(`{"command":"sleep 30","timeout_ms":30000}`),
				}},
			},
		},
	})

	sess := New(client, t.TempDir(), SessionConfig{Model: "mock"})
	sess.Submit("slow thing")

	time.Sleep(100 * time.Millisecond)
	sess.Abort()

	events := collectEvents(sess.Events(), 5*time.Second)

	var hasEnd bool
	for _, ev := range events {
		if ev.Kind == EventSessionEnd {
			hasEnd = true
		}
	}
	if !hasEnd {
		t.Fatal("expected session end after abort")
	}
}

// callbackProvider is a test helper for custom stream behavior.
type callbackProvider struct {
	streamFn func(context.Context, *llm.Request) iter.Seq[llm.StreamEvent]
}

func (p *callbackProvider) Name() string { return "callback" }
func (p *callbackProvider) Stream(ctx context.Context, req *llm.Request) iter.Seq[llm.StreamEvent] {
	return p.streamFn(ctx, req)
}

func TestRetryOnTransientError(t *testing.T) {
	callCount := 0
	provider := &callbackProvider{
		streamFn: func(ctx context.Context, req *llm.Request) iter.Seq[llm.StreamEvent] {
			callCount++
			if callCount <= 2 {
				return func(yield func(llm.StreamEvent) bool) {
					yield(llm.StreamEvent{
						Type:  llm.EventError,
						Error: &llm.Error{Code: llm.ErrRateLimit, Message: "rate limited", Retryable: true},
					})
				}
			}
			return func(yield func(llm.StreamEvent) bool) {
				yield(llm.StreamEvent{Type: llm.EventStreamStart, ResponseMeta: &llm.ResponseMeta{}})
				yield(llm.StreamEvent{Type: llm.EventTextStart})
				yield(llm.StreamEvent{Type: llm.EventTextDelta, Delta: "success"})
				yield(llm.StreamEvent{Type: llm.EventTextEnd})
				yield(llm.StreamEvent{Type: llm.EventFinish, FinishReason: &llm.FinishReason{Reason: "stop"}, Usage: &llm.Usage{}})
			}
		},
	}
	client := llm.NewClient(llm.WithProvider("test", provider), llm.WithDefaultProvider("test"))
	sess := New(client, t.TempDir(), SessionConfig{Model: "test"})
	sess.Submit("hello")

	events := collectEvents(sess.Events(), 15*time.Second)
	var hasText bool
	for _, ev := range events {
		if ev.Kind == EventAssistantTextDelta && ev.Data.Text == "success" {
			hasText = true
		}
	}
	if !hasText {
		t.Fatal("expected successful response after retries")
	}
	if callCount != 3 {
		t.Fatalf("expected 3 calls (2 failures + 1 success), got %d", callCount)
	}
}

func TestNoRetryOnAuthError(t *testing.T) {
	provider := &callbackProvider{
		streamFn: func(ctx context.Context, req *llm.Request) iter.Seq[llm.StreamEvent] {
			return func(yield func(llm.StreamEvent) bool) {
				yield(llm.StreamEvent{
					Type:  llm.EventError,
					Error: &llm.Error{Code: llm.ErrAuthentication, Message: "bad key", Retryable: false},
				})
			}
		},
	}
	client := llm.NewClient(llm.WithProvider("test", provider), llm.WithDefaultProvider("test"))
	sess := New(client, t.TempDir(), SessionConfig{Model: "test"})
	sess.Submit("hello")

	events := collectEvents(sess.Events(), 5*time.Second)
	var hasError bool
	for _, ev := range events {
		if ev.Kind == EventError {
			hasError = true
		}
	}
	if !hasError {
		t.Fatal("expected error event for auth failure")
	}
}
