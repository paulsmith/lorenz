package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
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
	apiKey     string
	baseURL    string
	maxTokens  int
	autoCache  bool
	httpClient *http.Client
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
				if seconds, parseErr := strconv.ParseFloat(ra, 64); parseErr == nil {
					e.RetryAfter = seconds
				}
			}
			yield(llm.StreamEvent{Type: llm.EventError, Error: e})
			return
		}

		// Parse SSE stream and translate to llm.StreamEvent
		processSSE(ctx, resp.Body, yield)
	}
}

func processSSE(ctx context.Context, body io.Reader, yield func(llm.StreamEvent) bool) {
	var usage llm.Usage
	var stopReason string
	var blockTypes []string // tracks content block type by index

	for sse := range llm.ParseSSE(ctx, body) {
		if sse.Err != nil {
			yield(llm.StreamEvent{
				Type: llm.EventError,
				Error: &llm.Error{
					Code:     llm.ErrStream,
					Message:  "SSE read error: " + sse.Err.Error(),
					Provider: "anthropic",
					Cause:    sse.Err,
				},
			})
			return
		}

		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(sse.Data), &raw); err != nil {
			yield(llm.StreamEvent{
				Type: llm.EventError,
				Error: &llm.Error{
					Code:     llm.ErrStream,
					Message:  "failed to parse SSE event: " + err.Error(),
					Provider: "anthropic",
				},
			})
			return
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
						InputTokens            int `json:"input_tokens"`
						CacheReadInputTokens   int `json:"cache_read_input_tokens"`
						CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			json.Unmarshal([]byte(sse.Data), &msg)
			usage.InputTokens = msg.Message.Usage.InputTokens
			usage.CacheReadTokens = msg.Message.Usage.CacheReadInputTokens
			usage.CacheWriteTokens = msg.Message.Usage.CacheCreationInputTokens
			if !yield(llm.StreamEvent{
				Type: llm.EventStreamStart,
				ResponseMeta: &llm.ResponseMeta{
					ID:       msg.Message.ID,
					Model:    msg.Message.Model,
					Provider: "anthropic",
				},
				Raw: json.RawMessage(sse.Data),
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
				if !yield(llm.StreamEvent{Type: llm.EventReasoningStart, Redacted: true, Raw: json.RawMessage(sse.Data)}) {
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
				if !yield(llm.StreamEvent{
					Type:           llm.EventReasoningDelta,
					SignatureDelta: delta.Delta.Signature,
					Raw:            json.RawMessage(sse.Data),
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
			usage.OutputTokens = md.Usage.OutputTokens // cumulative, not incremental
			stopReason = md.Delta.StopReason

		case "message_stop":
			usage.TotalTokens = usage.InputTokens + usage.OutputTokens
			if !yield(llm.StreamEvent{
				Type:         llm.EventFinish,
				FinishReason: mapStopReason(stopReason),
				Usage:        &usage,
				Raw:          json.RawMessage(sse.Data),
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
					Code:         llm.ErrServer,
					Message:      errData.Error.Message,
					Provider:     "anthropic",
					ProviderCode: errData.Error.Type,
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
