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
	// With window=2 we only see the last 2 tool rounds, not enough for 3 repetitions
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
