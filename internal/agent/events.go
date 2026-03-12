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
