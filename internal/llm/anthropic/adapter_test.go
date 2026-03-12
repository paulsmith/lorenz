package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestAdapterStreamTextOnly(t *testing.T) {
	// Mock Anthropic SSE response
	sseData := `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","model":"claude-opus-4-6","usage":{"input_tokens":10}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}

event: message_stop
data: {"type":"message_stop"}

`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify headers
		if r.Header.Get("x-api-key") != "test-key" {
			t.Errorf("missing api key header")
		}
		if r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Errorf("wrong anthropic-version: %q", r.Header.Get("anthropic-version"))
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte(sseData))
	}))
	defer srv.Close()

	adapter := New("test-key", WithBaseURL(srv.URL))

	var events []llm.StreamEvent
	for event := range adapter.Stream(context.Background(), &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hi")},
	}) {
		events = append(events, event)
	}

	// Check we got the right sequence of events
	types := make([]llm.StreamEventType, len(events))
	for i, e := range events {
		types[i] = e.Type
	}

	// Should have: StreamStart, TextStart, TextDelta, TextDelta, TextEnd, Finish
	if len(events) < 4 {
		t.Fatalf("got %d events, want at least 4", len(events))
	}

	// Find text deltas and verify content
	var text string
	for _, e := range events {
		if e.Type == llm.EventTextDelta {
			text += e.Delta
		}
	}
	if text != "Hello world" {
		t.Fatalf("got text %q", text)
	}

	// Find finish event and verify usage
	for _, e := range events {
		if e.Type == llm.EventFinish {
			if e.FinishReason == nil || e.FinishReason.Reason != "stop" {
				t.Fatalf("got finish reason %+v", e.FinishReason)
			}
			if e.Usage == nil || e.Usage.InputTokens != 10 || e.Usage.OutputTokens != 5 {
				t.Fatalf("got usage %+v", e.Usage)
			}
			break
		}
	}
}

func TestAdapterStreamToolCall(t *testing.T) {
	sseData := `event: message_start
data: {"type":"message_start","message":{"id":"msg_2","model":"claude-opus-4-6","usage":{"input_tokens":15}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call_1","name":"get_weather"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"SF\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}

event: message_stop
data: {"type":"message_stop"}

`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte(sseData))
	}))
	defer srv.Close()

	adapter := New("test-key", WithBaseURL(srv.URL))

	var events []llm.StreamEvent
	for event := range adapter.Stream(context.Background(), &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("weather?")},
	}) {
		events = append(events, event)
	}

	// Find tool call events
	var toolName string
	var toolArgs string
	for _, e := range events {
		if e.Type == llm.EventToolCallStart && e.ToolCall != nil {
			toolName = e.ToolCall.Name
		}
		if e.Type == llm.EventToolCallDelta {
			toolArgs += e.Delta
		}
	}

	if toolName != "get_weather" {
		t.Fatalf("got tool name %q", toolName)
	}

	var args map[string]string
	if err := json.Unmarshal([]byte(toolArgs), &args); err != nil {
		t.Fatalf("unmarshal args: %v", err)
	}
	if args["city"] != "SF" {
		t.Fatalf("got city %q", args["city"])
	}

	// Verify finish reason is tool_calls
	for _, e := range events {
		if e.Type == llm.EventFinish {
			if e.FinishReason.Reason != "tool_calls" {
				t.Fatalf("got finish reason %q", e.FinishReason.Reason)
			}
		}
	}
}

func TestAdapterStreamPingIgnored(t *testing.T) {
	sseData := `event: ping
data: {"type":"ping"}

event: message_start
data: {"type":"message_start","message":{"id":"msg_3","model":"claude-opus-4-6","usage":{"input_tokens":5}}}

event: ping
data: {"type":"ping"}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte(sseData))
	}))
	defer srv.Close()

	adapter := New("test-key", WithBaseURL(srv.URL))

	var text string
	for event := range adapter.Stream(context.Background(), &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hi")},
	}) {
		if event.Type == llm.EventTextDelta {
			text += event.Delta
		}
	}
	if text != "ok" {
		t.Fatalf("got text %q", text)
	}
}

func TestAdapterHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(401)
		w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid api key"}}`))
	}))
	defer srv.Close()

	adapter := New("bad-key", WithBaseURL(srv.URL))

	var gotError bool
	for event := range adapter.Stream(context.Background(), &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hi")},
	}) {
		if event.Type == llm.EventError {
			gotError = true
			var llmErr *llm.Error
			if ok := errors.As(event.Error, &llmErr); !ok {
				t.Fatalf("expected *llm.Error, got %T", event.Error)
			} else if llmErr.Code != llm.ErrAuthentication {
				t.Fatalf("got error code %v, want ErrAuthentication", llmErr.Code)
			}
		}
	}
	if !gotError {
		t.Fatal("expected an error event")
	}
}

func TestAdapterStreamResponseMeta(t *testing.T) {
	sseData := `event: message_start
data: {"type":"message_start","message":{"id":"msg_abc","model":"claude-opus-4-6","usage":{"input_tokens":10,"cache_read_input_tokens":5,"cache_creation_input_tokens":3}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

event: message_stop
data: {"type":"message_stop"}

`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte(sseData))
	}))
	defer srv.Close()

	adapter := New("test-key", WithBaseURL(srv.URL))

	var meta *llm.ResponseMeta
	var usage *llm.Usage
	for event := range adapter.Stream(context.Background(), &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hi")},
	}) {
		if event.Type == llm.EventStreamStart && event.ResponseMeta != nil {
			meta = event.ResponseMeta
		}
		if event.Type == llm.EventFinish && event.Usage != nil {
			usage = event.Usage
		}
	}

	if meta == nil {
		t.Fatal("no ResponseMeta on StreamStart")
	}
	if meta.ID != "msg_abc" {
		t.Fatalf("got ID %q", meta.ID)
	}
	if meta.Model != "claude-opus-4-6" {
		t.Fatalf("got Model %q", meta.Model)
	}
	if meta.Provider != "anthropic" {
		t.Fatalf("got Provider %q", meta.Provider)
	}

	if usage == nil {
		t.Fatal("no Usage on Finish")
	}
	if usage.CacheReadTokens != 5 {
		t.Fatalf("got CacheReadTokens %d", usage.CacheReadTokens)
	}
	if usage.CacheWriteTokens != 3 {
		t.Fatalf("got CacheWriteTokens %d", usage.CacheWriteTokens)
	}
	if usage.InputTokens != 10 {
		t.Fatalf("got InputTokens %d", usage.InputTokens)
	}
}

func TestAdapterHTTPErrorRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(429)
		w.Write([]byte(`{"type":"error","error":{"type":"rate_limit_error","message":"rate limited"}}`))
	}))
	defer srv.Close()

	adapter := New("key", WithBaseURL(srv.URL))

	for event := range adapter.Stream(context.Background(), &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hi")},
	}) {
		if event.Type == llm.EventError {
			var llmErr *llm.Error
			if ok := errors.As(event.Error, &llmErr); ok {
				if llmErr.RetryAfter != 30 {
					t.Fatalf("got retry_after %v, want 30", llmErr.RetryAfter)
				}
				if !llmErr.Retryable {
					t.Fatal("rate limit should be retryable")
				}
			}
		}
	}
}
