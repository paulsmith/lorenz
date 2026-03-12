# Unified LLM Client Implementation Plan

> **For agentic workers:** REQUIRED: Use superpowers:subagent-driven-development (if subagents available) or superpowers:executing-plans to implement this plan. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a low-level unified LLM client in Go with an Anthropic adapter, streaming via `iter.Seq`, and middleware support.

**Architecture:** Single streaming dispatch path where `Complete()` accumulates `Stream()` events. Provider adapters implement only `Stream()`. Middleware wraps the stream pipeline. All packages under `internal/llm`.

**Tech Stack:** Go 1.24+, stdlib only. SSE parsing hand-rolled. `iter.Seq[StreamEvent]` for streaming.

**Design spec:** `docs/specs/2026-03-11-unified-llm-client-design.md`

---

## Chunk 1: Foundation

### Task 1: Initialize Go Module

**Files:**
- Create: `go.mod`
- Create: `internal/llm/doc.go`

- [ ] **Step 1: Initialize Go module**

Run: `go mod init github.com/paulsmith/attractor`

- [ ] **Step 2: Create package doc file**

Create `internal/llm/doc.go`:

```go
// Package llm provides a unified client for interacting with LLM providers.
package llm
```

- [ ] **Step 3: Verify it compiles**

Run: `go build ./...`
Expected: no errors

- [ ] **Step 4: Commit**

```bash
jj desc -m "Initialize Go module and llm package"
jj new
```

---

### Task 2: Core Types — Roles, ContentParts, Messages

**Files:**
- Create: `internal/llm/types.go`
- Create: `internal/llm/types_test.go`

- [ ] **Step 1: Write tests for message construction and text accessors**

Create `internal/llm/types_test.go`:

```go
package llm

import "testing"

func TestSystemMsg(t *testing.T) {
	m := SystemMsg("you are helpful")
	if m.Role != RoleSystem {
		t.Fatalf("got role %v, want RoleSystem", m.Role)
	}
	if len(m.Content) != 1 || m.Content[0].Kind != KindText {
		t.Fatal("expected single text content part")
	}
	if m.Content[0].Text != "you are helpful" {
		t.Fatalf("got %q", m.Content[0].Text)
	}
}

func TestUserMsg(t *testing.T) {
	m := UserMsg("hello")
	if m.Role != RoleUser {
		t.Fatalf("got role %v, want RoleUser", m.Role)
	}
	if m.Content[0].Text != "hello" {
		t.Fatalf("got %q", m.Content[0].Text)
	}
}

func TestAssistantMsg(t *testing.T) {
	m := AssistantMsg("world")
	if m.Role != RoleAssistant {
		t.Fatalf("got role %v, want RoleAssistant", m.Role)
	}
	if m.Content[0].Text != "world" {
		t.Fatalf("got %q", m.Content[0].Text)
	}
}

func TestToolResultMsg(t *testing.T) {
	m := ToolResultMsg("call_1", "72F sunny", false)
	if m.Role != RoleTool {
		t.Fatalf("got role %v, want RoleTool", m.Role)
	}
	if m.ToolCallID != "call_1" {
		t.Fatalf("got tool_call_id %q", m.ToolCallID)
	}
	tr := m.Content[0].ToolResult
	if tr == nil {
		t.Fatal("expected tool result content part")
	}
	if tr.Content != "72F sunny" || tr.IsError {
		t.Fatalf("unexpected tool result: %+v", tr)
	}
}

func TestToolResultMsgError(t *testing.T) {
	m := ToolResultMsg("call_2", "timeout", true)
	if !m.Content[0].ToolResult.IsError {
		t.Fatal("expected is_error=true")
	}
}

func TestMessageText(t *testing.T) {
	m := Message{
		Role: RoleAssistant,
		Content: []ContentPart{
			{Kind: KindThinking, Thinking: &ThinkingData{Text: "let me think"}},
			{Kind: KindText, Text: "hello "},
			{Kind: KindText, Text: "world"},
		},
	}
	got := m.Text()
	if got != "hello world" {
		t.Fatalf("got %q, want %q", got, "hello world")
	}
}

func TestMessageTextEmpty(t *testing.T) {
	m := Message{Role: RoleAssistant}
	if m.Text() != "" {
		t.Fatalf("expected empty string for no content")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/llm/...`
Expected: FAIL — types not defined yet

- [ ] **Step 3: Implement types**

Create `internal/llm/types.go`:

```go
package llm

import "encoding/json"

// Role identifies who produced a message.
type Role int

const (
	RoleSystem Role = iota
	RoleUser
	RoleAssistant
	RoleTool
	RoleDeveloper
)

// ContentKind is the discriminator for ContentPart's tagged union.
type ContentKind int

const (
	KindText ContentKind = iota
	KindImage
	KindToolCall
	KindToolResult
	KindThinking
	KindRedactedThinking
)

// ContentPart is a tagged union — the Kind field determines which data field is populated.
type ContentPart struct {
	Kind       ContentKind
	Text       string
	Image      *ImageData
	ToolCall   *ToolCallData
	ToolResult *ToolResultData
	Thinking   *ThinkingData
}

// Message is one turn in a conversation.
type Message struct {
	Role       Role
	Content    []ContentPart
	ToolCallID string // links tool-result messages to their call
}

// Text returns the concatenation of all text content parts.
func (m Message) Text() string {
	var s string
	for _, p := range m.Content {
		if p.Kind == KindText {
			s += p.Text
		}
	}
	return s
}

// ToolCalls returns all tool call content parts from the message.
func (m Message) ToolCalls() []ToolCallData {
	var calls []ToolCallData
	for _, p := range m.Content {
		if p.Kind == KindToolCall && p.ToolCall != nil {
			calls = append(calls, *p.ToolCall)
		}
	}
	return calls
}

// Reasoning returns concatenated thinking text from the message.
func (m Message) Reasoning() string {
	var s string
	for _, p := range m.Content {
		if p.Kind == KindThinking && p.Thinking != nil {
			s += p.Thinking.Text
		}
	}
	return s
}

// SystemMsg creates a system message with text content.
func SystemMsg(text string) Message {
	return Message{
		Role:    RoleSystem,
		Content: []ContentPart{{Kind: KindText, Text: text}},
	}
}

// UserMsg creates a user message with text content.
func UserMsg(text string) Message {
	return Message{
		Role:    RoleUser,
		Content: []ContentPart{{Kind: KindText, Text: text}},
	}
}

// AssistantMsg creates an assistant message with text content.
func AssistantMsg(text string) Message {
	return Message{
		Role:    RoleAssistant,
		Content: []ContentPart{{Kind: KindText, Text: text}},
	}
}

// ToolResultMsg creates a tool result message.
func ToolResultMsg(callID, content string, isError bool) Message {
	return Message{
		Role:       RoleTool,
		ToolCallID: callID,
		Content: []ContentPart{{
			Kind: KindToolResult,
			ToolResult: &ToolResultData{
				ToolCallID: callID,
				Content:    content,
				IsError:    isError,
			},
		}},
	}
}

// ImageData holds image content for multimodal messages.
type ImageData struct {
	URL       string // URL or local file path
	Data      []byte // raw image bytes (alternative to URL)
	MediaType string // e.g. "image/png"
}

// ToolCallData represents a model-initiated tool invocation.
type ToolCallData struct {
	ID        string          // unique identifier (provider-assigned)
	Name      string          // tool name
	Arguments json.RawMessage // raw JSON arguments
}

// ToolResultData represents the result of executing a tool call.
type ToolResultData struct {
	ToolCallID string // correlates to ToolCallData.ID
	Content    string
	IsError    bool
}

// ThinkingData represents model reasoning/thinking content.
type ThinkingData struct {
	Text      string
	Signature string // provider-specific signature for round-tripping
	Redacted  bool   // true for opaque redacted thinking blocks
}

// ToolDefinition describes a tool the model can invoke.
type ToolDefinition struct {
	Name        string
	Description string
	Parameters  json.RawMessage // JSON Schema
}

// ToolChoice controls whether and how the model uses tools.
type ToolChoice struct {
	Mode     string // "auto", "none", "required", "named"
	ToolName string // required when Mode is "named"
}

// Request is the input for Complete() and Stream().
type Request struct {
	Model           string
	Messages        []Message
	Provider        string // optional, uses default if empty
	Tools           []ToolDefinition
	ToolChoice      *ToolChoice
	Temperature     *float64
	MaxTokens       *int
	StopSequences   []string
	ReasoningEffort string // "low", "medium", "high"
	ProviderOptions map[string]any
}

// FinishReason indicates why generation stopped.
type FinishReason struct {
	Reason string // "stop", "length", "tool_calls", "content_filter", "error"
	Raw    string // provider's native string
}

// Usage tracks token counts.
type Usage struct {
	InputTokens      int
	OutputTokens     int
	TotalTokens      int
	ReasoningTokens  int
	CacheReadTokens  int
	CacheWriteTokens int
}

// Add returns a new Usage summing both operands.
func (u Usage) Add(other Usage) Usage {
	return Usage{
		InputTokens:      u.InputTokens + other.InputTokens,
		OutputTokens:     u.OutputTokens + other.OutputTokens,
		TotalTokens:      u.TotalTokens + other.TotalTokens,
		ReasoningTokens:  u.ReasoningTokens + other.ReasoningTokens,
		CacheReadTokens:  u.CacheReadTokens + other.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + other.CacheWriteTokens,
	}
}

// Response is the output of Complete().
type Response struct {
	ID           string
	Model        string
	Provider     string
	Message      Message
	FinishReason FinishReason
	Usage        Usage
	Raw          json.RawMessage
}

// Text returns concatenated text from the response message.
func (r *Response) Text() string {
	return r.Message.Text()
}

// ToolCalls returns tool calls from the response message.
func (r *Response) ToolCalls() []ToolCallData {
	return r.Message.ToolCalls()
}

// Reasoning returns concatenated thinking text from the response message.
func (r *Response) Reasoning() string {
	return r.Message.Reasoning()
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/llm/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add core types: Message, Request, Response, Usage"
jj new
```

---

### Task 3: Error Types

**Files:**
- Create: `internal/llm/errors.go`
- Create: `internal/llm/errors_test.go`

- [ ] **Step 1: Write tests for error construction and classification**

Create `internal/llm/errors_test.go`:

```go
package llm

import (
	"errors"
	"testing"
)

func TestErrorFromStatus(t *testing.T) {
	tests := []struct {
		status    int
		wantCode  ErrorCode
		wantRetry bool
	}{
		{401, ErrAuthentication, false},
		{403, ErrAccessDenied, false},
		{404, ErrNotFound, false},
		{400, ErrInvalidRequest, false},
		{422, ErrInvalidRequest, false},
		{413, ErrContextLength, false},
		{429, ErrRateLimit, true},
		{500, ErrServer, true},
		{502, ErrServer, true},
		{503, ErrServer, true},
		{504, ErrServer, true},
		{418, ErrServer, true}, // unknown defaults to retryable
	}
	for _, tt := range tests {
		e := ErrorFromStatus("anthropic", tt.status, []byte(`{"error":{"message":"test"}}`))
		if e.Code != tt.wantCode {
			t.Errorf("status %d: got code %v, want %v", tt.status, e.Code, tt.wantCode)
		}
		if e.Retryable != tt.wantRetry {
			t.Errorf("status %d: got retryable %v, want %v", tt.status, e.Retryable, tt.wantRetry)
		}
		if e.Provider != "anthropic" {
			t.Errorf("status %d: got provider %q", tt.status, e.Provider)
		}
	}
}

func TestErrorImplementsError(t *testing.T) {
	e := &Error{Code: ErrRateLimit, Message: "slow down"}
	var err error = e
	if err.Error() != "llm: slow down" {
		t.Fatalf("got %q", err.Error())
	}
}

func TestErrorUnwrap(t *testing.T) {
	cause := errors.New("connection reset")
	e := &Error{Code: ErrNetwork, Message: "failed", Cause: cause}
	if !errors.Is(e, cause) {
		t.Fatal("Unwrap should return cause")
	}
}

func TestErrorsAs(t *testing.T) {
	e := &Error{Code: ErrRateLimit, Message: "slow down"}
	var target *Error
	if !errors.As(e, &target) {
		t.Fatal("errors.As should match *Error")
	}
	if target.Code != ErrRateLimit {
		t.Fatalf("got code %v", target.Code)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/llm/...`
Expected: FAIL — error types not defined

- [ ] **Step 3: Implement error types**

Create `internal/llm/errors.go`:

```go
package llm

import (
	"encoding/json"
	"fmt"
)

// ErrorCode classifies the error.
type ErrorCode int

const (
	ErrAuthentication ErrorCode = iota
	ErrAccessDenied
	ErrNotFound
	ErrInvalidRequest
	ErrRateLimit
	ErrServer
	ErrContentFilter
	ErrContextLength
	ErrQuotaExceeded
	ErrTimeout
	ErrAborted
	ErrNetwork
	ErrStream
	ErrConfiguration
)

// Error is the single error type for all LLM client errors.
type Error struct {
	Code       ErrorCode
	Message    string
	Provider   string
	StatusCode int
	ProviderCode string // provider-specific error code
	Retryable  bool
	RetryAfter float64 // seconds, 0 if not set
	Raw        json.RawMessage
	Cause      error
}

func (e *Error) Error() string {
	return fmt.Sprintf("llm: %s", e.Message)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// ErrorFromStatus maps an HTTP status code and response body to an *Error.
func ErrorFromStatus(provider string, statusCode int, body []byte) *Error {
	msg := extractErrorMessage(body)

	code, retryable := classifyStatus(statusCode)

	return &Error{
		Code:       code,
		Message:    msg,
		Provider:   provider,
		StatusCode: statusCode,
		Retryable:  retryable,
		Raw:        json.RawMessage(body),
	}
}

func classifyStatus(status int) (ErrorCode, bool) {
	switch status {
	case 401:
		return ErrAuthentication, false
	case 403:
		return ErrAccessDenied, false
	case 404:
		return ErrNotFound, false
	case 400, 422:
		return ErrInvalidRequest, false
	case 413:
		return ErrContextLength, false
	case 429:
		return ErrRateLimit, true
	case 500, 502, 503, 504:
		return ErrServer, true
	case 408:
		return ErrTimeout, true
	default:
		return ErrServer, true // unknown defaults to retryable
	}
}

func extractErrorMessage(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error.Message != "" {
		return parsed.Error.Message
	}
	return "unknown error"
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/llm/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add error types with status code classification"
jj new
```

---

### Task 4: Stream Types and Accumulator

**Files:**
- Create: `internal/llm/stream.go`
- Create: `internal/llm/stream_test.go`

- [ ] **Step 1: Write tests for StreamAccumulator**

Create `internal/llm/stream_test.go`:

```go
package llm

import (
	"encoding/json"
	"testing"
)

func TestAccumulatorTextOnly(t *testing.T) {
	var acc StreamAccumulator

	acc.Process(StreamEvent{Type: EventStreamStart})
	acc.Process(StreamEvent{Type: EventTextStart})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: "hello "})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: "world"})
	acc.Process(StreamEvent{Type: EventTextEnd})
	acc.Process(StreamEvent{Type: EventFinish,
		FinishReason: &FinishReason{Reason: "stop", Raw: "end_turn"},
		Usage:        &Usage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15},
	})

	resp := acc.Response()
	if resp.Text() != "hello world" {
		t.Fatalf("got %q", resp.Text())
	}
	if resp.FinishReason.Reason != "stop" {
		t.Fatalf("got finish reason %q", resp.FinishReason.Reason)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Fatalf("got total tokens %d", resp.Usage.TotalTokens)
	}
}

func TestAccumulatorToolCall(t *testing.T) {
	var acc StreamAccumulator

	acc.Process(StreamEvent{Type: EventStreamStart})
	acc.Process(StreamEvent{Type: EventToolCallStart, ToolCall: &ToolCallData{
		ID:   "call_1",
		Name: "get_weather",
	}})
	acc.Process(StreamEvent{Type: EventToolCallDelta, Delta: `{"city":`})
	acc.Process(StreamEvent{Type: EventToolCallDelta, Delta: `"SF"}`})
	acc.Process(StreamEvent{Type: EventToolCallEnd})
	acc.Process(StreamEvent{Type: EventFinish,
		FinishReason: &FinishReason{Reason: "tool_calls", Raw: "tool_use"},
		Usage:        &Usage{InputTokens: 10, OutputTokens: 20, TotalTokens: 30},
	})

	resp := acc.Response()
	calls := resp.ToolCalls()
	if len(calls) != 1 {
		t.Fatalf("got %d tool calls", len(calls))
	}
	if calls[0].Name != "get_weather" {
		t.Fatalf("got tool name %q", calls[0].Name)
	}
	var args map[string]string
	if err := json.Unmarshal(calls[0].Arguments, &args); err != nil {
		t.Fatalf("unmarshal args: %v", err)
	}
	if args["city"] != "SF" {
		t.Fatalf("got city %q", args["city"])
	}
}

func TestAccumulatorThinking(t *testing.T) {
	var acc StreamAccumulator

	acc.Process(StreamEvent{Type: EventStreamStart})
	acc.Process(StreamEvent{Type: EventReasoningStart})
	acc.Process(StreamEvent{Type: EventReasoningDelta, ReasoningDelta: "let me think"})
	acc.Process(StreamEvent{Type: EventReasoningDelta, ReasoningDelta: " about this"})
	acc.Process(StreamEvent{Type: EventReasoningEnd})
	acc.Process(StreamEvent{Type: EventTextStart})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: "answer"})
	acc.Process(StreamEvent{Type: EventTextEnd})
	acc.Process(StreamEvent{Type: EventFinish,
		FinishReason: &FinishReason{Reason: "stop"},
		Usage:        &Usage{InputTokens: 5, OutputTokens: 10, TotalTokens: 15},
	})

	resp := acc.Response()
	if resp.Reasoning() != "let me think about this" {
		t.Fatalf("got reasoning %q", resp.Reasoning())
	}
	if resp.Text() != "answer" {
		t.Fatalf("got text %q", resp.Text())
	}
}

func TestAccumulatorMultipleTextSegments(t *testing.T) {
	var acc StreamAccumulator

	acc.Process(StreamEvent{Type: EventStreamStart})
	acc.Process(StreamEvent{Type: EventTextStart})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: "first"})
	acc.Process(StreamEvent{Type: EventTextEnd})
	acc.Process(StreamEvent{Type: EventTextStart})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: " second"})
	acc.Process(StreamEvent{Type: EventTextEnd})
	acc.Process(StreamEvent{Type: EventFinish,
		FinishReason: &FinishReason{Reason: "stop"},
		Usage:        &Usage{},
	})

	resp := acc.Response()
	if resp.Text() != "first second" {
		t.Fatalf("got %q", resp.Text())
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/llm/...`
Expected: FAIL — stream types not defined

- [ ] **Step 3: Implement stream types and accumulator**

Create `internal/llm/stream.go`:

```go
package llm

import "encoding/json"

// StreamEventType discriminates stream events.
type StreamEventType int

const (
	EventStreamStart StreamEventType = iota
	EventTextStart
	EventTextDelta
	EventTextEnd
	EventReasoningStart
	EventReasoningDelta
	EventReasoningEnd
	EventToolCallStart
	EventToolCallDelta
	EventToolCallEnd
	EventFinish
	EventError
)

// StreamEvent is a single event in a stream.
type StreamEvent struct {
	Type           StreamEventType
	Delta          string          // text or tool call argument delta
	ReasoningDelta string          // thinking delta
	ToolCall       *ToolCallData   // set on ToolCallStart/End
	FinishReason   *FinishReason   // set on Finish
	Usage          *Usage          // set on Finish
	Error          error           // set on Error
	Raw            json.RawMessage // raw provider event
}

// StreamAccumulator collects stream events into a Response.
type StreamAccumulator struct {
	parts        []ContentPart
	currentText  string
	currentReasoning string
	currentReasoningSignature string
	currentToolCall *ToolCallData
	currentToolArgs string
	finishReason FinishReason
	usage        Usage
	id           string
	model        string
	provider     string
}

// Process incorporates a stream event into the accumulator.
func (a *StreamAccumulator) Process(event StreamEvent) {
	switch event.Type {
	case EventTextStart:
		a.currentText = ""
	case EventTextDelta:
		a.currentText += event.Delta
	case EventTextEnd:
		a.parts = append(a.parts, ContentPart{
			Kind: KindText,
			Text: a.currentText,
		})
		a.currentText = ""
	case EventReasoningStart:
		a.currentReasoning = ""
		a.currentReasoningSignature = ""
	case EventReasoningDelta:
		a.currentReasoning += event.ReasoningDelta
	case EventReasoningEnd:
		a.parts = append(a.parts, ContentPart{
			Kind: KindThinking,
			Thinking: &ThinkingData{
				Text:      a.currentReasoning,
				Signature: a.currentReasoningSignature,
			},
		})
		a.currentReasoning = ""
	case EventToolCallStart:
		a.currentToolCall = event.ToolCall
		a.currentToolArgs = ""
	case EventToolCallDelta:
		a.currentToolArgs += event.Delta
	case EventToolCallEnd:
		if a.currentToolCall != nil {
			a.currentToolCall.Arguments = json.RawMessage(a.currentToolArgs)
			a.parts = append(a.parts, ContentPart{
				Kind:     KindToolCall,
				ToolCall: a.currentToolCall,
			})
		}
		a.currentToolCall = nil
		a.currentToolArgs = ""
	case EventFinish:
		if event.FinishReason != nil {
			a.finishReason = *event.FinishReason
		}
		if event.Usage != nil {
			a.usage = *event.Usage
		}
	}
}

// SetResponseMeta sets response-level metadata (ID, model, provider).
// Called by the adapter when processing message_start events.
func (a *StreamAccumulator) SetResponseMeta(id, model, provider string) {
	a.id = id
	a.model = model
	a.provider = provider
}

// SetReasoningSignature sets the signature for the current thinking block.
// Called by the adapter when processing signature_delta events.
func (a *StreamAccumulator) SetReasoningSignature(sig string) {
	a.currentReasoningSignature += sig
}

// Response returns the accumulated Response.
func (a *StreamAccumulator) Response() *Response {
	return &Response{
		ID:       a.id,
		Model:    a.model,
		Provider: a.provider,
		Message: Message{
			Role:    RoleAssistant,
			Content: a.parts,
		},
		FinishReason: a.finishReason,
		Usage:        a.usage,
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/llm/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add stream types and StreamAccumulator"
jj new
```

---

### Task 5: SSE Parser

**Files:**
- Create: `internal/llm/sse.go`
- Create: `internal/llm/sse_test.go`

- [ ] **Step 1: Write tests for SSE parsing**

Create `internal/llm/sse_test.go`:

```go
package llm

import (
	"context"
	"strings"
	"testing"
)

func collectSSE(t *testing.T, input string) []SSEEvent {
	t.Helper()
	var events []SSEEvent
	for event := range ParseSSE(context.Background(), strings.NewReader(input)) {
		events = append(events, event)
	}
	return events
}

func TestParseSSEBasic(t *testing.T) {
	input := "event: message_start\ndata: {\"type\":\"message_start\"}\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Event != "message_start" {
		t.Fatalf("got event %q", events[0].Event)
	}
	if events[0].Data != `{"type":"message_start"}` {
		t.Fatalf("got data %q", events[0].Data)
	}
}

func TestParseSSEMultipleEvents(t *testing.T) {
	input := "event: a\ndata: 1\n\nevent: b\ndata: 2\n\n"
	events := collectSSE(t, input)
	if len(events) != 2 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Event != "a" || events[0].Data != "1" {
		t.Fatalf("event 0: %+v", events[0])
	}
	if events[1].Event != "b" || events[1].Data != "2" {
		t.Fatalf("event 1: %+v", events[1])
	}
}

func TestParseSSEMultiLineData(t *testing.T) {
	input := "event: x\ndata: line1\ndata: line2\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Data != "line1\nline2" {
		t.Fatalf("got data %q", events[0].Data)
	}
}

func TestParseSSECommentIgnored(t *testing.T) {
	input := ": comment\nevent: x\ndata: y\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Event != "x" {
		t.Fatalf("got event %q", events[0].Event)
	}
}

func TestParseSSEDataOnly(t *testing.T) {
	input := "data: hello\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Event != "" {
		t.Fatalf("got event %q, want empty", events[0].Event)
	}
	if events[0].Data != "hello" {
		t.Fatalf("got data %q", events[0].Data)
	}
}

func TestParseSSECancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var events []SSEEvent
	for event := range ParseSSE(ctx, strings.NewReader("event: x\ndata: y\n\n")) {
		events = append(events, event)
	}
	// Should produce zero or partial events when context is cancelled
	// (exact behavior depends on timing, just verify no panic)
}

func TestParseSSEEmptyLines(t *testing.T) {
	input := "\n\nevent: x\ndata: y\n\n\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/llm/...`
Expected: FAIL — SSE types not defined

- [ ] **Step 3: Implement SSE parser**

Create `internal/llm/sse.go`:

```go
package llm

import (
	"bufio"
	"context"
	"io"
	"iter"
	"strings"
)

// SSEEvent represents a single server-sent event.
type SSEEvent struct {
	Event string // event type (from "event:" line)
	Data  string // payload (from "data:" lines, joined by newlines)
}

// ParseSSE reads from r and yields SSE events.
// Handles event/data lines, multi-line data, comment lines, and blank line delimiters.
func ParseSSE(ctx context.Context, r io.Reader) iter.Seq[SSEEvent] {
	return func(yield func(SSEEvent) bool) {
		scanner := bufio.NewScanner(r)
		var event SSEEvent
		var hasData bool

		for scanner.Scan() {
			if ctx.Err() != nil {
				return
			}

			line := scanner.Text()

			// Blank line = event boundary
			if line == "" {
				if hasData {
					if !yield(event) {
						return
					}
				}
				event = SSEEvent{}
				hasData = false
				continue
			}

			// Comment line
			if strings.HasPrefix(line, ":") {
				continue
			}

			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ") // SSE spec: strip single leading space

			switch field {
			case "event":
				event.Event = value
			case "data":
				if hasData && event.Data != "" {
					event.Data += "\n"
				}
				event.Data += value
				hasData = true
			case "retry":
				// Ignored — reconnection is not our concern
			}
		}

		// Handle case where stream ends without trailing blank line
		if hasData {
			yield(event)
		}
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/llm/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add SSE parser"
jj new
```

---

## Chunk 2: Client and Anthropic Adapter

### Task 6: Client, Provider Interface, Middleware

**Files:**
- Create: `internal/llm/client.go`
- Create: `internal/llm/client_test.go`

- [ ] **Step 1: Write tests for client routing and middleware**

Create `internal/llm/client_test.go`:

```go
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
		{Type: EventTextDelta, Delta: "from-a"},
		{Type: EventFinish, FinishReason: &FinishReason{Reason: "stop"}, Usage: &Usage{}},
	}}
	p2 := &fakeProvider{name: "b", events: []StreamEvent{
		{Type: EventTextDelta, Delta: "from-b"},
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/llm/...`
Expected: FAIL — Client not defined

- [ ] **Step 3: Implement client**

Create `internal/llm/client.go`:

```go
package llm

import (
	"context"
	"iter"
)

// Provider is the interface each adapter implements.
type Provider interface {
	Name() string
	Stream(ctx context.Context, req *Request) iter.Seq[StreamEvent]
}

// StreamFunc is the signature for the stream dispatch chain.
type StreamFunc func(ctx context.Context, req *Request) iter.Seq[StreamEvent]

// Middleware wraps the stream dispatch.
type Middleware func(ctx context.Context, req *Request, next StreamFunc) iter.Seq[StreamEvent]

// Client routes requests to provider adapters through a middleware chain.
type Client struct {
	providers       map[string]Provider
	defaultProvider string
	middleware      []Middleware
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithProvider registers a provider adapter.
func WithProvider(name string, p Provider) ClientOption {
	return func(c *Client) {
		c.providers[name] = p
	}
}

// WithDefaultProvider sets the default provider name.
func WithDefaultProvider(name string) ClientOption {
	return func(c *Client) {
		c.defaultProvider = name
	}
}

// WithMiddleware appends middleware to the chain.
func WithMiddleware(m ...Middleware) ClientOption {
	return func(c *Client) {
		c.middleware = append(c.middleware, m...)
	}
}

// NewClient creates a Client with the given options.
func NewClient(opts ...ClientOption) *Client {
	c := &Client{
		providers: make(map[string]Provider),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Stream dispatches a request through middleware to the resolved provider.
func (c *Client) Stream(ctx context.Context, req *Request) iter.Seq[StreamEvent] {
	provider, err := c.resolveProvider(req.Provider)
	if err != nil {
		return func(yield func(StreamEvent) bool) {
			yield(StreamEvent{Type: EventError, Error: err})
		}
	}

	// Build the dispatch chain: innermost is the provider, wrapped by middleware
	var dispatch StreamFunc = provider.Stream

	// Apply middleware in reverse order so first registered runs first on request
	for i := len(c.middleware) - 1; i >= 0; i-- {
		mw := c.middleware[i]
		next := dispatch
		dispatch = func(ctx context.Context, req *Request) iter.Seq[StreamEvent] {
			return mw(ctx, req, next)
		}
	}

	return dispatch(ctx, req)
}

// Complete sends a request and blocks until the full response is available.
func (c *Client) Complete(ctx context.Context, req *Request) (*Response, error) {
	var acc StreamAccumulator
	for event := range c.Stream(ctx, req) {
		if event.Type == EventError {
			return nil, event.Error
		}
		acc.Process(event)
	}
	return acc.Response(), nil
}

func (c *Client) resolveProvider(name string) (Provider, error) {
	if name == "" {
		name = c.defaultProvider
	}
	if name == "" {
		return nil, &Error{
			Code:    ErrConfiguration,
			Message: "no provider specified and no default configured",
		}
	}
	p, ok := c.providers[name]
	if !ok {
		return nil, &Error{
			Code:    ErrConfiguration,
			Message: "unknown provider: " + name,
		}
	}
	return p, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/llm/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add Client with provider routing and middleware"
jj new
```

---

### Task 7: Anthropic Request Translation

**Files:**
- Create: `internal/llm/anthropic/translate.go`
- Create: `internal/llm/anthropic/translate_test.go`

This task builds the request translation: unified `llm.Request` → Anthropic Messages API JSON body. The response/streaming translation is in Task 8.

- [ ] **Step 1: Write tests for request translation**

Create `internal/llm/anthropic/translate_test.go`:

```go
package anthropic

import (
	"encoding/json"
	"testing"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestTranslateSimpleRequest(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.SystemMsg("be helpful"),
			llm.UserMsg("hello"),
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if body.Model != "claude-opus-4-6" {
		t.Fatalf("got model %q", body.Model)
	}
	if body.MaxTokens != 4096 {
		t.Fatalf("got max_tokens %d", body.MaxTokens)
	}
	// System should be extracted, not in messages
	if len(body.System) == 0 {
		t.Fatal("expected system content")
	}
	if body.System[0].Text != "be helpful" {
		t.Fatalf("got system text %q", body.System[0].Text)
	}
	// Messages should only have the user message
	if len(body.Messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(body.Messages))
	}
	if body.Messages[0].Role != "user" {
		t.Fatalf("got role %q", body.Messages[0].Role)
	}
}

func TestTranslateMaxTokensFromRequest(t *testing.T) {
	maxTok := 8192
	req := &llm.Request{
		Model:     "claude-opus-4-6",
		Messages:  []llm.Message{llm.UserMsg("hi")},
		MaxTokens: &maxTok,
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if body.MaxTokens != 8192 {
		t.Fatalf("got max_tokens %d", body.MaxTokens)
	}
}

func TestTranslateAlternation(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.UserMsg("a"),
			llm.UserMsg("b"),
			llm.AssistantMsg("c"),
			llm.AssistantMsg("d"),
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	// Consecutive same-role messages should be merged
	if len(body.Messages) != 2 {
		t.Fatalf("got %d messages, want 2 (merged)", len(body.Messages))
	}
	if body.Messages[0].Role != "user" {
		t.Fatalf("msg 0 role: %q", body.Messages[0].Role)
	}
	if len(body.Messages[0].Content) != 2 {
		t.Fatalf("msg 0 content parts: %d, want 2", len(body.Messages[0].Content))
	}
}

func TestTranslateToolDefinitions(t *testing.T) {
	req := &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("weather?")},
		Tools: []llm.ToolDefinition{{
			Name:        "get_weather",
			Description: "Get weather",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`),
		}},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Tools) != 1 {
		t.Fatalf("got %d tools", len(body.Tools))
	}
	if body.Tools[0].Name != "get_weather" {
		t.Fatalf("got tool name %q", body.Tools[0].Name)
	}
}

func TestTranslateToolChoice(t *testing.T) {
	tests := []struct {
		mode     string
		toolName string
		wantType string
	}{
		{"auto", "", "auto"},
		{"required", "", "any"},
		{"named", "get_weather", "tool"},
	}
	for _, tt := range tests {
		req := &llm.Request{
			Model:    "claude-opus-4-6",
			Messages: []llm.Message{llm.UserMsg("hi")},
			Tools:    []llm.ToolDefinition{{Name: "get_weather"}},
			ToolChoice: &llm.ToolChoice{
				Mode:     tt.mode,
				ToolName: tt.toolName,
			},
		}
		body, err := translateRequest(req, 4096, true)
		if err != nil {
			t.Fatal(err)
		}
		if body.ToolChoice == nil {
			t.Fatalf("mode %q: tool_choice is nil", tt.mode)
		}
		if body.ToolChoice.Type != tt.wantType {
			t.Fatalf("mode %q: got type %q, want %q", tt.mode, body.ToolChoice.Type, tt.wantType)
		}
	}
}

func TestTranslateToolChoiceNoneOmitsTools(t *testing.T) {
	req := &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hi")},
		Tools:    []llm.ToolDefinition{{Name: "get_weather"}},
		ToolChoice: &llm.ToolChoice{
			Mode: "none",
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Tools) != 0 {
		t.Fatalf("tool_choice=none should omit tools, got %d", len(body.Tools))
	}
	if body.ToolChoice != nil {
		t.Fatal("tool_choice should be nil when mode is none")
	}
}

func TestTranslateCacheControlInjection(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.SystemMsg("system prompt"),
			llm.UserMsg("hello"),
		},
		Tools: []llm.ToolDefinition{
			{Name: "tool1", Description: "first"},
			{Name: "tool2", Description: "second"},
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	// Last system block should have cache_control
	lastSys := body.System[len(body.System)-1]
	if lastSys.CacheControl == nil {
		t.Fatal("last system block should have cache_control")
	}
	// Last tool should have cache_control
	lastTool := body.Tools[len(body.Tools)-1]
	if lastTool.CacheControl == nil {
		t.Fatal("last tool should have cache_control")
	}
}

func TestTranslateCacheControlDisabled(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.SystemMsg("system prompt"),
			llm.UserMsg("hello"),
		},
	}
	body, err := translateRequest(req, 4096, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range body.System {
		if s.CacheControl != nil {
			t.Fatal("cache_control should not be set when auto_cache=false")
		}
	}
}

func TestTranslateToolResult(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.UserMsg("weather?"),
			{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{{
					Kind: llm.KindToolCall,
					ToolCall: &llm.ToolCallData{
						ID:        "call_1",
						Name:      "get_weather",
						Arguments: json.RawMessage(`{"city":"SF"}`),
					},
				}},
			},
			llm.ToolResultMsg("call_1", "72F sunny", false),
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	// Tool result should be in a user message (Anthropic requirement)
	if len(body.Messages) < 2 {
		t.Fatalf("got %d messages", len(body.Messages))
	}
	toolMsg := body.Messages[len(body.Messages)-1]
	if toolMsg.Role != "user" {
		t.Fatalf("tool result message role: %q, want user", toolMsg.Role)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/llm/anthropic/...`
Expected: FAIL — translateRequest not defined

- [ ] **Step 3: Implement request translation**

Create `internal/llm/anthropic/translate.go`:

```go
package anthropic

import (
	"encoding/base64"
	"encoding/json"

	"github.com/paulsmith/attractor/internal/llm"
)

// apiRequest is the Anthropic Messages API request body.
type apiRequest struct {
	Model      string            `json:"model"`
	Messages   []apiMessage      `json:"messages"`
	System     []apiContentBlock `json:"system,omitempty"`
	MaxTokens  int               `json:"max_tokens"`
	Tools      []apiTool         `json:"tools,omitempty"`
	ToolChoice *apiToolChoice    `json:"tool_choice,omitempty"`

	Temperature     *float64 `json:"temperature,omitempty"`
	StopSequences   []string `json:"stop_sequences,omitempty"`
	Stream          bool     `json:"stream"`
}

type apiMessage struct {
	Role    string            `json:"role"`
	Content []apiContentBlock `json:"content"`
}

type apiContentBlock struct {
	Type string `json:"type"`

	// text block
	Text string `json:"text,omitempty"`

	// image block
	Source *apiImageSource `json:"source,omitempty"`

	// tool_use block
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result block
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   any    `json:"content,omitempty"` // string or []apiContentBlock
	IsError   bool   `json:"is_error,omitempty"`

	// thinking block
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`

	// redacted_thinking block
	Data string `json:"data,omitempty"`

	// cache control
	CacheControl *apiCacheControl `json:"cache_control,omitempty"`
}

type apiImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type apiCacheControl struct {
	Type string `json:"type"`
}

type apiTool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"input_schema"`
	CacheControl *apiCacheControl `json:"cache_control,omitempty"`
}

type apiToolChoice struct {
	Type string `json:"type"`          // "auto", "any", "tool"
	Name string `json:"name,omitempty"` // for type="tool"
}

// translateRequest converts a unified Request to an Anthropic API request body.
// defaultMaxTokens is used when req.MaxTokens is nil.
// autoCache controls whether cache_control breakpoints are injected.
func translateRequest(req *llm.Request, defaultMaxTokens int, autoCache bool) (*apiRequest, error) {
	body := &apiRequest{
		Model:  req.Model,
		Stream: true, // always stream
	}

	// Max tokens
	if req.MaxTokens != nil {
		body.MaxTokens = *req.MaxTokens
	} else {
		body.MaxTokens = defaultMaxTokens
	}

	// Temperature
	body.Temperature = req.Temperature

	// Stop sequences
	body.StopSequences = req.StopSequences

	// Extract system messages and translate remaining messages
	var systemParts []apiContentBlock
	var messages []llm.Message

	for _, msg := range req.Messages {
		switch msg.Role {
		case llm.RoleSystem, llm.RoleDeveloper:
			for _, p := range msg.Content {
				systemParts = append(systemParts, translateContentPart(p))
			}
		default:
			messages = append(messages, msg)
		}
	}

	body.System = systemParts

	// Translate and merge messages for strict alternation
	body.Messages = translateAndMergeMessages(messages)

	// Tools (skip if tool_choice is "none")
	isNone := req.ToolChoice != nil && req.ToolChoice.Mode == "none"
	if !isNone && len(req.Tools) > 0 {
		for _, tool := range req.Tools {
			body.Tools = append(body.Tools, apiTool{
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: tool.Parameters,
			})
		}
	}

	// Tool choice
	if req.ToolChoice != nil && !isNone {
		body.ToolChoice = translateToolChoice(req.ToolChoice)
	}

	// Auto-cache injection
	if autoCache {
		injectCacheControl(body)
	}

	return body, nil
}

func translateContentPart(p llm.ContentPart) apiContentBlock {
	switch p.Kind {
	case llm.KindText:
		return apiContentBlock{Type: "text", Text: p.Text}
	case llm.KindImage:
		block := apiContentBlock{Type: "image"}
		if p.Image != nil {
			if p.Image.URL != "" {
				block.Source = &apiImageSource{Type: "url", URL: p.Image.URL}
			} else if p.Image.Data != nil {
				mediaType := p.Image.MediaType
				if mediaType == "" {
					mediaType = "image/png"
				}
				block.Source = &apiImageSource{
					Type:      "base64",
					MediaType: mediaType,
					Data:      base64.StdEncoding.EncodeToString(p.Image.Data),
				}
			}
		}
		return block
	case llm.KindToolCall:
		if p.ToolCall != nil {
			return apiContentBlock{
				Type:  "tool_use",
				ID:    p.ToolCall.ID,
				Name:  p.ToolCall.Name,
				Input: p.ToolCall.Arguments,
			}
		}
	case llm.KindToolResult:
		if p.ToolResult != nil {
			return apiContentBlock{
				Type:      "tool_result",
				ToolUseID: p.ToolResult.ToolCallID,
				Content:   p.ToolResult.Content,
				IsError:   p.ToolResult.IsError,
			}
		}
	case llm.KindThinking:
		if p.Thinking != nil {
			return apiContentBlock{
				Type:      "thinking",
				Thinking:  p.Thinking.Text,
				Signature: p.Thinking.Signature,
			}
		}
	case llm.KindRedactedThinking:
		if p.Thinking != nil {
			return apiContentBlock{
				Type: "redacted_thinking",
				Data: p.Thinking.Text,
			}
		}
	}
	return apiContentBlock{Type: "text"}
}

func translateAndMergeMessages(msgs []llm.Message) []apiMessage {
	if len(msgs) == 0 {
		return nil
	}

	var result []apiMessage

	for _, msg := range msgs {
		role := translateRole(msg.Role)
		var blocks []apiContentBlock

		for _, p := range msg.Content {
			blocks = append(blocks, translateContentPart(p))
		}

		// Merge with previous message if same role (strict alternation)
		if len(result) > 0 && result[len(result)-1].Role == role {
			result[len(result)-1].Content = append(result[len(result)-1].Content, blocks...)
		} else {
			result = append(result, apiMessage{Role: role, Content: blocks})
		}
	}

	return result
}

func translateRole(role llm.Role) string {
	switch role {
	case llm.RoleUser, llm.RoleTool:
		return "user"
	case llm.RoleAssistant:
		return "assistant"
	default:
		return "user"
	}
}

func translateToolChoice(tc *llm.ToolChoice) *apiToolChoice {
	switch tc.Mode {
	case "auto":
		return &apiToolChoice{Type: "auto"}
	case "required":
		return &apiToolChoice{Type: "any"}
	case "named":
		return &apiToolChoice{Type: "tool", Name: tc.ToolName}
	default:
		return &apiToolChoice{Type: "auto"}
	}
}

func injectCacheControl(body *apiRequest) {
	cc := &apiCacheControl{Type: "ephemeral"}

	// Last system block
	if len(body.System) > 0 {
		body.System[len(body.System)-1].CacheControl = cc
	}

	// Last tool
	if len(body.Tools) > 0 {
		body.Tools[len(body.Tools)-1].CacheControl = cc
	}

	// Last message in conversation prefix (second-to-last message,
	// or last message if it's a user message with tool results)
	if len(body.Messages) > 1 {
		idx := len(body.Messages) - 2
		lastContent := body.Messages[idx].Content
		if len(lastContent) > 0 {
			lastContent[len(lastContent)-1].CacheControl = cc
		}
	}
}
```

**Note:** The `translateContentPart` function has an inline import that won't compile. Fix it:

Move `"encoding/base64"` to the file-level import block. The implementation above is pseudo-code for the image handling path — the actual file should have proper imports.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/llm/anthropic/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add Anthropic request translation with auto-caching"
jj new
```

---

### Task 8: Anthropic Adapter (SSE Streaming)

**Files:**
- Create: `internal/llm/anthropic/adapter.go`
- Create: `internal/llm/anthropic/adapter_test.go`

This task builds the adapter that implements `llm.Provider` and translates Anthropic SSE events into `llm.StreamEvent`.

- [ ] **Step 1: Write tests for SSE event translation**

Create `internal/llm/anthropic/adapter_test.go`:

```go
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/llm/anthropic/...`
Expected: FAIL — adapter not defined

- [ ] **Step 3: Implement the adapter**

Create `internal/llm/anthropic/adapter.go`:

```go
package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strconv"

	"github.com/paulsmith/attractor/internal/llm"
)

const (
	defaultBaseURL   = "https://api.anthropic.com"
	defaultMaxTokens = 4096
	apiVersion       = "2023-06-01"
)

// Adapter implements llm.Provider for the Anthropic Messages API.
type Adapter struct {
	apiKey      string
	baseURL     string
	maxTokens   int
	autoCache   bool
	httpClient  *http.Client
}

// Option configures an Adapter.
type Option func(*Adapter)

// WithBaseURL overrides the API base URL.
func WithBaseURL(url string) Option {
	return func(a *Adapter) { a.baseURL = url }
}

// WithMaxTokens sets the default max_tokens when not specified on the request.
func WithMaxTokens(n int) Option {
	return func(a *Adapter) { a.maxTokens = n }
}

// New creates an Anthropic adapter.
func New(apiKey string, opts ...Option) *Adapter {
	a := &Adapter{
		apiKey:     apiKey,
		baseURL:    defaultBaseURL,
		maxTokens:  defaultMaxTokens,
		autoCache:  true,
		httpClient: http.DefaultClient,
	}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// Name returns the provider name.
func (a *Adapter) Name() string { return "anthropic" }

// Stream sends a request to the Anthropic Messages API and yields stream events.
func (a *Adapter) Stream(ctx context.Context, req *llm.Request) iter.Seq[llm.StreamEvent] {
	return func(yield func(llm.StreamEvent) bool) {
		// Check for auto_cache override in provider options
		autoCache := a.autoCache
		if opts, ok := req.ProviderOptions["anthropic"].(map[string]any); ok {
			if ac, ok := opts["auto_cache"].(bool); ok {
				autoCache = ac
			}
		}

		body, err := translateRequest(req, a.maxTokens, autoCache)
		if err != nil {
			yield(llm.StreamEvent{
				Type:  llm.EventError,
				Error: &llm.Error{Code: llm.ErrInvalidRequest, Message: err.Error(), Provider: "anthropic"},
			})
			return
		}

		jsonBody, err := json.Marshal(body)
		if err != nil {
			yield(llm.StreamEvent{
				Type:  llm.EventError,
				Error: &llm.Error{Code: llm.ErrInvalidRequest, Message: err.Error(), Provider: "anthropic"},
			})
			return
		}

		httpReq, err := http.NewRequestWithContext(ctx, "POST", a.baseURL+"/v1/messages", bytes.NewReader(jsonBody))
		if err != nil {
			yield(llm.StreamEvent{
				Type:  llm.EventError,
				Error: &llm.Error{Code: llm.ErrNetwork, Message: err.Error(), Provider: "anthropic"},
			})
			return
		}

		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("x-api-key", a.apiKey)
		httpReq.Header.Set("anthropic-version", apiVersion)

		resp, err := a.httpClient.Do(httpReq)
		if err != nil {
			yield(llm.StreamEvent{
				Type:  llm.EventError,
				Error: &llm.Error{Code: llm.ErrNetwork, Message: err.Error(), Provider: "anthropic", Cause: err},
			})
			return
		}
		defer resp.Body.Close()

		// Handle HTTP errors
		if resp.StatusCode != 200 {
			respBody, _ := io.ReadAll(resp.Body)
			e := llm.ErrorFromStatus("anthropic", resp.StatusCode, respBody)
			// Extract Retry-After header
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if seconds, err := strconv.ParseFloat(ra, 64); err == nil {
					e.RetryAfter = seconds
				}
			}
			yield(llm.StreamEvent{Type: llm.EventError, Error: e})
			return
		}

		// Parse SSE stream and translate to llm.StreamEvent
		a.processSSE(resp.Body, ctx, yield)
	}
}

func (a *Adapter) processSSE(body io.Reader, ctx context.Context, yield func(llm.StreamEvent) bool) {
	var inputTokens int
	var outputTokens int
	var stopReason string
	var blockTypes []string // tracks content block type by index

	for sse := range llm.ParseSSE(ctx, body) {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(sse.Data), &raw); err != nil {
			continue
		}

		var eventType string
		json.Unmarshal(raw["type"], &eventType)

		switch eventType {
		case "ping":
			continue

		case "message_start":
			var msg struct {
				Message struct {
					ID    string `json:"id"`
					Model string `json:"model"`
					Usage struct {
						InputTokens int `json:"input_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			json.Unmarshal([]byte(sse.Data), &msg)
			inputTokens = msg.Message.Usage.InputTokens
			if !yield(llm.StreamEvent{
				Type: llm.EventStreamStart,
				Raw:  json.RawMessage(sse.Data),
			}) {
				return
			}

		case "content_block_start":
			var block struct {
				ContentBlock struct {
					Type string `json:"type"`
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"content_block"`
			}
			json.Unmarshal([]byte(sse.Data), &block)
			blockTypes = append(blockTypes, block.ContentBlock.Type)

			switch block.ContentBlock.Type {
			case "text":
				if !yield(llm.StreamEvent{Type: llm.EventTextStart, Raw: json.RawMessage(sse.Data)}) {
					return
				}
			case "tool_use":
				if !yield(llm.StreamEvent{
					Type: llm.EventToolCallStart,
					ToolCall: &llm.ToolCallData{
						ID:   block.ContentBlock.ID,
						Name: block.ContentBlock.Name,
					},
					Raw: json.RawMessage(sse.Data),
				}) {
					return
				}
			case "thinking":
				if !yield(llm.StreamEvent{Type: llm.EventReasoningStart, Raw: json.RawMessage(sse.Data)}) {
					return
				}
			case "redacted_thinking":
				if !yield(llm.StreamEvent{Type: llm.EventReasoningStart, Raw: json.RawMessage(sse.Data)}) {
					return
				}
			}

		case "content_block_delta":
			var delta struct {
				Delta struct {
					Type        string `json:"type"`
					Text        string `json:"text"`
					PartialJSON string `json:"partial_json"`
					Thinking    string `json:"thinking"`
					Signature   string `json:"signature"`
				} `json:"delta"`
			}
			json.Unmarshal([]byte(sse.Data), &delta)

			switch delta.Delta.Type {
			case "text_delta":
				if !yield(llm.StreamEvent{
					Type:  llm.EventTextDelta,
					Delta: delta.Delta.Text,
					Raw:   json.RawMessage(sse.Data),
				}) {
					return
				}
			case "input_json_delta":
				if !yield(llm.StreamEvent{
					Type:  llm.EventToolCallDelta,
					Delta: delta.Delta.PartialJSON,
					Raw:   json.RawMessage(sse.Data),
				}) {
					return
				}
			case "thinking_delta":
				if !yield(llm.StreamEvent{
					Type:           llm.EventReasoningDelta,
					ReasoningDelta: delta.Delta.Thinking,
					Raw:            json.RawMessage(sse.Data),
				}) {
					return
				}
			case "signature_delta":
				// Emit as reasoning delta so the accumulator can capture it
				// via SetReasoningSignature. The ReasoningDelta is empty (no text),
				// but the raw event carries the signature data.
				if !yield(llm.StreamEvent{
					Type: llm.EventReasoningDelta,
					Raw:  json.RawMessage(sse.Data),
				}) {
					return
				}
			}

		case "content_block_stop":
			var stopBlock struct {
				Index int `json:"index"`
			}
			json.Unmarshal([]byte(sse.Data), &stopBlock)

			if stopBlock.Index < len(blockTypes) {
				switch blockTypes[stopBlock.Index] {
				case "text":
					if !yield(llm.StreamEvent{Type: llm.EventTextEnd, Raw: json.RawMessage(sse.Data)}) {
						return
					}
				case "tool_use":
					if !yield(llm.StreamEvent{Type: llm.EventToolCallEnd, Raw: json.RawMessage(sse.Data)}) {
						return
					}
				case "thinking", "redacted_thinking":
					if !yield(llm.StreamEvent{Type: llm.EventReasoningEnd, Raw: json.RawMessage(sse.Data)}) {
						return
					}
				}
			}

		case "message_delta":
			var md struct {
				Delta struct {
					StopReason string `json:"stop_reason"`
				} `json:"delta"`
				Usage struct {
					OutputTokens int `json:"output_tokens"`
				} `json:"usage"`
			}
			json.Unmarshal([]byte(sse.Data), &md)
			outputTokens = md.Usage.OutputTokens // cumulative, not incremental
			stopReason = md.Delta.StopReason

		case "message_stop":
			if !yield(llm.StreamEvent{
				Type:         llm.EventFinish,
				FinishReason: mapStopReason(stopReason),
				Usage: &llm.Usage{
					InputTokens:  inputTokens,
					OutputTokens: outputTokens,
					TotalTokens:  inputTokens + outputTokens,
				},
				Raw: json.RawMessage(sse.Data),
			}) {
				return
			}

		case "error":
			var errData struct {
				Error struct {
					Type    string `json:"type"`
					Message string `json:"message"`
				} `json:"error"`
			}
			json.Unmarshal([]byte(sse.Data), &errData)
			yield(llm.StreamEvent{
				Type: llm.EventError,
				Error: &llm.Error{
					Code:     llm.ErrServer,
					Message:  errData.Error.Message,
					Provider: "anthropic",
				},
			})
			return
		}
	}
}

// mapStopReason translates Anthropic's stop_reason to a unified FinishReason.
func mapStopReason(reason string) *llm.FinishReason {
	unified := "stop"
	switch reason {
	case "end_turn", "stop_sequence":
		unified = "stop"
	case "max_tokens":
		unified = "length"
	case "tool_use":
		unified = "tool_calls"
	}
	return &llm.FinishReason{Reason: unified, Raw: reason}
}

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/llm/anthropic/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add Anthropic adapter with SSE streaming"
jj new
```

---

### Task 9: Integration Wiring and Smoke Test

**Files:**
- Create: `cmd/llm-smoke/main.go`

This task creates a minimal CLI smoke test that can be run with a real Anthropic API key.

- [ ] **Step 1: Create smoke test binary**

Create `cmd/llm-smoke/main.go`:

```go
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/paulsmith/attractor/internal/llm"
	"github.com/paulsmith/attractor/internal/llm/anthropic"
)

func main() {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "ANTHROPIC_API_KEY not set")
		os.Exit(1)
	}

	client := llm.NewClient(
		llm.WithProvider("anthropic", anthropic.New(apiKey)),
		llm.WithDefaultProvider("anthropic"),
	)

	fmt.Println("--- Streaming test ---")
	for event := range client.Stream(context.Background(), &llm.Request{
		Model:    "claude-sonnet-4-5-20250514",
		Messages: []llm.Message{llm.UserMsg("Say hello in exactly one sentence.")},
	}) {
		switch event.Type {
		case llm.EventTextDelta:
			fmt.Print(event.Delta)
		case llm.EventFinish:
			fmt.Printf("\n\n--- Done: %d input, %d output tokens ---\n",
				event.Usage.InputTokens, event.Usage.OutputTokens)
		case llm.EventError:
			fmt.Fprintf(os.Stderr, "\nError: %v\n", event.Error)
			os.Exit(1)
		}
	}

	fmt.Println("\n--- Complete test ---")
	resp, err := client.Complete(context.Background(), &llm.Request{
		Model:    "claude-sonnet-4-5-20250514",
		Messages: []llm.Message{llm.UserMsg("What is 2+2? Answer with just the number.")},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Response: %s\n", resp.Text())
	fmt.Printf("Usage: %d input, %d output tokens\n", resp.Usage.InputTokens, resp.Usage.OutputTokens)
}
```

- [ ] **Step 3: Verify it compiles**

Run: `go build ./...`
Expected: no errors

- [ ] **Step 4: Run smoke test with real API key**

Run: `ANTHROPIC_API_KEY=$ANTHROPIC_API_KEY go run ./cmd/llm-smoke/`
Expected: streamed text output, token counts, no errors

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add FromEnv wiring and smoke test CLI"
jj new
```

---

## Chunk 3: Cleanup and Polish

### Task 10: Fix All Known Issues from Implementation

After implementing Tasks 1-9, there will likely be compilation errors, test failures, or missing pieces discovered during implementation. This task is a catch-all for fixing them.

- [ ] **Step 1: Run full test suite**

Run: `go test ./...`
Fix any failures.

- [ ] **Step 2: Run go vet**

Run: `go vet ./...`
Fix any warnings.

- [ ] **Step 3: Verify smoke test works end-to-end**

Run: `ANTHROPIC_API_KEY=$ANTHROPIC_API_KEY go run ./cmd/llm-smoke/`
Expected: successful output

- [ ] **Step 4: Commit fixes**

```bash
jj desc -m "Fix issues found during integration testing"
jj new
```

---

### Task 11: Add Makefile

**Files:**
- Create: `Makefile`

- [ ] **Step 1: Create Makefile**

```makefile
.PHONY: build test vet smoke

build:
	go build ./...

test:
	go test ./...

vet:
	go vet ./...

smoke:
	go run ./cmd/llm-smoke/

check: vet test
```

- [ ] **Step 2: Verify targets work**

Run: `make check`
Expected: PASS

- [ ] **Step 3: Commit**

```bash
jj desc -m "Add Makefile"
jj new
```
