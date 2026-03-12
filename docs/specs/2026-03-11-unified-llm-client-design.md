# Unified LLM Client Design

Design for the first layer of Attractor: a unified LLM client library in Go that abstracts across multiple LLM providers behind a single interface.

Based on the [Unified LLM Client Specification](https://github.com/strongdm/attractor/blob/main/unified-llm-spec.md) from strongdm/attractor, scoped to our constraints.

## Scope

**In scope (this phase):**
- Low-level API: `Client.Complete()` and `Client.Stream()`
- Core types (Message, Request, Response, StreamEvent, etc.)
- Middleware hook for cross-cutting concerns (SQLite persistence, logging)
- Anthropic adapter (Messages API, SSE streaming, auto-caching)
- Error handling with single error type + code enum
- SSE parser (shared utility)

**Out of scope (deferred):**
- High-level API (`Generate()`, `Stream()`, `GenerateObject()`) — the agent loop builds its own turn loop on the low-level API
- OpenAI and Gemini adapters — added after Anthropic is solid
- Retry logic — handled by the agent loop layer, not the client
- Audio, document content types — added when needed

## Constraints

- Go 1.26+, stdlib only (no third-party packages)
- All packages under `internal/` — no public API surface yet
- `iter.Seq[StreamEvent]` for streaming (pull-based, matches the underlying SSE I/O model)
- Single streaming dispatch path: `Complete()` is built on `Stream()` via accumulation
- SQLite persistence via middleware (not built into client core)

## Architecture

### Single Dispatch Path

Both `Complete()` and `Stream()` flow through the same middleware chain. `Complete()` is implemented by accumulating stream events:

```go
func (c *Client) Complete(ctx context.Context, req *Request) (*Response, error) {
    var acc StreamAccumulator
    for event := range c.Stream(ctx, req) {
        if event.Error != nil {
            return nil, event.Error
        }
        acc.Process(event)
    }
    return acc.Response(), nil
}
```

This means middleware authors write one function covering both paths. It also means the Anthropic adapter only implements `Stream()` — the native SSE path.

### Provider Interface

```go
type Provider interface {
    Name() string
    Stream(ctx context.Context, req *Request) iter.Seq[StreamEvent]
}
```

No `Complete()` on Provider. Streaming is the single dispatch path.

### Middleware

```go
type Middleware func(ctx context.Context, req *Request, next StreamFunc) iter.Seq[StreamEvent]
type StreamFunc func(ctx context.Context, req *Request) iter.Seq[StreamEvent]
```

Middleware wraps the stream dispatch. Registration order for request phase, reverse for response phase (onion pattern). SQLite persistence middleware observes events as they flow through — captures the full context window growth turn by turn.

## Core Types

### Message Model

```go
type Role int  // RoleSystem, RoleUser, RoleAssistant, RoleTool, RoleDeveloper

type ContentKind int  // KindText, KindImage, KindToolCall, KindToolResult, KindThinking, KindRedactedThinking

type ContentPart struct {
    Kind       ContentKind
    Text       string
    Image      *ImageData
    ToolCall   *ToolCallData
    ToolResult *ToolResultData
    Thinking   *ThinkingData
}

type Message struct {
    Role       Role
    Content    []ContentPart
    ToolCallID string
}
```

Convenience constructors: `SystemMsg()`, `UserMsg()`, `AssistantMsg()`, `ToolResultMsg()`.

### Request / Response

```go
type Request struct {
    Model           string
    Messages        []Message
    Provider        string
    Tools           []ToolDefinition
    ToolChoice      *ToolChoice
    Temperature     *float64
    MaxTokens       *int
    StopSequences   []string
    ReasoningEffort string
    ProviderOptions map[string]any
}

type Response struct {
    ID           string
    Model        string
    Provider     string
    Message      Message
    FinishReason FinishReason
    Usage        Usage
    Raw          json.RawMessage
}
```

`ToolDefinition` is passive (no execute handler) — tool execution is the agent loop's concern.

### Streaming

```go
type StreamEventType int  // EventStreamStart through EventError

type StreamEvent struct {
    Type           StreamEventType
    Delta          string
    ReasoningDelta string
    ToolCall       *ToolCallData
    FinishReason   *FinishReason
    Usage          *Usage
    Error          error
    Raw            json.RawMessage
}
```

`StreamAccumulator` collects events into a `Response`: concatenates text/reasoning deltas, assembles tool call arguments, captures usage and finish reason.

### Errors

Single error type with code enum:

```go
type ErrorCode int  // ErrAuthentication, ErrRateLimit, ErrServer, etc.

type Error struct {
    Code       ErrorCode
    Message    string
    Provider   string
    StatusCode int
    ErrorCode  string
    Retryable  bool
    RetryAfter float64
    Raw        json.RawMessage
    Cause      error
}
```

Retryability set per the spec: 429/5xx are retryable, 401/403/404/400 are not. Unknown status codes default to retryable.

### SSE Parser

Shared utility, provider-agnostic:

```go
func ParseSSE(ctx context.Context, r io.Reader) iter.Seq[SSEEvent]
```

Handles event/data lines, multi-line data, comment lines, blank line delimiters.

## Anthropic Adapter

Package: `internal/llm/anthropic`

### Request Translation

- System messages → `system` parameter (not in messages array)
- Developer messages merged into system
- Strict user/assistant alternation enforced (merge consecutive same-role messages)
- `max_tokens` required (default 4096)
- `anthropic-version: 2023-06-01` header
- `x-api-key` header for authentication
- ToolChoice: `auto`/`any`/`tool` with `name`, omit tools entirely for `none`
- Tool choice restricted to `auto`/`none` when thinking is enabled

### Auto-Caching

Inject `cache_control: {"type": "ephemeral"}` breakpoints (up to 4 allowed):
1. Last content block of system prompt
2. Last tool definition
3. End of conversation prefix

No beta header needed (prompt caching is GA). Disabled via `provider_options.anthropic.auto_cache = false`.

### SSE Event Mapping

| Anthropic SSE Event | StreamEvent |
|---|---|
| `message_start` | `EventStreamStart` (extract input token usage) |
| `content_block_start` (text) | `EventTextStart` |
| `content_block_delta` (text_delta) | `EventTextDelta` |
| `content_block_stop` (text) | `EventTextEnd` |
| `content_block_start` (tool_use) | `EventToolCallStart` |
| `content_block_delta` (input_json_delta) | `EventToolCallDelta` (extract from `partial_json` field) |
| `content_block_stop` (tool_use) | `EventToolCallEnd` |
| `content_block_start` (thinking) | `EventReasoningStart` |
| `content_block_delta` (thinking_delta) | `EventReasoningDelta` |
| `content_block_delta` (signature_delta) | Accumulate onto thinking block's Signature |
| `content_block_stop` (thinking) | `EventReasoningEnd` |
| `content_block_start` (redacted_thinking) | Pass through as opaque content |
| `message_delta` | Extract finish reason + cumulative output tokens |
| `message_stop` | `EventFinish` (with accumulated response) |
| `ping` | Silently ignored |
| `error` | `EventError` |

Notes:
- `output_tokens` in `message_delta` is cumulative, not incremental
- `stop_reason` values: `end_turn`, `stop_sequence`, `max_tokens`, `tool_use`
- Thinking type supports `"enabled"`, `"disabled"`, and `"adaptive"`
- Interleaved thinking beta header (`interleaved-thinking-2025-05-14`) needed for non-Opus models doing tool use + thinking — passable via `provider_options`

## Package Layout

```
internal/
  llm/
    types.go          — Message, ContentPart, Request, Response, Usage, etc.
    stream.go         — StreamEvent, StreamEventType, StreamAccumulator
    errors.go         — Error, ErrorCode, errorFromStatus
    client.go         — Client, Provider interface, Middleware, NewClient, FromEnv
    sse.go            — SSEEvent, ParseSSE
    anthropic/
      adapter.go      — Adapter, New, Option, implements Provider
      translate.go    — request/response translation, cache_control injection
```
