# Coding Agent Loop Implementation Plan

> **For agentic workers:** REQUIRED: Use superpowers:subagent-driven-development (if subagents available) or superpowers:executing-plans to implement this plan. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build an autonomous coding agent loop that uses the unified LLM client to execute coding tasks via tool use, with streaming events, tool output truncation, loop detection, steering, and subagents.

**Architecture:** A single `Session` type in `internal/agent` owns the agentic loop, tool registry, event channel, and steering queues. It calls `llm.Client.Stream()` directly, forwarding deltas to the host in real time. Tools call `os`/`exec` directly (no execution environment interface). Anthropic-only, no provider profile abstraction.

**Tech Stack:** Go 1.26+, stdlib only. Depends on `internal/llm` for LLM client types.

**Design spec:** `docs/specs/2026-03-12-coding-agent-loop-design.md`

---

## File Structure

```
internal/agent/
  doc.go            — package doc
  events.go         — SessionEvent, EventKind, EventData
  turn.go           — Turn, TurnKind, ToolResult, history-to-messages conversion
  truncate.go       — character and line truncation functions
  tools.go          — ToolRegistry, ToolExecutor, dispatch pipeline
  tools_builtin.go  — read_file, write_file, edit_file, shell, grep, glob
  tools_subagent.go — spawn_agent, send_input, wait, close_agent
  prompt.go         — system prompt assembly, project doc discovery, jj/env context
  loop.go           — loop detection (signature patterns + consecutive errors)
  steering.go       — steer/follow-up queue draining
  session.go        — Session, SessionConfig, SessionState, New(), Submit(), core loop
```

Each file gets a corresponding `_test.go`. Tests use the stdlib `testing` package only.

---

## Chunk 1: Foundation Types

### Task 1: Package Doc and Event Types

**Files:**
- Create: `internal/agent/doc.go`
- Create: `internal/agent/events.go`
- Create: `internal/agent/events_test.go`

- [ ] **Step 1: Create package doc**

Create `internal/agent/doc.go`:

```go
// Package agent implements an autonomous coding agent loop
// that uses the unified LLM client to execute coding tasks.
package agent
```

- [ ] **Step 2: Write tests for event types**

Create `internal/agent/events_test.go`:

```go
package agent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestEventKindCoverage(t *testing.T) {
	// Verify all event kinds are distinct and sequential from 0
	kinds := []EventKind{
		EventSessionStart, EventSessionEnd, EventUserInput,
		EventAssistantTextStart, EventAssistantTextDelta, EventAssistantTextEnd,
		EventReasoningStart, EventReasoningDelta, EventReasoningEnd,
		EventToolCallStart, EventToolCallOutputDelta, EventToolCallEnd,
		EventSteeringInjected, EventTurnLimit, EventLoopDetection,
		EventSubagentStart, EventSubagentEnd, EventError,
	}
	for i, k := range kinds {
		if int(k) != i {
			t.Errorf("EventKind %d has value %d, expected %d", i, int(k), i)
		}
	}
}

func TestSessionEventConstruction(t *testing.T) {
	ev := SessionEvent{
		Kind:      EventAssistantTextDelta,
		Timestamp: time.Now(),
		SessionID: "sess_1",
		Data: EventData{
			Text: "hello",
		},
	}
	if ev.Kind != EventAssistantTextDelta {
		t.Fatalf("got kind %v", ev.Kind)
	}
	if ev.Data.Text != "hello" {
		t.Fatalf("got text %q", ev.Data.Text)
	}
}

func TestEventDataToolFields(t *testing.T) {
	ev := SessionEvent{
		Kind: EventToolCallEnd,
		Data: EventData{
			ToolCallID: "call_1",
			ToolName:   "read_file",
			ToolOutput: "line 1\nline 2",
			Duration:   50 * time.Millisecond,
			Usage:      &llm.Usage{InputTokens: 100, OutputTokens: 50},
		},
	}
	if ev.Data.ToolCallID != "call_1" {
		t.Fatalf("got tool call ID %q", ev.Data.ToolCallID)
	}
	if ev.Data.Usage.InputTokens != 100 {
		t.Fatalf("got input tokens %d", ev.Data.Usage.InputTokens)
	}
}

func TestEventDataSubagentFields(t *testing.T) {
	ev := SessionEvent{
		Kind: EventSubagentStart,
		Data: EventData{
			SubagentID:   "agent_1",
			SubagentTask: "summarize the logs",
		},
	}
	if ev.Data.SubagentID != "agent_1" {
		t.Fatalf("got subagent ID %q", ev.Data.SubagentID)
	}
}

// Verify EventData fields that use json.RawMessage compile correctly
func TestEventDataToolArgs(t *testing.T) {
	args := json.RawMessage(`{"file_path": "/tmp/test.go"}`)
	ev := SessionEvent{
		Kind: EventToolCallStart,
		Data: EventData{
			ToolCallID: "call_2",
			ToolName:   "read_file",
			ToolArgs:   args,
		},
	}
	if string(ev.Data.ToolArgs) != `{"file_path": "/tmp/test.go"}` {
		t.Fatalf("got args %s", ev.Data.ToolArgs)
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors — types not defined yet

- [ ] **Step 4: Implement event types**

Create `internal/agent/events.go`:

```go
package agent

import (
	"encoding/json"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

// EventKind discriminates session events.
type EventKind int

const (
	EventSessionStart EventKind = iota
	EventSessionEnd
	EventUserInput
	EventAssistantTextStart
	EventAssistantTextDelta
	EventAssistantTextEnd
	EventReasoningStart
	EventReasoningDelta
	EventReasoningEnd
	EventToolCallStart
	EventToolCallOutputDelta
	EventToolCallEnd
	EventSteeringInjected
	EventTurnLimit
	EventLoopDetection
	EventSubagentStart
	EventSubagentEnd
	EventError
)

// SessionEvent is a single event emitted by a Session to its host.
type SessionEvent struct {
	Kind      EventKind
	Timestamp time.Time
	SessionID string
	Data      EventData
}

// EventData carries event-specific payload fields.
type EventData struct {
	Text          string
	ReasoningText string
	ToolCallID    string
	ToolName      string
	ToolArgs      json.RawMessage
	ToolOutput    string        // full untruncated output (ToolCallEnd)
	ToolError     string        // error message if tool failed (ToolCallEnd)
	Duration      time.Duration // tool execution duration (ToolCallEnd)
	Usage         *llm.Usage    // cumulative session usage
	FinishReason  string        // why session ended (SessionEnd)
	SubagentID    string        // subagent identifier (SubagentStart/End)
	SubagentTask  string        // task description (SubagentStart)
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
jj desc -m "Add agent package with event types"
jj new
```

---

### Task 2: Turn Types and History-to-Messages Conversion

**Files:**
- Create: `internal/agent/turn.go`
- Create: `internal/agent/turn_test.go`

- [ ] **Step 1: Write tests for turn types and conversion**

Create `internal/agent/turn_test.go`:

```go
package agent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestUserTurn(t *testing.T) {
	turn := Turn{
		Kind:      TurnUser,
		Content:   "fix the bug",
		Timestamp: time.Now(),
	}
	if turn.Kind != TurnUser {
		t.Fatalf("got kind %v", turn.Kind)
	}
}

func TestAssistantTurnToolCalls(t *testing.T) {
	turn := Turn{
		Kind:    TurnAssistant,
		Content: "I'll read the file",
		ToolCalls: []llm.ToolCallData{
			{ID: "call_1", Name: "read_file", Arguments: json.RawMessage(`{"file_path":"main.go"}`)},
		},
		Usage: llm.Usage{InputTokens: 100, OutputTokens: 50},
	}
	if len(turn.ToolCalls) != 1 {
		t.Fatalf("got %d tool calls", len(turn.ToolCalls))
	}
	if turn.ToolCalls[0].Name != "read_file" {
		t.Fatalf("got tool name %q", turn.ToolCalls[0].Name)
	}
}

func TestConvertHistoryUserTurn(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "hello"},
	}
	msgs := convertHistory(history)
	if len(msgs) != 1 {
		t.Fatalf("got %d messages, want 1", len(msgs))
	}
	if msgs[0].Role != llm.RoleUser {
		t.Fatalf("got role %v, want RoleUser", msgs[0].Role)
	}
	if msgs[0].Text() != "hello" {
		t.Fatalf("got %q", msgs[0].Text())
	}
}

func TestConvertHistoryAssistantTurnTextOnly(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "hello"},
		{Kind: TurnAssistant, Content: "hi there"},
	}
	msgs := convertHistory(history)
	if len(msgs) != 2 {
		t.Fatalf("got %d messages", len(msgs))
	}
	if msgs[1].Role != llm.RoleAssistant {
		t.Fatalf("got role %v", msgs[1].Role)
	}
	if msgs[1].Text() != "hi there" {
		t.Fatalf("got %q", msgs[1].Text())
	}
}

func TestConvertHistoryAssistantTurnWithToolCalls(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "read main.go"},
		{
			Kind:    TurnAssistant,
			Content: "I'll read it",
			ToolCalls: []llm.ToolCallData{
				{ID: "call_1", Name: "read_file", Arguments: json.RawMessage(`{"file_path":"main.go"}`)},
			},
		},
	}
	msgs := convertHistory(history)
	if len(msgs) != 2 {
		t.Fatalf("got %d messages", len(msgs))
	}
	parts := msgs[1].Content
	// Should have text part + tool call part
	if len(parts) < 2 {
		t.Fatalf("got %d content parts, want at least 2", len(parts))
	}
	foundToolCall := false
	for _, p := range parts {
		if p.Kind == llm.KindToolCall {
			foundToolCall = true
			if p.ToolCall.Name != "read_file" {
				t.Fatalf("got tool name %q", p.ToolCall.Name)
			}
		}
	}
	if !foundToolCall {
		t.Fatal("no tool call content part found")
	}
}

func TestConvertHistoryToolResultsTurn(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "read it"},
		{
			Kind: TurnAssistant,
			ToolCalls: []llm.ToolCallData{
				{ID: "call_1", Name: "read_file"},
			},
		},
		{
			Kind: TurnToolResults,
			Results: []ToolResult{
				{ToolCallID: "call_1", Content: "file contents here", IsError: false},
			},
		},
	}
	msgs := convertHistory(history)
	if len(msgs) != 3 {
		t.Fatalf("got %d messages", len(msgs))
	}
	toolMsg := msgs[2]
	if toolMsg.Role != llm.RoleTool {
		t.Fatalf("got role %v, want RoleTool", toolMsg.Role)
	}
	if toolMsg.ToolCallID != "call_1" {
		t.Fatalf("got tool call ID %q", toolMsg.ToolCallID)
	}
}

func TestConvertHistorySteeringTurn(t *testing.T) {
	history := []Turn{
		{Kind: TurnSteering, Content: "try a different approach"},
	}
	msgs := convertHistory(history)
	if len(msgs) != 1 {
		t.Fatalf("got %d messages", len(msgs))
	}
	if msgs[0].Role != llm.RoleUser {
		t.Fatalf("got role %v, want RoleUser", msgs[0].Role)
	}
	if msgs[0].Text() != "try a different approach" {
		t.Fatalf("got %q", msgs[0].Text())
	}
}

func TestConvertHistoryAssistantWithReasoning(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "think about this"},
		{
			Kind:      TurnAssistant,
			Content:   "here's my answer",
			Reasoning: "let me think step by step",
		},
	}
	msgs := convertHistory(history)
	assistantMsg := msgs[1]
	foundThinking := false
	for _, p := range assistantMsg.Content {
		if p.Kind == llm.KindThinking {
			foundThinking = true
			if p.Thinking.Text != "let me think step by step" {
				t.Fatalf("got reasoning %q", p.Thinking.Text)
			}
		}
	}
	if !foundThinking {
		t.Fatal("no thinking content part found")
	}
}

func TestConvertHistoryMultipleToolResults(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "do things"},
		{
			Kind: TurnAssistant,
			ToolCalls: []llm.ToolCallData{
				{ID: "call_1", Name: "read_file"},
				{ID: "call_2", Name: "grep"},
			},
		},
		{
			Kind: TurnToolResults,
			Results: []ToolResult{
				{ToolCallID: "call_1", Content: "file contents"},
				{ToolCallID: "call_2", Content: "grep results"},
			},
		},
	}
	msgs := convertHistory(history)
	// Each tool result becomes its own message
	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want 4 (user + assistant + 2 tool results)", len(msgs))
	}
	if msgs[2].ToolCallID != "call_1" {
		t.Fatalf("first tool result has call ID %q", msgs[2].ToolCallID)
	}
	if msgs[3].ToolCallID != "call_2" {
		t.Fatalf("second tool result has call ID %q", msgs[3].ToolCallID)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors — `Turn`, `TurnKind`, `ToolResult`, `convertHistory` not defined

- [ ] **Step 3: Implement turn types and conversion**

Create `internal/agent/turn.go`:

```go
package agent

import (
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

// TurnKind discriminates conversation history turns.
type TurnKind int

const (
	TurnUser TurnKind = iota
	TurnAssistant
	TurnToolResults
	TurnSteering
)

// Turn is one entry in the conversation history.
type Turn struct {
	Kind       TurnKind
	Content    string
	ToolCalls  []llm.ToolCallData // assistant turn
	Results    []ToolResult       // tool results turn
	Reasoning  string             // assistant turn thinking
	Usage      llm.Usage          // assistant turn
	ResponseID string             // assistant turn
	Timestamp  time.Time
}

// ToolResult holds the outcome of a single tool execution.
type ToolResult struct {
	ToolCallID string
	Content    string        // truncated output (sent to model)
	FullOutput string        // untruncated (sent in events)
	IsError    bool
	Duration   time.Duration
}

// convertHistory transforms the turn-based history into llm.Message slice
// suitable for an LLM request. Each TurnToolResults expands to one message
// per result.
func convertHistory(history []Turn) []llm.Message {
	var msgs []llm.Message
	for _, turn := range history {
		switch turn.Kind {
		case TurnUser:
			msgs = append(msgs, llm.UserMsg(turn.Content))
		case TurnAssistant:
			msgs = append(msgs, convertAssistantTurn(turn))
		case TurnToolResults:
			for _, r := range turn.Results {
				msgs = append(msgs, llm.ToolResultMsg(r.ToolCallID, r.Content, r.IsError))
			}
		case TurnSteering:
			msgs = append(msgs, llm.UserMsg(turn.Content))
		}
	}
	return msgs
}

func convertAssistantTurn(turn Turn) llm.Message {
	var parts []llm.ContentPart

	// Thinking goes first (matches Anthropic ordering)
	if turn.Reasoning != "" {
		parts = append(parts, llm.ContentPart{
			Kind:     llm.KindThinking,
			Thinking: &llm.ThinkingData{Text: turn.Reasoning},
		})
	}

	// Text content
	if turn.Content != "" {
		parts = append(parts, llm.ContentPart{
			Kind: llm.KindText,
			Text: turn.Content,
		})
	}

	// Tool calls
	for _, tc := range turn.ToolCalls {
		tc := tc
		parts = append(parts, llm.ContentPart{
			Kind:     llm.KindToolCall,
			ToolCall: &tc,
		})
	}

	return llm.Message{
		Role:    llm.RoleAssistant,
		Content: parts,
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add turn types and history-to-messages conversion"
jj new
```

---

### Task 3: Tool Output Truncation

**Files:**
- Create: `internal/agent/truncate.go`
- Create: `internal/agent/truncate_test.go`

- [ ] **Step 1: Write truncation tests**

Create `internal/agent/truncate_test.go`:

```go
package agent

import (
	"strings"
	"testing"
)

func TestTruncateCharsNoOp(t *testing.T) {
	input := "short output"
	got := truncateChars(input, 100, modeHeadTail)
	if got != input {
		t.Fatalf("expected no truncation, got %q", got)
	}
}

func TestTruncateCharsHeadTail(t *testing.T) {
	input := strings.Repeat("a", 100)
	got := truncateChars(input, 40, modeHeadTail)
	if len(got) > 200 { // 40 chars content + warning message
		t.Fatalf("truncated output too long: %d chars", len(got))
	}
	if !strings.Contains(got, "[WARNING: Output truncated.") {
		t.Fatal("missing truncation warning")
	}
	if !strings.HasPrefix(got, "aaaaa") {
		t.Fatal("missing head content")
	}
	if !strings.HasSuffix(got, "aaaaa") {
		t.Fatal("missing tail content")
	}
	if strings.Contains(got, "60 characters removed from middle") == false {
		t.Fatal("missing character count in warning")
	}
}

func TestTruncateCharsTail(t *testing.T) {
	input := "HEAD" + strings.Repeat("x", 96)
	got := truncateChars(input, 40, modeTail)
	if !strings.Contains(got, "[WARNING: Output truncated.") {
		t.Fatal("missing truncation warning")
	}
	// Should not start with HEAD — head was truncated
	if strings.Contains(got[:10], "HEAD") {
		t.Fatal("head content should be removed in tail mode")
	}
}

func TestTruncateCharsExactBoundary(t *testing.T) {
	input := strings.Repeat("b", 50)
	got := truncateChars(input, 50, modeHeadTail)
	if got != input {
		t.Fatal("exact boundary should not truncate")
	}
}

func TestTruncateLinesNoOp(t *testing.T) {
	input := "line1\nline2\nline3"
	got := truncateLines(input, 10)
	if got != input {
		t.Fatalf("expected no truncation, got %q", got)
	}
}

func TestTruncateLinesHeadTail(t *testing.T) {
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = strings.Repeat("x", 5)
	}
	input := strings.Join(lines, "\n")
	got := truncateLines(input, 10)

	if !strings.Contains(got, "lines omitted") {
		t.Fatal("missing omitted marker")
	}
	if !strings.Contains(got, "90 lines omitted") {
		t.Fatalf("wrong omitted count in: %s", got)
	}
}

func TestTruncateToolOutput(t *testing.T) {
	// 60K chars should be truncated for read_file (50K limit)
	input := strings.Repeat("a", 60000)
	got := truncateToolOutput(input, "read_file", nil)
	if len(got) > 55000 { // 50K + warning overhead
		t.Fatalf("output too long after truncation: %d", len(got))
	}
	if !strings.Contains(got, "[WARNING:") {
		t.Fatal("missing truncation warning")
	}
}

func TestTruncateToolOutputCustomLimit(t *testing.T) {
	input := strings.Repeat("a", 200)
	limits := map[string]int{"read_file": 50}
	got := truncateToolOutput(input, "read_file", limits)
	if !strings.Contains(got, "[WARNING:") {
		t.Fatal("custom limit not applied")
	}
}

func TestTruncateToolOutputUnknownToolUsesDefault(t *testing.T) {
	// Unknown tools should get a reasonable default
	input := strings.Repeat("a", 60000)
	got := truncateToolOutput(input, "unknown_tool", nil)
	if !strings.Contains(got, "[WARNING:") {
		t.Fatal("unknown tool should still truncate large output")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors

- [ ] **Step 3: Implement truncation**

Create `internal/agent/truncate.go`:

```go
package agent

import (
	"fmt"
	"strings"
)

type truncateMode int

const (
	modeHeadTail truncateMode = iota
	modeTail
)

// Default character limits per tool.
var defaultCharLimits = map[string]int{
	"read_file":  50000,
	"shell":      30000,
	"grep":       20000,
	"glob":       20000,
	"edit_file":  10000,
	"write_file": 1000,
}

// Default truncation modes per tool.
var defaultCharModes = map[string]truncateMode{
	"read_file":  modeHeadTail,
	"shell":      modeHeadTail,
	"grep":       modeTail,
	"glob":       modeTail,
	"edit_file":  modeTail,
	"write_file": modeTail,
}

// Default line limits per tool (0 means no line limit).
var defaultLineLimits = map[string]int{
	"shell": 256,
	"grep":  200,
	"glob":  500,
}

const defaultFallbackCharLimit = 30000

// truncateToolOutput applies character then line truncation for a tool's output.
func truncateToolOutput(output, toolName string, customLimits map[string]int) string {
	// Resolve char limit
	charLimit := defaultFallbackCharLimit
	if lim, ok := defaultCharLimits[toolName]; ok {
		charLimit = lim
	}
	if customLimits != nil {
		if lim, ok := customLimits[toolName]; ok {
			charLimit = lim
		}
	}

	// Resolve mode
	mode := modeHeadTail
	if m, ok := defaultCharModes[toolName]; ok {
		mode = m
	}

	// Step 1: character truncation
	result := truncateChars(output, charLimit, mode)

	// Step 2: line truncation
	if lineLimit, ok := defaultLineLimits[toolName]; ok && lineLimit > 0 {
		result = truncateLines(result, lineLimit)
	}

	return result
}

func truncateChars(output string, maxChars int, mode truncateMode) string {
	if len(output) <= maxChars {
		return output
	}

	removed := len(output) - maxChars

	switch mode {
	case modeHeadTail:
		half := maxChars / 2
		return output[:half] +
			fmt.Sprintf("\n\n[WARNING: Output truncated. %d characters removed from middle.]\n\n", removed) +
			output[len(output)-half:]
	case modeTail:
		return fmt.Sprintf("[WARNING: Output truncated. First %d characters removed.]\n\n", removed) +
			output[len(output)-maxChars:]
	default:
		return output
	}
}

func truncateLines(output string, maxLines int) string {
	lines := strings.Split(output, "\n")
	if len(lines) <= maxLines {
		return output
	}

	headCount := maxLines / 2
	tailCount := maxLines - headCount
	omitted := len(lines) - headCount - tailCount

	return strings.Join(lines[:headCount], "\n") +
		fmt.Sprintf("\n[... %d lines omitted ...]\n", omitted) +
		strings.Join(lines[len(lines)-tailCount:], "\n")
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add tool output truncation"
jj new
```

---

## Chunk 2: Tool Registry and Loop Detection

### Task 4: Tool Registry

**Files:**
- Create: `internal/agent/tools.go`
- Create: `internal/agent/tools_test.go`

- [ ] **Step 1: Write tool registry tests**

Create `internal/agent/tools_test.go`:

```go
package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestToolRegistryRegisterAndGet(t *testing.T) {
	reg := newToolRegistry()
	def := llm.ToolDefinition{
		Name:        "test_tool",
		Description: "A test tool",
		Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
	}
	reg.register(registeredTool{
		definition: def,
		executor: func(ctx context.Context, args json.RawMessage, workDir string) (string, error) {
			return "ok", nil
		},
	})

	got := reg.get("test_tool")
	if got == nil {
		t.Fatal("expected to find registered tool")
	}
	if got.definition.Name != "test_tool" {
		t.Fatalf("got name %q", got.definition.Name)
	}
}

func TestToolRegistryGetUnknown(t *testing.T) {
	reg := newToolRegistry()
	got := reg.get("nonexistent")
	if got != nil {
		t.Fatal("expected nil for unknown tool")
	}
}

func TestToolRegistryDefinitions(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool_a", Description: "A"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "", nil },
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool_b", Description: "B"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "", nil },
	})

	defs := reg.definitions()
	if len(defs) != 2 {
		t.Fatalf("got %d definitions, want 2", len(defs))
	}
}

func TestToolRegistryOverwrite(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool", Description: "v1"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "v1", nil },
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool", Description: "v2"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "v2", nil },
	})

	got := reg.get("tool")
	if got.definition.Description != "v2" {
		t.Fatalf("expected overwrite, got description %q", got.definition.Description)
	}
}

func TestToolRegistryUnregister(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "", nil },
	})
	reg.unregister("tool")
	if reg.get("tool") != nil {
		t.Fatal("expected tool to be unregistered")
	}
}

func TestToolRegistryExecute(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "echo"},
		executor: func(ctx context.Context, args json.RawMessage, workDir string) (string, error) {
			return "echoed", nil
		},
	})
	tool := reg.get("echo")
	result, err := tool.executor(context.Background(), nil, "/tmp")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "echoed" {
		t.Fatalf("got %q", result)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors

- [ ] **Step 3: Implement tool registry**

Create `internal/agent/tools.go`:

```go
package agent

import (
	"context"
	"encoding/json"

	"github.com/paulsmith/attractor/internal/llm"
)

// toolExecutor is the function signature for tool implementations.
type toolExecutor func(ctx context.Context, args json.RawMessage, workDir string) (string, error)

// registeredTool pairs a definition with its executor.
type registeredTool struct {
	definition llm.ToolDefinition
	executor   toolExecutor
}

// toolRegistry maps tool names to their registrations.
type toolRegistry struct {
	tools map[string]registeredTool
}

func newToolRegistry() *toolRegistry {
	return &toolRegistry{tools: make(map[string]registeredTool)}
}

func (r *toolRegistry) register(tool registeredTool) {
	r.tools[tool.definition.Name] = tool
}

func (r *toolRegistry) unregister(name string) {
	delete(r.tools, name)
}

func (r *toolRegistry) get(name string) *registeredTool {
	t, ok := r.tools[name]
	if !ok {
		return nil
	}
	return &t
}

func (r *toolRegistry) definitions() []llm.ToolDefinition {
	defs := make([]llm.ToolDefinition, 0, len(r.tools))
	for _, t := range r.tools {
		defs = append(defs, t.definition)
	}
	return defs
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add tool registry"
jj new
```

---

### Task 5: Loop Detection

**Files:**
- Create: `internal/agent/loop.go`
- Create: `internal/agent/loop_test.go`

- [ ] **Step 1: Write loop detection tests**

Create `internal/agent/loop_test.go`:

```go
package agent

import (
	"encoding/json"
	"testing"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestDetectLoopNoRepetition(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "start"},
		{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: "1", Name: "read_file", Arguments: json.RawMessage(`{"path":"a.go"}`)}}},
		{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: "1", Content: "ok"}}},
		{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: "2", Name: "edit_file", Arguments: json.RawMessage(`{"path":"b.go"}`)}}},
		{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: "2", Content: "ok"}}},
	}
	if detectSignatureLoop(history, 10) {
		t.Fatal("should not detect loop with no repetition")
	}
}

func TestDetectLoopSingleRepeat(t *testing.T) {
	// Same tool call 3 times in a row: A A A
	args := json.RawMessage(`{"path":"a.go"}`)
	var history []Turn
	history = append(history, Turn{Kind: TurnUser, Content: "start"})
	for i := range 3 {
		id := string(rune('1' + i))
		history = append(history,
			Turn{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: id, Name: "read_file", Arguments: args}}},
			Turn{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: id, Content: "ok"}}},
		)
	}
	if !detectSignatureLoop(history, 10) {
		t.Fatal("should detect single-call repetition")
	}
}

func TestDetectLoopTwoCallCycle(t *testing.T) {
	// A B A B A B
	argsA := json.RawMessage(`{"path":"a.go"}`)
	argsB := json.RawMessage(`{"cmd":"go test"}`)
	var history []Turn
	history = append(history, Turn{Kind: TurnUser, Content: "start"})
	for i := range 3 {
		idA := string(rune('a' + 2*i))
		idB := string(rune('a' + 2*i + 1))
		history = append(history,
			Turn{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: idA, Name: "edit_file", Arguments: argsA}}},
			Turn{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: idA, Content: "ok"}}},
			Turn{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: idB, Name: "shell", Arguments: argsB}}},
			Turn{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: idB, Content: "FAIL"}}},
		)
	}
	if !detectSignatureLoop(history, 10) {
		t.Fatal("should detect two-call cycle")
	}
}

func TestDetectLoopWindowLimit(t *testing.T) {
	// Repetition exists but outside the window
	args := json.RawMessage(`{"path":"a.go"}`)
	var history []Turn
	history = append(history, Turn{Kind: TurnUser, Content: "start"})
	// 3 repetitions of read_file
	for i := range 3 {
		id := string(rune('1' + i))
		history = append(history,
			Turn{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: id, Name: "read_file", Arguments: args}}},
			Turn{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: id, Content: "ok"}}},
		)
	}
	// With window=2 we only see the last 2 tool rounds, which isn't enough for 3 repetitions
	if detectSignatureLoop(history, 2) {
		t.Fatal("should not detect loop outside window")
	}
}

func TestDetectConsecutiveErrorsTriggered(t *testing.T) {
	var history []Turn
	history = append(history, Turn{Kind: TurnUser, Content: "start"})
	for i := range 5 {
		id := string(rune('1' + i))
		history = append(history,
			Turn{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: id, Name: "edit_file", Arguments: json.RawMessage(`{"v":` + id + `}`)}}},
			Turn{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: id, Content: "not found", IsError: true}}},
		)
	}
	if !detectConsecutiveErrors(history, 5) {
		t.Fatal("should detect 5 consecutive errors")
	}
}

func TestDetectConsecutiveErrorsNotTriggered(t *testing.T) {
	var history []Turn
	history = append(history, Turn{Kind: TurnUser, Content: "start"})
	// 4 errors then 1 success
	for i := range 4 {
		id := string(rune('1' + i))
		history = append(history,
			Turn{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: id, Name: "edit_file"}}},
			Turn{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: id, Content: "error", IsError: true}}},
		)
	}
	history = append(history,
		Turn{Kind: TurnAssistant, ToolCalls: []llm.ToolCallData{{ID: "5", Name: "read_file"}}},
		Turn{Kind: TurnToolResults, Results: []ToolResult{{ToolCallID: "5", Content: "ok", IsError: false}}},
	)
	if detectConsecutiveErrors(history, 5) {
		t.Fatal("should not trigger when a success breaks the streak")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors

- [ ] **Step 3: Implement loop detection**

Create `internal/agent/loop.go`:

```go
package agent

import (
	"encoding/json"
	"hash/fnv"
)

// toolSignature identifies a specific tool invocation for loop detection.
type toolSignature struct {
	name     string
	argsHash uint64
}

func computeSignature(name string, args json.RawMessage) toolSignature {
	h := fnv.New64a()
	h.Write(args)
	return toolSignature{name: name, argsHash: h.Sum64()}
}

// extractSignatures pulls tool call signatures from the last windowSize
// assistant turns in history.
func extractSignatures(history []Turn, windowSize int) []toolSignature {
	var sigs []toolSignature
	count := 0
	// Walk history backwards to find the most recent assistant turns with tool calls
	for i := len(history) - 1; i >= 0 && count < windowSize; i-- {
		turn := history[i]
		if turn.Kind != TurnAssistant || len(turn.ToolCalls) == 0 {
			continue
		}
		count++
		// Prepend signatures (we're walking backwards)
		for j := len(turn.ToolCalls) - 1; j >= 0; j-- {
			tc := turn.ToolCalls[j]
			sigs = append([]toolSignature{computeSignature(tc.Name, tc.Arguments)}, sigs...)
		}
	}
	return sigs
}

// detectSignatureLoop checks for repeating patterns of length 1, 2, or 3
// in the last windowSize tool call signatures.
func detectSignatureLoop(history []Turn, windowSize int) bool {
	sigs := extractSignatures(history, windowSize)
	if len(sigs) < 3 {
		return false
	}

	for patternLen := 1; patternLen <= 3; patternLen++ {
		if checkRepeatingPattern(sigs, patternLen) {
			return true
		}
	}
	return false
}

// checkRepeatingPattern checks whether the signatures end with the same
// pattern repeated at least 3 times.
func checkRepeatingPattern(sigs []toolSignature, patternLen int) bool {
	needed := patternLen * 3
	if len(sigs) < needed {
		return false
	}

	// Extract the candidate pattern from the tail
	tail := sigs[len(sigs)-needed:]
	pattern := tail[:patternLen]

	for rep := 1; rep < 3; rep++ {
		offset := rep * patternLen
		for i := range patternLen {
			if tail[offset+i] != pattern[i] {
				return false
			}
		}
	}
	return true
}

// detectConsecutiveErrors checks whether the last limit tool results
// are all errors.
func detectConsecutiveErrors(history []Turn, limit int) bool {
	errorCount := 0
	for i := len(history) - 1; i >= 0; i-- {
		turn := history[i]
		if turn.Kind != TurnToolResults {
			continue
		}
		for _, r := range turn.Results {
			if !r.IsError {
				return false
			}
			errorCount++
			if errorCount >= limit {
				return true
			}
		}
	}
	return false
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add loop detection (signature patterns + consecutive errors)"
jj new
```

---

## Chunk 3: Steering and System Prompt

### Task 6: Steering Queue

**Files:**
- Create: `internal/agent/steering.go`
- Create: `internal/agent/steering_test.go`

- [ ] **Step 1: Write steering tests**

Create `internal/agent/steering_test.go`:

```go
package agent

import (
	"testing"
)

func TestSteeringQueueDrain(t *testing.T) {
	sq := newSteeringQueue()
	sq.push("msg1")
	sq.push("msg2")

	drained := sq.drain()
	if len(drained) != 2 {
		t.Fatalf("got %d messages, want 2", len(drained))
	}
	if drained[0] != "msg1" || drained[1] != "msg2" {
		t.Fatalf("got %v", drained)
	}

	// Drain again should be empty
	drained = sq.drain()
	if len(drained) != 0 {
		t.Fatalf("expected empty after drain, got %d", len(drained))
	}
}

func TestSteeringQueueEmpty(t *testing.T) {
	sq := newSteeringQueue()
	drained := sq.drain()
	if len(drained) != 0 {
		t.Fatalf("expected empty, got %d", len(drained))
	}
}

func TestSteeringQueueConcurrent(t *testing.T) {
	sq := newSteeringQueue()
	done := make(chan struct{})

	// Push from one goroutine
	go func() {
		for i := range 100 {
			sq.push(string(rune('a' + i%26)))
		}
		close(done)
	}()

	// Drain from another
	var total int
	for {
		drained := sq.drain()
		total += len(drained)
		select {
		case <-done:
			// One final drain
			total += len(sq.drain())
			if total != 100 {
				t.Fatalf("got %d total messages, want 100", total)
			}
			return
		default:
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors

- [ ] **Step 3: Implement steering queue**

Create `internal/agent/steering.go`:

```go
package agent

import "sync"

// steeringQueue is a thread-safe queue for steering and follow-up messages.
type steeringQueue struct {
	mu   sync.Mutex
	msgs []string
}

func newSteeringQueue() *steeringQueue {
	return &steeringQueue{}
}

// push appends a message to the queue. Safe for concurrent use.
func (q *steeringQueue) push(msg string) {
	q.mu.Lock()
	q.msgs = append(q.msgs, msg)
	q.mu.Unlock()
}

// drain removes and returns all queued messages. Safe for concurrent use.
func (q *steeringQueue) drain() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.msgs) == 0 {
		return nil
	}
	msgs := q.msgs
	q.msgs = nil
	return msgs
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/... -race`
Expected: PASS (including race detector)

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add steering queue with thread-safe push/drain"
jj new
```

---

### Task 7: System Prompt Construction

**Files:**
- Create: `internal/agent/prompt.go`
- Create: `internal/agent/prompt_test.go`

- [ ] **Step 1: Write system prompt tests**

Create `internal/agent/prompt_test.go`:

```go
package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEnvironmentContext(t *testing.T) {
	ctx := buildEnvironmentContext("/tmp/project", "claude-sonnet-4-20250514")
	if !strings.Contains(ctx, "Working directory: /tmp/project") {
		t.Fatal("missing working directory")
	}
	if !strings.Contains(ctx, "Platform: "+runtime.GOOS) {
		t.Fatalf("missing platform, got: %s", ctx)
	}
	if !strings.Contains(ctx, "Model: claude-sonnet-4-20250514") {
		t.Fatal("missing model")
	}
	if !strings.Contains(ctx, "Today's date:") {
		t.Fatal("missing date")
	}
}

func TestDiscoverProjectDocsEmpty(t *testing.T) {
	dir := t.TempDir()
	docs := discoverProjectDocs(dir)
	if docs != "" {
		t.Fatalf("expected empty docs for dir with no CLAUDE.md, got %q", docs)
	}
}

func TestDiscoverProjectDocsCLAUDEmd(t *testing.T) {
	dir := t.TempDir()
	content := "# Project Instructions\nDo good work."
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(content), 0644)

	docs := discoverProjectDocs(dir)
	if !strings.Contains(docs, "Do good work") {
		t.Fatalf("expected CLAUDE.md content, got %q", docs)
	}
	if !strings.Contains(docs, "CLAUDE.md") {
		t.Fatal("expected source path header")
	}
}

func TestDiscoverProjectDocsAGENTSmd(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("agent rules"), 0644)

	docs := discoverProjectDocs(dir)
	if !strings.Contains(docs, "agent rules") {
		t.Fatalf("expected AGENTS.md content, got %q", docs)
	}
}

func TestDiscoverProjectDocsSubdirectory(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "src", "pkg")
	os.MkdirAll(sub, 0755)

	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("root instructions"), 0644)
	os.WriteFile(filepath.Join(sub, "CLAUDE.md"), []byte("pkg instructions"), 0644)

	// Discover from the subdirectory; should find both root and sub
	docs := discoverProjectDocs(sub)
	if !strings.Contains(docs, "root instructions") {
		t.Fatal("missing root CLAUDE.md")
	}
	if !strings.Contains(docs, "pkg instructions") {
		t.Fatal("missing subdirectory CLAUDE.md")
	}
	// Root should appear before sub (loaded first)
	rootIdx := strings.Index(docs, "root instructions")
	subIdx := strings.Index(docs, "pkg instructions")
	if rootIdx > subIdx {
		t.Fatal("root should appear before subdirectory")
	}
}

func TestDiscoverProjectDocsBudget(t *testing.T) {
	dir := t.TempDir()
	// Write a file larger than 32KB
	bigContent := strings.Repeat("x", 40000)
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(bigContent), 0644)

	docs := discoverProjectDocs(dir)
	if !strings.Contains(docs, "[Project instructions truncated at 32KB]") {
		t.Fatal("missing truncation marker")
	}
	if len(docs) > 33000 { // 32K + marker overhead
		t.Fatalf("docs too long after budget: %d", len(docs))
	}
}

func TestBuildSystemPrompt(t *testing.T) {
	dir := t.TempDir()
	prompt := buildSystemPrompt(dir, "claude-sonnet-4-20250514", "user suffix")
	if !strings.Contains(prompt, "Working directory:") {
		t.Fatal("missing environment context")
	}
	if !strings.Contains(prompt, "user suffix") {
		t.Fatal("missing user suffix")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors

- [ ] **Step 3: Implement system prompt construction**

Create `internal/agent/prompt.go`:

```go
package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const baseInstructions = `You are an autonomous coding agent. You help users by reading files, writing code, running commands, and iterating until tasks are complete.

## Tool Usage
- Use read_file to examine code before making changes.
- Use edit_file for targeted changes (old_string must match exactly and uniquely).
- Use write_file to create files or fully replace content.
- Use shell to run commands (stdin is closed; interactive commands will fail).
- Use grep to search file contents by regex.
- Use glob to find files by pattern.

## Best Practices
- Read before writing — understand existing code before modifying it.
- Make minimal, targeted changes. Do not refactor beyond what is needed.
- Verify your work by running tests or checking output after changes.
- If an edit_file call fails because old_string is ambiguous, include more surrounding context to make it unique.
`

const projectDocBudget = 32 * 1024

// buildSystemPrompt assembles the layered system prompt.
func buildSystemPrompt(workDir, model, suffix string) string {
	var b strings.Builder

	// Layer 1: base instructions
	b.WriteString(baseInstructions)
	b.WriteString("\n")

	// Layer 2: environment context
	b.WriteString(buildEnvironmentContext(workDir, model))
	b.WriteString("\n")

	// Layer 4: project instructions
	projectDocs := discoverProjectDocs(workDir)
	if projectDocs != "" {
		b.WriteString(projectDocs)
		b.WriteString("\n")
	}

	// Layer 5: user overrides
	if suffix != "" {
		b.WriteString(suffix)
		b.WriteString("\n")
	}

	return b.String()
}

func buildEnvironmentContext(workDir, model string) string {
	var b strings.Builder
	b.WriteString("<environment>\n")
	fmt.Fprintf(&b, "Working directory: %s\n", workDir)

	// jj context (fallback to git)
	if isJJRepo(workDir) {
		b.WriteString("Is jj repository: true\n")
		if bookmark := jjBookmark(workDir); bookmark != "" {
			fmt.Fprintf(&b, "jj bookmark: %s\n", bookmark)
		}
	} else if isGitRepo(workDir) {
		b.WriteString("Is git repository: true\n")
	}

	fmt.Fprintf(&b, "Platform: %s\n", runtime.GOOS)
	fmt.Fprintf(&b, "Today's date: %s\n", time.Now().Format("2006-01-02"))
	fmt.Fprintf(&b, "Model: %s\n", model)
	b.WriteString("</environment>\n")
	return b.String()
}

// discoverProjectDocs walks from the workspace root to workDir,
// loading AGENTS.md and CLAUDE.md at each level.
func discoverProjectDocs(workDir string) string {
	root := findWorkspaceRoot(workDir)
	if root == "" {
		root = workDir
	}

	// Build list of directories from root to workDir
	dirs := pathSegments(root, workDir)

	var b strings.Builder
	totalBytes := 0
	targetFiles := []string{"AGENTS.md", "CLAUDE.md"}

	for _, dir := range dirs {
		for _, name := range targetFiles {
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			remaining := projectDocBudget - totalBytes
			if remaining <= 0 {
				break
			}
			content := string(data)
			if len(content) > remaining {
				content = content[:remaining]
				fmt.Fprintf(&b, "# %s\n%s\n[Project instructions truncated at 32KB]\n", path, content)
				totalBytes = projectDocBudget
				break
			}
			fmt.Fprintf(&b, "# %s\n%s\n\n", path, content)
			totalBytes += len(content)
		}
		if totalBytes >= projectDocBudget {
			break
		}
	}

	return b.String()
}

// pathSegments returns directories from root to target (inclusive).
func pathSegments(root, target string) []string {
	root = filepath.Clean(root)
	target = filepath.Clean(target)

	if root == target {
		return []string{root}
	}

	var dirs []string
	current := target
	for {
		dirs = append([]string{current}, dirs...)
		if current == root {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			// Reached filesystem root without finding workspace root
			break
		}
		current = parent
	}
	return dirs
}

func findWorkspaceRoot(workDir string) string {
	// Try jj first
	cmd := exec.Command("jj", "workspace", "root")
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	// Fallback to git
	cmd = exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = workDir
	out, err = cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func isJJRepo(workDir string) bool {
	cmd := exec.Command("jj", "workspace", "root")
	cmd.Dir = workDir
	return cmd.Run() == nil
}

func isGitRepo(workDir string) bool {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = workDir
	return cmd.Run() == nil
}

func jjBookmark(workDir string) string {
	cmd := exec.Command("jj", "log", "-r", "@", "--no-graph", "-T", "bookmarks")
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add system prompt construction and project doc discovery"
jj new
```

---

## Chunk 4: Built-in Tools

### Task 8: File Tools — read_file, write_file, edit_file

**Files:**
- Create: `internal/agent/tools_builtin.go`
- Create: `internal/agent/tools_builtin_test.go`

- [ ] **Step 1: Write file tool tests**

Create `internal/agent/tools_builtin_test.go`:

```go
package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFileBasic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0644)

	args, _ := json.Marshal(map[string]any{"file_path": path})
	result, err := toolReadFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "1 | line1") {
		t.Fatalf("expected line-numbered output, got: %s", result)
	}
	if !strings.Contains(result, "2 | line2") {
		t.Fatalf("missing line 2, got: %s", result)
	}
}

func TestReadFileWithOffset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	lines := "line1\nline2\nline3\nline4\nline5\n"
	os.WriteFile(path, []byte(lines), 0644)

	args, _ := json.Marshal(map[string]any{"file_path": path, "offset": 3, "limit": 2})
	result, err := toolReadFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "3 | line3") {
		t.Fatalf("expected line 3, got: %s", result)
	}
	if strings.Contains(result, "5 | line5") {
		t.Fatal("should not include line 5 with limit=2")
	}
}

func TestReadFileNotFound(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"file_path": filepath.Join(dir, "nope.txt")})
	_, err := toolReadFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestWriteFileCreatesParentDirs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "deep", "file.txt")
	args, _ := json.Marshal(map[string]any{"file_path": path, "content": "hello"})
	result, err := toolWriteFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "5 bytes") {
		t.Fatalf("unexpected result: %s", result)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "hello" {
		t.Fatalf("file content: %q", data)
	}
}

func TestEditFileReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("func main() {\n\tfmt.Println(\"hello\")\n}\n"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":  path,
		"old_string": "fmt.Println(\"hello\")",
		"new_string": "fmt.Println(\"world\")",
	})
	result, err := toolEditFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "1 replacement") {
		t.Fatalf("unexpected result: %s", result)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "world") {
		t.Fatalf("edit not applied: %s", data)
	}
}

func TestEditFileNotFound(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{
		"file_path":  filepath.Join(dir, "nope.go"),
		"old_string": "x",
		"new_string": "y",
	})
	_, err := toolEditFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestEditFileOldStringNotFound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("existing content"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":  path,
		"old_string": "nonexistent",
		"new_string": "replacement",
	})
	_, err := toolEditFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error when old_string not found")
	}
}

func TestEditFileAmbiguousMatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("foo bar foo"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":  path,
		"old_string": "foo",
		"new_string": "baz",
	})
	_, err := toolEditFile(context.Background(), args, dir)
	if err == nil {
		t.Fatal("expected error for ambiguous match (2 occurrences, replace_all=false)")
	}
}

func TestEditFileReplaceAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.go")
	os.WriteFile(path, []byte("foo bar foo"), 0644)

	args, _ := json.Marshal(map[string]any{
		"file_path":   path,
		"old_string":  "foo",
		"new_string":  "baz",
		"replace_all": true,
	})
	result, err := toolEditFile(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "2 replacement") {
		t.Fatalf("expected 2 replacements, got: %s", result)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "baz bar baz" {
		t.Fatalf("got: %q", data)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/...`
Expected: compilation errors

- [ ] **Step 3: Implement file tools**

Create `internal/agent/tools_builtin.go`:

```go
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// toolReadFile reads a file and returns line-numbered content.
func toolReadFile(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		FilePath string `json:"file_path"`
		Offset   int    `json:"offset"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if p.Limit == 0 {
		p.Limit = 2000
	}
	path := resolvePath(p.FilePath, workDir)

	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	lines := strings.Split(string(data), "\n")
	// Remove trailing empty line from final newline
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	// Apply offset (1-based in spec, but offset param is 1-based line number)
	start := 0
	if p.Offset > 0 {
		start = p.Offset - 1
	}
	if start > len(lines) {
		start = len(lines)
	}
	end := start + p.Limit
	if end > len(lines) {
		end = len(lines)
	}

	var b strings.Builder
	for i := start; i < end; i++ {
		fmt.Fprintf(&b, "%d | %s\n", i+1, lines[i])
	}
	return b.String(), nil
}

// toolWriteFile writes content to a file, creating parent dirs as needed.
func toolWriteFile(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		FilePath string `json:"file_path"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	path := resolvePath(p.FilePath, workDir)

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(p.Content), 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("Wrote %d bytes to %s", len(p.Content), p.FilePath), nil
}

// toolEditFile replaces exact string matches in a file.
func toolEditFile(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		FilePath   string `json:"file_path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	path := resolvePath(p.FilePath, workDir)

	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	content := string(data)

	count := strings.Count(content, p.OldString)
	if count == 0 {
		return "", fmt.Errorf("old_string not found in %s", p.FilePath)
	}
	if count > 1 && !p.ReplaceAll {
		return "", fmt.Errorf("old_string matches %d times in %s (use replace_all=true or provide more context)", count, p.FilePath)
	}

	var newContent string
	if p.ReplaceAll {
		newContent = strings.ReplaceAll(content, p.OldString, p.NewString)
	} else {
		newContent = strings.Replace(content, p.OldString, p.NewString, 1)
		count = 1
	}

	if err := os.WriteFile(path, []byte(newContent), 0644); err != nil {
		return "", err
	}
	s := "s"
	if count == 1 {
		s = ""
	}
	return fmt.Sprintf("%d replacement%s made in %s", count, s, p.FilePath), nil
}

func resolvePath(path, workDir string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(workDir, path)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add file tools: read_file, write_file, edit_file"
jj new
```

---

### Task 9: Shell Tool

**Files:**
- Modify: `internal/agent/tools_builtin.go`
- Modify: `internal/agent/tools_builtin_test.go`

- [ ] **Step 1: Write shell tool tests**

Append to `internal/agent/tools_builtin_test.go`:

```go
func TestShellBasic(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"command": "echo hello"})
	result, err := toolShell(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "hello") {
		t.Fatalf("expected 'hello' in output, got: %s", result)
	}
	if !strings.Contains(result, "exit code: 0") {
		t.Fatalf("expected exit code 0, got: %s", result)
	}
}

func TestShellNonZeroExit(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"command": "exit 42"})
	result, err := toolShell(context.Background(), args, dir)
	// Non-zero exit is NOT a Go error — it's reported in the output
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	if !strings.Contains(result, "exit code: 42") {
		t.Fatalf("expected exit code 42, got: %s", result)
	}
}

func TestShellTimeout(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"command": "sleep 60", "timeout_ms": 500})
	result, err := toolShell(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	if !strings.Contains(result, "timed out") {
		t.Fatalf("expected timeout message, got: %s", result)
	}
}

func TestShellStdinClosed(t *testing.T) {
	dir := t.TempDir()
	// 'read' from stdin should fail immediately with stdin closed
	args, _ := json.Marshal(map[string]any{"command": "read -t 1 line", "timeout_ms": 3000})
	result, err := toolShell(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected Go error: %v", err)
	}
	// Should complete quickly (not hang for 3s), exit non-zero
	if !strings.Contains(result, "exit code:") {
		t.Fatalf("expected exit code, got: %s", result)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/... -run TestShell`
Expected: compilation errors

- [ ] **Step 3: Implement shell tool**

Append to `internal/agent/tools_builtin.go`:

```go
import (
	"os/exec"
	"syscall"
	"time"
)

// Default timeouts for shell commands.
const (
	defaultCommandTimeout = 10 * time.Second
	maxCommandTimeout     = 10 * time.Minute
)

// toolShell executes a shell command with timeout and process group management.
func toolShell(ctx context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		Command    string `json:"command"`
		TimeoutMs  int    `json:"timeout_ms"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	timeout := defaultCommandTimeout
	if p.TimeoutMs > 0 {
		timeout = time.Duration(p.TimeoutMs) * time.Millisecond
		if timeout > maxCommandTimeout {
			timeout = maxCommandTimeout
		}
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", p.Command)
	cmd.Dir = workDir
	cmd.Env = filterEnvVars()
	cmd.Stdin = nil // /dev/null — prevents hanging on interactive input
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	start := time.Now()
	output, err := cmd.CombinedOutput()
	duration := time.Since(start)

	var result strings.Builder
	if len(output) > 0 {
		result.Write(output)
		if output[len(output)-1] != '\n' {
			result.WriteByte('\n')
		}
	}

	exitCode := 0
	timedOut := ctx.Err() != nil

	if timedOut {
		// Kill the process group
		if cmd.Process != nil {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		fmt.Fprintf(&result, "[ERROR: Command timed out after %dms. Partial output is shown above. You can retry with a longer timeout by setting the timeout_ms parameter.]\n", timeout.Milliseconds())
	} else if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
	}

	fmt.Fprintf(&result, "exit code: %d | duration: %dms", exitCode, duration.Milliseconds())
	if timedOut {
		result.WriteString(" | timed out")
	}

	return result.String(), nil
}

// filterEnvVars returns environment variables with sensitive values removed.
func filterEnvVars() []string {
	sensitivePatterns := []string{"_API_KEY", "_SECRET", "_TOKEN", "_PASSWORD", "_CREDENTIAL"}
	safeVars := map[string]bool{
		"PATH": true, "HOME": true, "USER": true, "SHELL": true,
		"LANG": true, "TERM": true, "TMPDIR": true,
		"GOPATH": true, "GOROOT": true, "CARGO_HOME": true, "NVM_DIR": true,
	}

	var filtered []string
	for _, env := range os.Environ() {
		name, _, _ := strings.Cut(env, "=")
		upper := strings.ToUpper(name)

		if safeVars[name] {
			filtered = append(filtered, env)
			continue
		}

		sensitive := false
		for _, pattern := range sensitivePatterns {
			if strings.Contains(upper, pattern) {
				sensitive = true
				break
			}
		}
		if !sensitive {
			filtered = append(filtered, env)
		}
	}
	return filtered
}
```

Note: the import block at the top of `tools_builtin.go` needs to be merged with the existing imports. The implementation agent should consolidate imports.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/... -run TestShell`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add shell tool with timeout and env var filtering"
jj new
```

---

### Task 10: Search Tools — grep and glob

**Files:**
- Modify: `internal/agent/tools_builtin.go`
- Modify: `internal/agent/tools_builtin_test.go`

- [ ] **Step 1: Write search tool tests**

Append to `internal/agent/tools_builtin_test.go`:

```go
func TestGrepBasic(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello world\nfoo bar\nhello again"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "hello", "path": dir})
	result, err := toolGrep(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "hello world") {
		t.Fatalf("expected match, got: %s", result)
	}
	if strings.Contains(result, "foo bar") {
		t.Fatal("should not match non-matching line")
	}
}

func TestGrepCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("Hello World\nfoo"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "hello", "path": dir, "case_insensitive": true})
	result, err := toolGrep(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "Hello World") {
		t.Fatalf("case-insensitive match failed, got: %s", result)
	}
}

func TestGrepNoMatch(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("nothing here"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "zzzzz", "path": dir})
	result, err := toolGrep(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "No matches found." {
		t.Fatalf("expected no matches message, got: %s", result)
	}
}

func TestGlobBasic(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0644)
	os.WriteFile(filepath.Join(dir, "util.go"), []byte("package main"), 0644)
	os.WriteFile(filepath.Join(dir, "readme.md"), []byte("# Readme"), 0644)

	args, _ := json.Marshal(map[string]any{"pattern": "*.go", "path": dir})
	result, err := toolGlob(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "main.go") || !strings.Contains(result, "util.go") {
		t.Fatalf("expected .go files, got: %s", result)
	}
	if strings.Contains(result, "readme.md") {
		t.Fatal("should not match .md files")
	}
}

func TestGlobNoMatch(t *testing.T) {
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]any{"pattern": "*.xyz", "path": dir})
	result, err := toolGlob(context.Background(), args, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "No matches found." {
		t.Fatalf("expected no matches, got: %s", result)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/... -run "TestGr|TestGlob"`
Expected: compilation errors

- [ ] **Step 3: Implement grep and glob tools**

Append to `internal/agent/tools_builtin.go`:

```go
import (
	"io/fs"
	"regexp"
	"sort"
)

// toolGrep searches files by regex pattern.
func toolGrep(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		Pattern         string `json:"pattern"`
		Path            string `json:"path"`
		GlobFilter      string `json:"glob_filter"`
		CaseInsensitive bool   `json:"case_insensitive"`
		MaxResults      int    `json:"max_results"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if p.MaxResults == 0 {
		p.MaxResults = 100
	}
	searchPath := p.Path
	if searchPath == "" {
		searchPath = workDir
	}
	if !filepath.IsAbs(searchPath) {
		searchPath = filepath.Join(workDir, searchPath)
	}

	pattern := p.Pattern
	if p.CaseInsensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("invalid regex: %w", err)
	}

	var matches []string
	filepath.WalkDir(searchPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if len(matches) >= p.MaxResults {
			return fs.SkipAll
		}
		if p.GlobFilter != "" {
			matched, _ := filepath.Match(p.GlobFilter, d.Name())
			if !matched {
				return nil
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		relPath, _ := filepath.Rel(workDir, path)
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if re.MatchString(line) {
				matches = append(matches, fmt.Sprintf("%s:%d: %s", relPath, i+1, line))
				if len(matches) >= p.MaxResults {
					return fs.SkipAll
				}
			}
		}
		return nil
	})

	if len(matches) == 0 {
		return "No matches found.", nil
	}
	return strings.Join(matches, "\n"), nil
}

// toolGlob finds files by glob pattern, sorted by mtime descending.
func toolGlob(_ context.Context, args json.RawMessage, workDir string) (string, error) {
	var p struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	searchPath := p.Path
	if searchPath == "" {
		searchPath = workDir
	}
	if !filepath.IsAbs(searchPath) {
		searchPath = filepath.Join(workDir, searchPath)
	}

	type fileEntry struct {
		path  string
		mtime time.Time
	}
	var entries []fileEntry

	filepath.WalkDir(searchPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		matched, _ := filepath.Match(p.Pattern, d.Name())
		if !matched {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		relPath, _ := filepath.Rel(workDir, path)
		entries = append(entries, fileEntry{path: relPath, mtime: info.ModTime()})
		return nil
	})

	if len(entries) == 0 {
		return "No matches found.", nil
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].mtime.After(entries[j].mtime)
	})

	var result strings.Builder
	for _, e := range entries {
		fmt.Fprintln(&result, e.path)
	}
	return strings.TrimSpace(result.String()), nil
}
```

Note: imports need to be consolidated with the existing import block.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/... -run "TestGr|TestGlob"`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add grep and glob tools"
jj new
```

---

### Task 11: Register Built-in Tools

**Files:**
- Modify: `internal/agent/tools_builtin.go`
- Modify: `internal/agent/tools_builtin_test.go`

- [ ] **Step 1: Write test for registration**

Append to `internal/agent/tools_builtin_test.go`:

```go
func TestRegisterBuiltinTools(t *testing.T) {
	reg := newToolRegistry()
	registerBuiltinTools(reg)

	expected := []string{"read_file", "write_file", "edit_file", "shell", "grep", "glob"}
	for _, name := range expected {
		if reg.get(name) == nil {
			t.Errorf("built-in tool %q not registered", name)
		}
	}
	defs := reg.definitions()
	if len(defs) < len(expected) {
		t.Fatalf("got %d definitions, want at least %d", len(defs), len(expected))
	}
}
```

- [ ] **Step 2: Implement registerBuiltinTools**

Add to `internal/agent/tools_builtin.go`:

```go
// registerBuiltinTools registers all built-in tools on the registry.
func registerBuiltinTools(reg *toolRegistry) {
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "read_file",
			Description: "Read a file and return its contents with line numbers.",
			Parameters:  json.RawMessage(`{"type":"object","required":["file_path"],"properties":{"file_path":{"type":"string","description":"Path to the file to read"},"offset":{"type":"integer","description":"Line number to start reading from (1-based)"},"limit":{"type":"integer","description":"Maximum number of lines to read (default: 2000)"}}}`),
		},
		executor: toolReadFile,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "write_file",
			Description: "Write content to a file, creating parent directories as needed.",
			Parameters:  json.RawMessage(`{"type":"object","required":["file_path","content"],"properties":{"file_path":{"type":"string","description":"Path to write to"},"content":{"type":"string","description":"Content to write"}}}`),
		},
		executor: toolWriteFile,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "edit_file",
			Description: "Replace an exact string match in a file. old_string must match exactly and uniquely (or use replace_all).",
			Parameters:  json.RawMessage(`{"type":"object","required":["file_path","old_string","new_string"],"properties":{"file_path":{"type":"string","description":"Path to the file"},"old_string":{"type":"string","description":"Exact string to find"},"new_string":{"type":"string","description":"Replacement string"},"replace_all":{"type":"boolean","description":"Replace all occurrences (default: false)"}}}`),
		},
		executor: toolEditFile,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "shell",
			Description: "Execute a shell command. Stdin is closed; interactive commands will fail.",
			Parameters:  json.RawMessage(`{"type":"object","required":["command"],"properties":{"command":{"type":"string","description":"Shell command to execute"},"timeout_ms":{"type":"integer","description":"Timeout in milliseconds (default: 10000, max: 600000)"},"description":{"type":"string","description":"Brief description of what the command does"}}}`),
		},
		executor: toolShell,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "grep",
			Description: "Search file contents by regex pattern.",
			Parameters:  json.RawMessage(`{"type":"object","required":["pattern"],"properties":{"pattern":{"type":"string","description":"Regex pattern to search for"},"path":{"type":"string","description":"Directory or file to search (default: working directory)"},"glob_filter":{"type":"string","description":"Only search files matching this glob"},"case_insensitive":{"type":"boolean","description":"Case-insensitive search (default: false)"},"max_results":{"type":"integer","description":"Maximum results (default: 100)"}}}`),
		},
		executor: toolGrep,
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{
			Name:        "glob",
			Description: "Find files matching a glob pattern, sorted by modification time (newest first).",
			Parameters:  json.RawMessage(`{"type":"object","required":["pattern"],"properties":{"pattern":{"type":"string","description":"Glob pattern to match"},"path":{"type":"string","description":"Directory to search (default: working directory)"}}}`),
		},
		executor: toolGlob,
	})
}
```

- [ ] **Step 3: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 4: Commit**

```bash
jj desc -m "Register built-in tools with JSON Schema definitions"
jj new
```

---

## Chunk 5: Session and Core Loop

### Task 12: Session Scaffold — Config, State, Construction

**Files:**
- Create: `internal/agent/session.go`
- Create: `internal/agent/session_test.go`

- [ ] **Step 1: Write session construction tests**

Create `internal/agent/session_test.go`:

```go
package agent

import (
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

func TestNewSession(t *testing.T) {
	client := llm.NewClient()
	sess := New(client, t.TempDir(), SessionConfig{
		Model: ModelSonnet,
	})

	if sess.ID() == "" {
		t.Fatal("expected non-empty session ID")
	}
	if sess.State() != StateIdle {
		t.Fatalf("got state %v, want StateIdle", sess.State())
	}
}

func TestNewSessionDefaults(t *testing.T) {
	client := llm.NewClient()
	sess := New(client, t.TempDir(), SessionConfig{})

	// Check that defaults are applied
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

func TestSessionEventsChannel(t *testing.T) {
	client := llm.NewClient()
	sess := New(client, t.TempDir(), SessionConfig{})
	ch := sess.Events()
	if ch == nil {
		t.Fatal("expected non-nil events channel")
	}
}

func TestSessionSetReasoningEffort(t *testing.T) {
	client := llm.NewClient()
	sess := New(client, t.TempDir(), SessionConfig{})
	sess.SetReasoningEffort(ReasoningHigh)
	if sess.config.ReasoningEffort != ReasoningHigh {
		t.Fatalf("got %v, want ReasoningHigh", sess.config.ReasoningEffort)
	}
}

func TestSessionSetModel(t *testing.T) {
	client := llm.NewClient()
	sess := New(client, t.TempDir(), SessionConfig{Model: ModelSonnet})
	sess.SetModel(ModelHaiku)
	if sess.config.Model != ModelHaiku {
		t.Fatalf("got %q, want %q", sess.config.Model, ModelHaiku)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/... -run TestSession -run TestReasoning -run TestNew`
Expected: compilation errors

- [ ] **Step 3: Implement session scaffold**

Create `internal/agent/session.go`:

```go
package agent

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"sync/atomic"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

// Well-known model identifiers.
const (
	ModelSonnet = "claude-sonnet-4-20250514"
	ModelHaiku  = "claude-haiku-4-5-20251001"
	ModelOpus   = "claude-opus-4-6"
)

// ReasoningEffort controls the depth of model reasoning.
type ReasoningEffort int

const (
	ReasoningDefault ReasoningEffort = iota
	ReasoningLow
	ReasoningMedium
	ReasoningHigh
)

// String returns the string value for llm.Request.ReasoningEffort.
func (r ReasoningEffort) String() string {
	switch r {
	case ReasoningLow:
		return "low"
	case ReasoningMedium:
		return "medium"
	case ReasoningHigh:
		return "high"
	default:
		return ""
	}
}

// SessionState represents the lifecycle state of a session.
type SessionState int

const (
	StateIdle SessionState = iota
	StateProcessing
	StateAwaitingInput
	StateClosed
)

// SessionConfig configures a Session.
type SessionConfig struct {
	Model                 string
	MaxTurns              int
	MaxToolRoundsPerInput int
	DefaultCommandTimeout time.Duration
	MaxCommandTimeout     time.Duration
	ReasoningEffort       ReasoningEffort
	ToolOutputLimits      map[string]int
	LoopDetectionWindow   int
	ConsecutiveErrorLimit int
	MaxSubagentDepth      int
	EventBufferSize       int
	SystemPromptSuffix    string
}

func (c *SessionConfig) applyDefaults() {
	if c.DefaultCommandTimeout == 0 {
		c.DefaultCommandTimeout = 10 * time.Second
	}
	if c.MaxCommandTimeout == 0 {
		c.MaxCommandTimeout = 10 * time.Minute
	}
	if c.LoopDetectionWindow == 0 {
		c.LoopDetectionWindow = 10
	}
	if c.ConsecutiveErrorLimit == 0 {
		c.ConsecutiveErrorLimit = 5
	}
	if c.MaxSubagentDepth == 0 {
		c.MaxSubagentDepth = 1
	}
	if c.EventBufferSize == 0 {
		c.EventBufferSize = 256
	}
}

// Session is an autonomous coding agent session.
type Session struct {
	id            string
	client        *llm.Client
	config        SessionConfig
	history       []Turn
	tools         *toolRegistry
	events        chan SessionEvent
	steering      *steeringQueue
	followUp      *steeringQueue
	subagents     map[string]*subagentHandle
	state         atomic.Int32
	workDir       string
	aborted       atomic.Bool
	mu            sync.Mutex // protects config writes
}

// New creates a Session with the given LLM client, working directory, and config.
func New(client *llm.Client, workDir string, config SessionConfig) *Session {
	config.applyDefaults()

	reg := newToolRegistry()
	registerBuiltinTools(reg)

	s := &Session{
		id:        generateID(),
		client:    client,
		config:    config,
		tools:     reg,
		events:    make(chan SessionEvent, config.EventBufferSize),
		steering:  newSteeringQueue(),
		followUp:  newSteeringQueue(),
		subagents: make(map[string]*subagentHandle),
		workDir:   workDir,
	}
	s.state.Store(int32(StateIdle))
	return s
}

// ID returns the session identifier.
func (s *Session) ID() string { return s.id }

// State returns the current session state.
func (s *Session) State() SessionState { return SessionState(s.state.Load()) }

// Events returns the read-only event channel.
func (s *Session) Events() <-chan SessionEvent { return s.events }

// SetReasoningEffort changes the reasoning effort for subsequent LLM calls.
func (s *Session) SetReasoningEffort(effort ReasoningEffort) {
	s.mu.Lock()
	s.config.ReasoningEffort = effort
	s.mu.Unlock()
}

// SetModel changes the model for subsequent LLM calls.
func (s *Session) SetModel(model string) {
	s.mu.Lock()
	s.config.Model = model
	s.mu.Unlock()
}

// Steer queues a steering message to inject after the current tool round.
func (s *Session) Steer(message string) { s.steering.push(message) }

// FollowUp queues a message to process after the current input completes.
func (s *Session) FollowUp(message string) { s.followUp.push(message) }

// Abort signals the session to stop processing.
func (s *Session) Abort() { s.aborted.Store(true) }

func (s *Session) emit(kind EventKind, data EventData) {
	s.events <- SessionEvent{
		Kind:      kind,
		Timestamp: time.Now(),
		SessionID: s.id,
		Data:      data,
	}
}

// subagentHandle tracks a running subagent (placeholder for Task 14).
type subagentHandle struct {
	id      string
	session *Session
	result  chan subagentResult
}

type subagentResult struct {
	output    string
	success   bool
	turnsUsed int
}

func generateID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "sess_" + hex.EncodeToString(b)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add session scaffold with config, state, and construction"
jj new
```

---

### Task 13: Core Agentic Loop — Submit and ProcessInput

**Files:**
- Modify: `internal/agent/session.go`
- Modify: `internal/agent/session_test.go`

This is the most complex task. The core loop: Submit() → goroutine → processInput() → stream LLM → execute tools → loop.

- [ ] **Step 1: Write core loop tests**

Append to `internal/agent/session_test.go`:

```go
import (
	"context"
	"encoding/json"
	"iter"
	"time"
)

// mockProvider implements llm.Provider for testing the agent loop
// without hitting a real API.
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
		// Emit text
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
		// Emit tool calls
		for _, tc := range resp.Message.ToolCalls() {
			tc := tc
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
	// Wait for goroutine to finish
	time.Sleep(50 * time.Millisecond)
	if sess.State() != StateIdle {
		t.Fatalf("expected StateIdle, got %v", sess.State())
	}
}

func TestSubmitWithToolCall(t *testing.T) {
	dir := t.TempDir()

	// First response: tool call to write a file
	// Second response: text-only (done)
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
	// Every response has a tool call — should stop at round limit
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
	// Response with tool call that takes time (shell sleep)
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

	// Abort quickly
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/... -run "TestSubmit"`
Expected: compilation errors — `Submit` not defined

- [ ] **Step 3: Implement Submit and processInput**

Add to `internal/agent/session.go`:

```go
import (
	"errors"

	"github.com/paulsmith/attractor/internal/llm"
)

// Submit starts processing user input on a background goroutine.
// Non-blocking; read Events() for progress.
func (s *Session) Submit(input string) {
	if SessionState(s.state.Load()) == StateProcessing {
		s.emit(EventError, EventData{Text: "session is already processing"})
		return
	}
	go s.run(input)
}

func (s *Session) run(input string) {
	s.state.Store(int32(StateProcessing))
	s.emit(EventSessionStart, EventData{})

	s.processInput(input)

	// Iterative follow-up processing
	for {
		msgs := s.followUp.drain()
		if len(msgs) == 0 {
			break
		}
		for _, msg := range msgs {
			s.processInput(msg)
		}
	}

	s.state.Store(int32(StateIdle))
	s.emit(EventSessionEnd, EventData{FinishReason: "complete"})
}

func (s *Session) processInput(input string) {
	s.history = append(s.history, Turn{
		Kind:      TurnUser,
		Content:   input,
		Timestamp: time.Now(),
	})
	s.emit(EventUserInput, EventData{Text: input})
	s.drainSteering()

	roundCount := 0
	for {
		if s.aborted.Load() {
			break
		}
		if s.config.MaxToolRoundsPerInput > 0 && roundCount >= s.config.MaxToolRoundsPerInput {
			s.emit(EventTurnLimit, EventData{Text: "max tool rounds per input reached"})
			break
		}
		if s.config.MaxTurns > 0 && len(s.history) >= s.config.MaxTurns {
			s.emit(EventTurnLimit, EventData{Text: "max turns reached"})
			break
		}

		response, err := s.streamAndAccumulate()
		if err != nil {
			if !s.handleLLMError(err) {
				break
			}
			continue // retry succeeded, loop again
		}

		assistantTurn := Turn{
			Kind:       TurnAssistant,
			Content:    response.Text(),
			ToolCalls:  response.ToolCalls(),
			Reasoning:  response.Reasoning(),
			Usage:      response.Usage,
			ResponseID: response.ID,
			Timestamp:  time.Now(),
		}
		s.history = append(s.history, assistantTurn)

		if len(response.ToolCalls()) == 0 {
			break // natural completion
		}

		roundCount++
		results := s.executeToolCalls(response.ToolCalls())
		s.history = append(s.history, Turn{
			Kind:      TurnToolResults,
			Results:   results,
			Timestamp: time.Now(),
		})

		s.drainSteering()

		if detectSignatureLoop(s.history, s.config.LoopDetectionWindow) ||
			detectConsecutiveErrors(s.history, s.config.ConsecutiveErrorLimit) {
			s.emit(EventLoopDetection, EventData{Text: "loop detected"})
			warning := "You appear to be in a loop, repeating the same actions. Try a different approach."
			s.history = append(s.history, Turn{
				Kind:      TurnSteering,
				Content:   warning,
				Timestamp: time.Now(),
			})
		}
	}
}

func (s *Session) streamAndAccumulate() (*llm.Response, error) {
	s.mu.Lock()
	model := s.config.Model
	effort := s.config.ReasoningEffort
	suffix := s.config.SystemPromptSuffix
	s.mu.Unlock()

	systemPrompt := buildSystemPrompt(s.workDir, model, suffix)
	messages := append([]llm.Message{llm.SystemMsg(systemPrompt)}, convertHistory(s.history)...)

	req := &llm.Request{
		Model:           model,
		Messages:        messages,
		Tools:           s.tools.definitions(),
		ReasoningEffort: effort.String(),
	}

	var acc llm.StreamAccumulator
	for event := range s.client.Stream(context.Background(), req) {
		if event.Type == llm.EventError {
			return nil, event.Error
		}
		acc.Process(event)
		s.forwardStreamEvent(event)
	}
	return acc.Response(), nil
}

func (s *Session) forwardStreamEvent(event llm.StreamEvent) {
	switch event.Type {
	case llm.EventTextStart:
		s.emit(EventAssistantTextStart, EventData{})
	case llm.EventTextDelta:
		s.emit(EventAssistantTextDelta, EventData{Text: event.Delta})
	case llm.EventTextEnd:
		s.emit(EventAssistantTextEnd, EventData{})
	case llm.EventReasoningStart:
		s.emit(EventReasoningStart, EventData{})
	case llm.EventReasoningDelta:
		s.emit(EventReasoningDelta, EventData{ReasoningText: event.ReasoningDelta})
	case llm.EventReasoningEnd:
		s.emit(EventReasoningEnd, EventData{})
	}
}

func (s *Session) executeToolCalls(calls []llm.ToolCallData) []ToolResult {
	results := make([]ToolResult, len(calls))
	for i, tc := range calls {
		s.emit(EventToolCallStart, EventData{
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			ToolArgs:   tc.Arguments,
		})

		start := time.Now()
		result := s.executeSingleTool(tc)
		result.Duration = time.Since(start)

		s.emit(EventToolCallEnd, EventData{
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			ToolOutput: result.FullOutput,
			ToolError:  errorText(result),
			Duration:   result.Duration,
		})
		results[i] = result
	}
	return results
}

func (s *Session) executeSingleTool(tc llm.ToolCallData) ToolResult {
	tool := s.tools.get(tc.Name)
	if tool == nil {
		msg := fmt.Sprintf("Unknown tool: %s. Available tools: %s",
			tc.Name, strings.Join(s.tools.names(), ", "))
		return ToolResult{ToolCallID: tc.ID, Content: msg, FullOutput: msg, IsError: true}
	}

	ctx := context.Background()
	if s.aborted.Load() {
		msg := "Session aborted"
		return ToolResult{ToolCallID: tc.ID, Content: msg, FullOutput: msg, IsError: true}
	}

	output, err := tool.executor(ctx, tc.Arguments, s.workDir)
	if err != nil {
		errMsg := err.Error()
		return ToolResult{ToolCallID: tc.ID, Content: errMsg, FullOutput: errMsg, IsError: true}
	}

	truncated := truncateToolOutput(output, tc.Name, s.config.ToolOutputLimits)
	return ToolResult{
		ToolCallID: tc.ID,
		Content:    truncated,
		FullOutput: output,
		IsError:    false,
	}
}

func (s *Session) drainSteering() {
	for _, msg := range s.steering.drain() {
		s.history = append(s.history, Turn{
			Kind:      TurnSteering,
			Content:   msg,
			Timestamp: time.Now(),
		})
		s.emit(EventSteeringInjected, EventData{Text: msg})
	}
}

func (s *Session) handleLLMError(err error) bool {
	llmErr, ok := errors.AsType[*llm.Error](err)
	if !ok {
		s.emit(EventError, EventData{Text: err.Error()})
		return false
	}
	if !llmErr.Retryable {
		s.emit(EventError, EventData{Text: llmErr.Error()})
		return false
	}
	// Retry with exponential backoff (1s, 2s, 4s)
	// For now, single retry — full retry loop is an implementation detail
	time.Sleep(1 * time.Second)
	return true
}

func errorText(r ToolResult) string {
	if r.IsError {
		return r.Content
	}
	return ""
}
```

Also add `names()` to the tool registry in `tools.go`:

```go
func (r *toolRegistry) names() []string {
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	return names
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/... -timeout 30s`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add core agentic loop: Submit, processInput, stream-and-accumulate"
jj new
```

---

## Chunk 6: Subagents and Integration

### Task 14: Subagent Tools

**Files:**
- Create: `internal/agent/tools_subagent.go`
- Create: `internal/agent/tools_subagent_test.go`

- [ ] **Step 1: Write subagent tests**

Create `internal/agent/tools_subagent_test.go`:

```go
package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestSpawnAgent(t *testing.T) {
	// Parent session with a mock client that returns text-only
	client := newTestClient(
		// Parent's first response: spawn_agent tool call
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID:   "c1",
						Name: "spawn_agent",
						Arguments: json.RawMessage(`{"task":"say hello"}`),
					}},
				},
			},
		},
		// Parent's second response after getting spawn result
		llm.Response{
			Message: llm.Message{
				Role:    llm.RoleAssistant,
				Content: []llm.ContentPart{{Kind: llm.KindText, Text: "Agent spawned."}},
			},
		},
	)

	sess := New(client, t.TempDir(), SessionConfig{Model: "mock"})
	sess.Submit("spawn something")

	events := collectEvents(sess.Events(), 5*time.Second)

	var hasSubagentStart bool
	for _, ev := range events {
		if ev.Kind == EventSubagentStart {
			hasSubagentStart = true
		}
	}
	if !hasSubagentStart {
		t.Fatal("expected subagent start event")
	}
}

func TestSubagentDepthLimit(t *testing.T) {
	sess := New(
		newTestClient(),
		t.TempDir(),
		SessionConfig{Model: "mock", MaxSubagentDepth: 1},
	)
	// Set depth to indicate this is already a subagent
	sess.depth = 1

	args, _ := json.Marshal(map[string]any{"task": "nested"})
	_, err := toolSpawnAgent(context.Background(), args, sess)
	if err == nil {
		t.Fatal("expected error for depth limit exceeded")
	}
}

func TestWaitAgent(t *testing.T) {
	// Create a child session that responds immediately
	childClient := newTestClient(llm.Response{
		Message: llm.Message{
			Role:    llm.RoleAssistant,
			Content: []llm.ContentPart{{Kind: llm.KindText, Text: "child result"}},
		},
	})

	parentSess := New(newTestClient(), t.TempDir(), SessionConfig{Model: "mock"})

	// Manually create a subagent for testing wait
	child := New(childClient, t.TempDir(), SessionConfig{Model: "mock"})
	handle := &subagentHandle{
		id:      child.ID(),
		session: child,
		result:  make(chan subagentResult, 1),
	}
	parentSess.subagents[child.ID()] = handle

	// Start child processing
	go func() {
		child.run("do task")
		handle.result <- subagentResult{
			output:  "child result",
			success: true,
		}
	}()

	args, _ := json.Marshal(map[string]any{"agent_id": child.ID()})
	result, err := toolWaitAgent(context.Background(), args, parentSess)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "child result" {
		t.Fatalf("got %q, want %q", result, "child result")
	}
}

func TestCloseAgent(t *testing.T) {
	parentSess := New(newTestClient(), t.TempDir(), SessionConfig{Model: "mock"})

	child := New(newTestClient(), t.TempDir(), SessionConfig{Model: "mock"})
	handle := &subagentHandle{
		id:      child.ID(),
		session: child,
		result:  make(chan subagentResult, 1),
	}
	parentSess.subagents[child.ID()] = handle

	args, _ := json.Marshal(map[string]any{"agent_id": child.ID()})
	result, err := toolCloseAgent(context.Background(), args, parentSess)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == "" {
		t.Fatal("expected confirmation message")
	}
	if child.aborted.Load() != true {
		t.Fatal("expected child to be aborted")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/... -run "TestSpawn|TestWait|TestClose|TestSubagent"`
Expected: compilation errors

- [ ] **Step 3: Implement subagent tools**

Create `internal/agent/tools_subagent.go`:

```go
package agent

import (
	"context"
	"encoding/json"
	"fmt"
)

// toolSpawnAgent creates a child session for a scoped task.
func toolSpawnAgent(_ context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		Task            string `json:"task"`
		WorkingDir      string `json:"working_dir"`
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoning_effort"`
		MaxTurns        int    `json:"max_turns"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	if parent.depth >= parent.config.MaxSubagentDepth {
		return "", fmt.Errorf("subagent depth limit reached (%d)", parent.config.MaxSubagentDepth)
	}

	childConfig := parent.config
	if p.Model != "" {
		childConfig.Model = p.Model
	}
	if p.ReasoningEffort != "" {
		childConfig.ReasoningEffort = parseReasoningEffort(p.ReasoningEffort)
	}
	if p.MaxTurns > 0 {
		childConfig.MaxTurns = p.MaxTurns
	}

	workDir := parent.workDir
	if p.WorkingDir != "" {
		workDir = resolvePath(p.WorkingDir, parent.workDir)
	}

	child := New(parent.client, workDir, childConfig)
	child.depth = parent.depth + 1
	// Remove subagent tools from child (depth limiting)
	child.tools.unregister("spawn_agent")
	child.tools.unregister("send_input")
	child.tools.unregister("wait")
	child.tools.unregister("close_agent")

	handle := &subagentHandle{
		id:      child.ID(),
		session: child,
		result:  make(chan subagentResult, 1),
	}
	parent.subagents[child.ID()] = handle

	parent.emit(EventSubagentStart, EventData{
		SubagentID:   child.ID(),
		SubagentTask: p.Task,
	})

	// Run child in background, forward events
	go func() {
		// Forward child events to parent
		go func() {
			for ev := range child.Events() {
				parent.events <- ev
			}
		}()

		child.run(p.Task)

		// Collect final text
		var finalText string
		for i := len(child.history) - 1; i >= 0; i-- {
			if child.history[i].Kind == TurnAssistant {
				finalText = child.history[i].Content
				break
			}
		}
		handle.result <- subagentResult{
			output:    finalText,
			success:   !child.aborted.Load(),
			turnsUsed: len(child.history),
		}

		parent.emit(EventSubagentEnd, EventData{SubagentID: child.ID()})
	}()

	return fmt.Sprintf("Agent %s spawned for task: %s", child.ID(), p.Task), nil
}

// toolSendInput sends a follow-up message to a running subagent.
func toolSendInput(_ context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		AgentID string `json:"agent_id"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	handle, ok := parent.subagents[p.AgentID]
	if !ok {
		return "", fmt.Errorf("unknown agent: %s", p.AgentID)
	}

	if SessionState(handle.session.state.Load()) == StateClosed {
		return "", fmt.Errorf("agent %s has already finished", p.AgentID)
	}

	handle.session.FollowUp(p.Message)
	return fmt.Sprintf("Message queued for agent %s", p.AgentID), nil
}

// toolWaitAgent blocks until a subagent completes and returns its output.
func toolWaitAgent(_ context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		AgentID string `json:"agent_id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	handle, ok := parent.subagents[p.AgentID]
	if !ok {
		return "", fmt.Errorf("unknown agent: %s", p.AgentID)
	}

	result := <-handle.result
	if !result.success {
		return fmt.Sprintf("[Agent failed]\n%s", result.output), nil
	}
	return result.output, nil
}

// toolCloseAgent terminates a running subagent.
func toolCloseAgent(_ context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		AgentID string `json:"agent_id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	handle, ok := parent.subagents[p.AgentID]
	if !ok {
		return "", fmt.Errorf("unknown agent: %s", p.AgentID)
	}

	handle.session.Abort()
	return fmt.Sprintf("Agent %s terminated", p.AgentID), nil
}

func parseReasoningEffort(s string) ReasoningEffort {
	switch s {
	case "low":
		return ReasoningLow
	case "medium":
		return ReasoningMedium
	case "high":
		return ReasoningHigh
	default:
		return ReasoningDefault
	}
}
```

Also add `depth` field to `Session` in `session.go`:

```go
// Add to Session struct:
depth int // subagent nesting depth (0 = top-level)
```

And register subagent tools in `registerBuiltinTools` — but these need access to the parent session, so they use a different executor signature. The tool dispatch in `executeSingleTool` needs to handle subagent tools specially:

Update `executeSingleTool` in `session.go` to check for subagent tools and pass the session:

```go
func (s *Session) executeSingleTool(tc llm.ToolCallData) ToolResult {
	// Check subagent tools first (they need the session)
	switch tc.Name {
	case "spawn_agent":
		return s.execSubagentTool(tc, toolSpawnAgent)
	case "send_input":
		return s.execSubagentTool(tc, toolSendInput)
	case "wait":
		return s.execSubagentTool(tc, toolWaitAgent)
	case "close_agent":
		return s.execSubagentTool(tc, toolCloseAgent)
	}

	tool := s.tools.get(tc.Name)
	// ... rest unchanged
}

type subagentToolFunc func(context.Context, json.RawMessage, *Session) (string, error)

func (s *Session) execSubagentTool(tc llm.ToolCallData, fn subagentToolFunc) ToolResult {
	output, err := fn(context.Background(), tc.Arguments, s)
	if err != nil {
		return ToolResult{ToolCallID: tc.ID, Content: err.Error(), FullOutput: err.Error(), IsError: true}
	}
	truncated := truncateToolOutput(output, tc.Name, s.config.ToolOutputLimits)
	return ToolResult{ToolCallID: tc.ID, Content: truncated, FullOutput: output}
}
```

Register subagent tool definitions (add to `registerBuiltinTools` in `tools_builtin.go`):

```go
reg.register(registeredTool{
    definition: llm.ToolDefinition{
        Name:        "spawn_agent",
        Description: "Spawn a subagent for a scoped task. The subagent runs autonomously with its own conversation.",
        Parameters:  json.RawMessage(`{"type":"object","required":["task"],"properties":{"task":{"type":"string","description":"Task description for the subagent"},"working_dir":{"type":"string","description":"Working directory (default: parent's)"},"model":{"type":"string","description":"Model override (e.g. claude-haiku-4-5-20251001)"},"reasoning_effort":{"type":"string","description":"Reasoning effort: low, medium, high"},"max_turns":{"type":"integer","description":"Maximum turns for the subagent"}}}`),
    },
    executor: nil, // dispatched specially via session
})
reg.register(registeredTool{
    definition: llm.ToolDefinition{
        Name:        "send_input",
        Description: "Send a follow-up message to a running subagent.",
        Parameters:  json.RawMessage(`{"type":"object","required":["agent_id","message"],"properties":{"agent_id":{"type":"string","description":"ID of the subagent"},"message":{"type":"string","description":"Message to send"}}}`),
    },
    executor: nil,
})
reg.register(registeredTool{
    definition: llm.ToolDefinition{
        Name:        "wait",
        Description: "Wait for a subagent to complete and return its output.",
        Parameters:  json.RawMessage(`{"type":"object","required":["agent_id"],"properties":{"agent_id":{"type":"string","description":"ID of the subagent to wait for"}}}`),
    },
    executor: nil,
})
reg.register(registeredTool{
    definition: llm.ToolDefinition{
        Name:        "close_agent",
        Description: "Terminate a running subagent.",
        Parameters:  json.RawMessage(`{"type":"object","required":["agent_id"],"properties":{"agent_id":{"type":"string","description":"ID of the subagent to close"}}}`),
    },
    executor: nil,
})
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/... -timeout 30s`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add subagent tools: spawn, send_input, wait, close"
jj new
```

---

### Task 15: Retry Logic

**Files:**
- Modify: `internal/agent/session.go`
- Modify: `internal/agent/session_test.go`

- [ ] **Step 1: Write retry tests**

Append to `internal/agent/session_test.go`:

```go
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

	events := collectEvents(sess.Events(), 10*time.Second)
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

// callbackProvider is a test helper for custom stream behavior.
type callbackProvider struct {
	streamFn func(context.Context, *llm.Request) iter.Seq[llm.StreamEvent]
}

func (p *callbackProvider) Name() string { return "callback" }
func (p *callbackProvider) Stream(ctx context.Context, req *llm.Request) iter.Seq[llm.StreamEvent] {
	return p.streamFn(ctx, req)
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/agent/... -run "TestRetry|TestNoRetry"`
Expected: may fail due to incomplete retry logic

- [ ] **Step 3: Implement full retry with backoff**

Replace `handleLLMError` in `session.go` with a retry wrapper on `streamAndAccumulate`:

```go
// Update streamAndAccumulate to include retry logic:
func (s *Session) streamAndAccumulateWithRetry() (*llm.Response, error) {
	backoffs := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second}
	var lastErr error

	for attempt := range len(backoffs) + 1 {
		resp, err := s.streamAndAccumulate()
		if err == nil {
			return resp, nil
		}
		lastErr = err

		llmErr, ok := errors.AsType[*llm.Error](err)
		if !ok || !llmErr.Retryable {
			return nil, err
		}
		if attempt < len(backoffs) {
			time.Sleep(backoffs[attempt])
		}
	}
	return nil, lastErr
}
```

Then update `processInput` to call `streamAndAccumulateWithRetry` instead of `streamAndAccumulate` + `handleLLMError`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/agent/... -timeout 30s`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add exponential backoff retry for transient LLM errors"
jj new
```

---

### Task 16: Wire Anthropic Adapter ReasoningEffort

**Files:**
- Modify: `internal/llm/anthropic/translate.go`
- Modify: `internal/llm/anthropic/translate_test.go`

The design spec noted this as a prerequisite. The Anthropic adapter's `translateRequest` does not yet read `Request.ReasoningEffort`. Wire it up.

- [ ] **Step 1: Write test for reasoning effort in request translation**

Add to `internal/llm/anthropic/translate_test.go`:

```go
func TestTranslateRequestReasoningEffort(t *testing.T) {
	req := &llm.Request{
		Model:           "claude-sonnet-4-20250514",
		Messages:        []llm.Message{llm.UserMsg("hello")},
		ReasoningEffort: "high",
	}
	body, err := translateRequest(req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var parsed map[string]any
	json.Unmarshal(body, &parsed)

	// Check that thinking is configured
	thinking, ok := parsed["thinking"].(map[string]any)
	if !ok {
		t.Fatal("expected thinking field in request")
	}
	budgetTokens, ok := thinking["budget_tokens"]
	if !ok {
		t.Fatal("expected budget_tokens in thinking")
	}
	// High effort should get a large budget
	if budgetTokens.(float64) < 1000 {
		t.Fatalf("expected large budget for high effort, got %v", budgetTokens)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/llm/anthropic/ -run TestTranslateRequestReasoningEffort`
Expected: FAIL

- [ ] **Step 3: Implement reasoning effort translation**

In `internal/llm/anthropic/translate.go`, add reasoning effort handling to `translateRequest`. Map effort levels to Anthropic's `thinking` parameter with appropriate `budget_tokens`:

- `"low"` → `{"type": "enabled", "budget_tokens": 1024}`
- `"medium"` → `{"type": "enabled", "budget_tokens": 4096}`
- `"high"` → `{"type": "enabled", "budget_tokens": 16384}`
- `""` (default) → omit thinking parameter

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/llm/anthropic/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Wire ReasoningEffort to Anthropic adapter thinking parameter"
jj new
```

---

### Task 17: Integration Test — Full Agent Loop

**Files:**
- Create: `internal/agent/integration_test.go`

End-to-end test using the mock provider: submit input → tool calls → tool results → natural completion.

- [ ] **Step 1: Write integration test**

Create `internal/agent/integration_test.go`:

```go
package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestIntegrationCreateAndReadFile(t *testing.T) {
	dir := t.TempDir()

	client := newTestClient(
		// Step 1: write a file
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindText, Text: "Creating file..."},
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID: "c1", Name: "write_file",
						Arguments: json.RawMessage(`{"file_path":"hello.txt","content":"Hello, World!\n"}`),
					}},
				},
			},
		},
		// Step 2: read it back
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID: "c2", Name: "read_file",
						Arguments: json.RawMessage(`{"file_path":"hello.txt"}`),
					}},
				},
			},
		},
		// Step 3: done
		llm.Response{
			Message: llm.Message{
				Role:    llm.RoleAssistant,
				Content: []llm.ContentPart{{Kind: llm.KindText, Text: "File created and verified."}},
			},
		},
	)

	sess := New(client, dir, SessionConfig{Model: "mock"})
	sess.Submit("create hello.txt")
	events := collectEvents(sess.Events(), 10*time.Second)

	// Verify file was created
	data, err := os.ReadFile(filepath.Join(dir, "hello.txt"))
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}
	if string(data) != "Hello, World!\n" {
		t.Fatalf("unexpected content: %q", data)
	}

	// Verify event flow
	kinds := make([]EventKind, 0, len(events))
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
	}
	t.Logf("Event flow: %v", kinds)

	// Should have: SessionStart, UserInput, TextStart/Delta/End, ToolCallStart, ToolCallEnd, ...
	var hasToolCall, hasCompletion bool
	for _, ev := range events {
		if ev.Kind == EventToolCallEnd && ev.Data.ToolName == "write_file" {
			hasToolCall = true
		}
		if ev.Kind == EventAssistantTextDelta && ev.Data.Text == "File created and verified." {
			hasCompletion = true
		}
	}
	if !hasToolCall {
		t.Fatal("missing write_file tool call")
	}
	if !hasCompletion {
		t.Fatal("missing completion text")
	}
}

func TestIntegrationSteering(t *testing.T) {
	client := newTestClient(
		// First response: tool call
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID: "c1", Name: "shell",
						Arguments: json.RawMessage(`{"command":"echo working"}`),
					}},
				},
			},
		},
		// Second response (after steering injected): done
		llm.Response{
			Message: llm.Message{
				Role:    llm.RoleAssistant,
				Content: []llm.ContentPart{{Kind: llm.KindText, Text: "Changed approach."}},
			},
		},
	)

	sess := New(client, t.TempDir(), SessionConfig{Model: "mock"})

	// Queue steering before submit
	sess.Steer("focus on tests instead")
	sess.Submit("do something")

	events := collectEvents(sess.Events(), 5*time.Second)

	var hasSteering bool
	for _, ev := range events {
		if ev.Kind == EventSteeringInjected {
			hasSteering = true
		}
	}
	if !hasSteering {
		t.Fatal("expected steering injected event")
	}
}

func TestIntegrationLoopDetection(t *testing.T) {
	// Same tool call repeated 4 times — should trigger loop detection
	sameCall := llm.Response{
		Message: llm.Message{
			Role: llm.RoleAssistant,
			Content: []llm.ContentPart{
				{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
					ID: "c1", Name: "read_file",
					Arguments: json.RawMessage(`{"file_path":"missing.go"}`),
				}},
			},
		},
	}
	// After loop warning, model completes
	done := llm.Response{
		Message: llm.Message{
			Role:    llm.RoleAssistant,
			Content: []llm.ContentPart{{Kind: llm.KindText, Text: "Stopped looping."}},
		},
	}

	client := newTestClient(sameCall, sameCall, sameCall, sameCall, done)
	sess := New(client, t.TempDir(), SessionConfig{
		Model:               "mock",
		LoopDetectionWindow: 10,
	})
	sess.Submit("find the file")

	events := collectEvents(sess.Events(), 10*time.Second)

	var hasLoop bool
	for _, ev := range events {
		if ev.Kind == EventLoopDetection {
			hasLoop = true
		}
	}
	if !hasLoop {
		t.Fatal("expected loop detection event")
	}
}
```

- [ ] **Step 2: Run tests**

Run: `go test ./internal/agent/... -timeout 30s`
Expected: PASS

- [ ] **Step 3: Commit**

```bash
jj desc -m "Add integration tests for agent loop"
jj new
```

---

### Task 18: Final Cleanup — Squash and Move Main

- [ ] **Step 1: Run full test suite**

Run: `go test ./... -timeout 60s -race`
Expected: all PASS

- [ ] **Step 2: Squash commits and advance main**

```bash
jj log  # Review the commit history
# Squash all agent loop commits into a clean series
jj tug  # Advance main bookmark
```
