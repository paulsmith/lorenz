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
	Kind          TurnKind
	Content       string
	ToolCalls     []llm.ToolCallData // assistant turn
	Results       []ToolResult       // tool results turn
	Reasoning     string             // assistant turn thinking text (for display)
	ThinkingParts []llm.ThinkingData // assistant turn thinking (preserved for round-tripping)
	Usage         llm.Usage          // assistant turn
	ResponseID    string             // assistant turn
	Timestamp     time.Time
}

// ToolResult holds the outcome of a single tool execution.
type ToolResult struct {
	ToolCallID string
	Content    string        // truncated output (sent to model)
	FullOutput string        // untruncated (sent in events)
	IsError    bool
	Duration   time.Duration
}

// convertHistory transforms the turn-based history into an llm.Message slice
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

	// Thinking goes first (matches Anthropic ordering).
	// Use ThinkingParts when available to preserve signatures and redacted blocks.
	if len(turn.ThinkingParts) > 0 {
		for _, tp := range turn.ThinkingParts {
			kind := llm.KindThinking
			if tp.Redacted {
				kind = llm.KindRedactedThinking
			}
			parts = append(parts, llm.ContentPart{
				Kind:     kind,
				Thinking: &tp,
			})
		}
	} else if turn.Reasoning != "" {
		// Fallback for turns created without ThinkingParts (e.g., older history).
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
