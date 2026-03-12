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
	SignatureDelta string          // thinking signature delta
	Redacted       bool            // true if this reasoning block is redacted
	ToolCall       *ToolCallData   // set on ToolCallStart/End
	FinishReason   *FinishReason   // set on Finish
	Usage          *Usage          // set on Finish
	ResponseMeta   *ResponseMeta   // set on StreamStart (ID, model, provider)
	Error          error           // set on Error
	Raw            json.RawMessage // raw provider event
}

// ResponseMeta carries response-level metadata from the provider.
type ResponseMeta struct {
	ID       string
	Model    string
	Provider string
}

// StreamAccumulator collects stream events into a Response.
type StreamAccumulator struct {
	parts                     []ContentPart
	currentText               string
	currentReasoning          string
	currentReasoningSignature string
	currentRedacted           bool
	currentToolCall           *ToolCallData
	currentToolArgs           string
	finishReason              FinishReason
	usage                     Usage
	id                        string
	model                     string
	provider                  string
}

// Process incorporates a stream event into the accumulator.
func (a *StreamAccumulator) Process(event StreamEvent) {
	switch event.Type {
	case EventStreamStart:
		if event.ResponseMeta != nil {
			a.id = event.ResponseMeta.ID
			a.model = event.ResponseMeta.Model
			a.provider = event.ResponseMeta.Provider
		}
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
		a.currentRedacted = event.Redacted
	case EventReasoningDelta:
		a.currentReasoning += event.ReasoningDelta
		a.currentReasoningSignature += event.SignatureDelta
	case EventReasoningEnd:
		if a.currentRedacted {
			a.parts = append(a.parts, ContentPart{
				Kind: KindRedactedThinking,
				Thinking: &ThinkingData{
					Text:     a.currentReasoning,
					Redacted: true,
				},
			})
		} else {
			a.parts = append(a.parts, ContentPart{
				Kind: KindThinking,
				Thinking: &ThinkingData{
					Text:      a.currentReasoning,
					Signature: a.currentReasoningSignature,
				},
			})
		}
		a.currentReasoning = ""
		a.currentRedacted = false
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
