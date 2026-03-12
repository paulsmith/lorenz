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

func TestAccumulatorResponseMeta(t *testing.T) {
	var acc StreamAccumulator

	acc.Process(StreamEvent{
		Type: EventStreamStart,
		ResponseMeta: &ResponseMeta{
			ID:       "msg_123",
			Model:    "claude-opus-4-6",
			Provider: "anthropic",
		},
	})
	acc.Process(StreamEvent{Type: EventTextStart})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: "hi"})
	acc.Process(StreamEvent{Type: EventTextEnd})
	acc.Process(StreamEvent{Type: EventFinish,
		FinishReason: &FinishReason{Reason: "stop"},
		Usage:        &Usage{},
	})

	resp := acc.Response()
	if resp.ID != "msg_123" {
		t.Fatalf("got ID %q", resp.ID)
	}
	if resp.Model != "claude-opus-4-6" {
		t.Fatalf("got Model %q", resp.Model)
	}
	if resp.Provider != "anthropic" {
		t.Fatalf("got Provider %q", resp.Provider)
	}
}

func TestAccumulatorSignatureDelta(t *testing.T) {
	var acc StreamAccumulator

	acc.Process(StreamEvent{Type: EventStreamStart})
	acc.Process(StreamEvent{Type: EventReasoningStart})
	acc.Process(StreamEvent{Type: EventReasoningDelta, ReasoningDelta: "thinking"})
	acc.Process(StreamEvent{Type: EventReasoningDelta, SignatureDelta: "sig_part1"})
	acc.Process(StreamEvent{Type: EventReasoningDelta, SignatureDelta: "_part2"})
	acc.Process(StreamEvent{Type: EventReasoningEnd})
	acc.Process(StreamEvent{Type: EventTextStart})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: "answer"})
	acc.Process(StreamEvent{Type: EventTextEnd})
	acc.Process(StreamEvent{Type: EventFinish,
		FinishReason: &FinishReason{Reason: "stop"},
		Usage:        &Usage{},
	})

	resp := acc.Response()
	// Find the thinking part
	var found bool
	for _, p := range resp.Message.Content {
		if p.Kind == KindThinking && p.Thinking != nil {
			found = true
			if p.Thinking.Text != "thinking" {
				t.Fatalf("got thinking text %q", p.Thinking.Text)
			}
			if p.Thinking.Signature != "sig_part1_part2" {
				t.Fatalf("got signature %q", p.Thinking.Signature)
			}
		}
	}
	if !found {
		t.Fatal("no thinking content part found")
	}
}

func TestAccumulatorRedactedThinking(t *testing.T) {
	var acc StreamAccumulator

	acc.Process(StreamEvent{Type: EventStreamStart})
	acc.Process(StreamEvent{Type: EventReasoningStart, Redacted: true})
	acc.Process(StreamEvent{Type: EventReasoningEnd})
	acc.Process(StreamEvent{Type: EventTextStart})
	acc.Process(StreamEvent{Type: EventTextDelta, Delta: "answer"})
	acc.Process(StreamEvent{Type: EventTextEnd})
	acc.Process(StreamEvent{Type: EventFinish,
		FinishReason: &FinishReason{Reason: "stop"},
		Usage:        &Usage{},
	})

	resp := acc.Response()
	var found bool
	for _, p := range resp.Message.Content {
		if p.Kind == KindRedactedThinking {
			found = true
			if !p.Thinking.Redacted {
				t.Fatal("expected Redacted=true")
			}
		}
	}
	if !found {
		t.Fatal("no redacted thinking content part found")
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
