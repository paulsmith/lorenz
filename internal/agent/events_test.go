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
