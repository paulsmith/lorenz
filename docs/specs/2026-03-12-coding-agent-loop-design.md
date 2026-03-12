# Coding Agent Loop Design

Design for the second layer of Attractor: an autonomous coding agent loop that uses the unified LLM client (`internal/llm`) to execute coding tasks via tool use.

Based on the [Coding Agent Loop Specification](https://github.com/strongdm/attractor/blob/main/coding-agent-loop-spec.md) from strongdm/attractor, scoped to our constraints.

## Scope

**In scope (this phase):**
- Session lifecycle: create, submit input, stream events, steer, abort
- Core agentic loop: LLM call → tool execution → loop until completion
- Built-in Anthropic-aligned tools: read_file, write_file, edit_file, shell, grep, glob
- Tool output truncation (per-tool char limits, line limits, head/tail modes)
- Loop detection (signature patterns + consecutive error heuristic)
- Steering and follow-up queues
- Subagents (child sessions with model/reasoning overrides)
- System prompt construction with jj context and project doc discovery
- Channel-based event delivery
- Retry logic with exponential backoff

**Out of scope (deferred):**
- Provider profile abstraction — Anthropic-only, extracted when a second provider arrives
- ExecutionEnvironment interface — direct filesystem/exec, extracted when Docker/remote needed
- MCP tool discovery
- Context compaction/summarization — host application's responsibility
- Approval/permission system for sensitive operations
- Sandbox/security policies

## Constraints

- Go 1.26+, stdlib only
- All packages under `internal/agent`
- Anthropic-only (no provider profile interface)
- Direct filesystem and exec (no execution environment interface)
- jj-first for version control context (fallback to git if jj unavailable)
- Channel-based event delivery to host (Bubbletea TUI)
- `internal/llm.Client` injected at construction — the agent loop owns its own turn loop using `Client.Stream()`

## Architecture

### Relationship to LLM Client

The agent loop builds on `internal/llm` but does not use `Client.Complete()`. It calls `Client.Stream()` directly, forwarding delta events to the host in real time while accumulating the response internally via `StreamAccumulator`. This gives the TUI live text streaming.

The agent manages its own turn loop because it needs to interleave: tool execution with truncation, steering injection, event emission, per-tool timeouts, loop detection, and subagent coordination. None of these fit into a generic SDK-level generate loop.

### Session

The `Session` is the central type. Created with an `llm.Client`, configuration, and working directory. Processing runs on a goroutine; events flow out on a buffered channel.

```go
type Session struct {
    id             string
    client         *llm.Client
    config         SessionConfig
    history        []Turn
    tools          *ToolRegistry
    events         chan SessionEvent
    steeringQueue  []string   // mutex-protected
    followUpQueue  []string   // mutex-protected
    subagents      map[string]*subagent
    state          SessionState
    workDir        string
}
```

### Public API

```go
// Construction
func New(client *llm.Client, workDir string, config SessionConfig) *Session

// Processing — starts internal goroutine
func (s *Session) Submit(input string)

// Event consumption
func (s *Session) Events() <-chan SessionEvent

// Mid-session interaction (goroutine-safe)
func (s *Session) Steer(message string)
func (s *Session) FollowUp(message string)
func (s *Session) Abort()

// Inspection
func (s *Session) State() SessionState
func (s *Session) ID() string

// Configuration (takes effect on next LLM call)
func (s *Session) SetReasoningEffort(effort ReasoningEffort)
func (s *Session) SetModel(model string)
```

`Submit()` is non-blocking — it starts processing and returns immediately. The caller reads `Events()` for progress. Calling `Submit()` while the session is already processing emits an error event.

## Session Configuration

```go
type SessionConfig struct {
    Model                  string            // e.g. ModelSonnet
    MaxTurns               int               // 0 = unlimited; session-wide ceiling across all Submit() calls
    MaxToolRoundsPerInput  int               // 0 = unlimited; caps tool rounds per individual Submit() call
    DefaultCommandTimeout  time.Duration     // default 10s
    MaxCommandTimeout      time.Duration     // default 10min
    ReasoningEffort        ReasoningEffort   // default ReasoningDefault
    ToolOutputLimits       map[string]int    // per-tool char limit overrides
    LoopDetectionWindow    int               // default 10
    ConsecutiveErrorLimit  int               // default 5
    MaxSubagentDepth       int               // default 1
    EventBufferSize        int               // channel buffer, default 256
    SystemPromptSuffix     string            // appended last (highest precedence)
}
```

### Reasoning Effort

```go
type ReasoningEffort int
const (
    ReasoningDefault ReasoningEffort = iota // provider default
    ReasoningLow
    ReasoningMedium
    ReasoningHigh
)
```

Converted to `llm.Request.ReasoningEffort` string when building requests: `ReasoningDefault` → `""` (omitted), `ReasoningLow` → `"low"`, `ReasoningMedium` → `"medium"`, `ReasoningHigh` → `"high"`.

**Prerequisite:** The Anthropic adapter (`internal/llm/anthropic/translate.go`) does not yet read `Request.ReasoningEffort`. This must be wired up before reasoning effort takes effect.

### Well-Known Models

```go
const (
    ModelSonnet = "claude-sonnet-4-20250514"
    ModelHaiku  = "claude-haiku-4-5-20251001"
    ModelOpus   = "claude-opus-4-6"
)
```

Any string is accepted — these are conveniences, not restrictions.

### Session States

```go
type SessionState int
const (
    StateIdle SessionState = iota
    StateProcessing
    StateAwaitingInput
    StateClosed
)
```

Transitions: Idle → Processing → Processing (tool loop) → Idle/AwaitingInput/Closed. AwaitingInput → Processing. Any → Closed (error/abort).

## Turn Types and History

Turns are the unit of conversation history. Tagged union via `Kind`:

```go
type TurnKind int
const (
    TurnUser TurnKind = iota
    TurnAssistant
    TurnToolResults
    TurnSteering
)

type Turn struct {
    Kind       TurnKind
    Content    string
    ToolCalls  []llm.ToolCallData  // assistant turn
    Results    []ToolResult        // tool results turn
    Reasoning  string              // assistant turn thinking
    Usage      llm.Usage           // assistant turn
    ResponseID string              // assistant turn
    Timestamp  time.Time
}

type ToolResult struct {
    ToolCallID string
    Content    string        // truncated output (sent to model)
    FullOutput string        // untruncated (sent in events)
    IsError    bool
    Duration   time.Duration
}
```

### History to Messages Conversion

- `TurnUser` → `llm.UserMsg()`
- `TurnAssistant` → assistant message with text + tool call content parts (plus thinking parts if present)
- `TurnToolResults` → one `llm.ToolResultMsg()` per result (these are `RoleTool` messages; the Anthropic adapter maps them to `"user"` role and merges consecutive same-role messages to satisfy strict alternation)
- `TurnSteering` → `llm.UserMsg()` (model sees steering as user input)

The assembled system prompt is prepended to the messages slice as `llm.SystemMsg()`. The Anthropic adapter extracts `RoleSystem` messages and passes them in the API's `system` parameter (not in the `messages` array).

## Core Agentic Loop

```
FUNCTION process_input(session, user_input):
    session.state = PROCESSING
    session.history.APPEND(UserTurn(user_input))
    drain_steering(session)
    round_count = 0

    LOOP:
        IF round_count >= max_tool_rounds_per_input: BREAK
        IF total_turns >= max_turns: BREAK
        IF abort_signaled: BREAK

        system_prompt = build_system_prompt(work_dir)
        messages = convert_history_to_messages(history)
        request = Request(model, messages, tools, reasoning_effort)

        // Stream LLM response, forwarding deltas to event channel
        response = stream_and_accumulate(request)
        session.history.APPEND(AssistantTurn(response))

        IF response.tool_calls IS EMPTY: BREAK

        round_count += 1
        results = execute_tool_calls(session, response.tool_calls)
        session.history.APPEND(ToolResultsTurn(results))

        drain_steering(session)

        IF detect_loop(session): inject_warning()

    // Iterative follow-up processing (avoids unbounded recursion)
    WHILE followup_queue NOT EMPTY:
        next_input = followup_queue.DEQUEUE()
        // Re-enter the loop above with next_input as user_input
        ...

    session.state = IDLE
```

The `stream_and_accumulate` function iterates `client.Stream()`, emits `EventAssistantTextStart`, `EventAssistantTextDelta`, `EventAssistantTextEnd` events in real time, and uses `StreamAccumulator` to build the final response.

### Stop Conditions

1. **Natural completion** — text-only response, no tool calls
2. **Round limit** — `MaxToolRoundsPerInput` reached
3. **Turn limit** — `MaxTurns` reached
4. **Abort** — `Abort()` called by host
5. **Unrecoverable error** — auth failure, context overflow

## Tool Registry and Built-in Tools

### Registry

```go
type ToolExecutor func(ctx context.Context, args json.RawMessage, workDir string) (string, error)

type registeredTool struct {
    definition llm.ToolDefinition
    executor   ToolExecutor
}

type ToolRegistry struct {
    tools map[string]registeredTool
}
```

Methods: `Register()`, `Unregister()`, `Get()`, `Definitions()` (returns `[]llm.ToolDefinition` for the LLM request). Name collisions resolved by latest-wins.

### Execution Pipeline

1. **Lookup** — find tool in registry; unknown tool → error result
2. **Validate** — `json.Unmarshal` into typed struct per tool
3. **Execute** — call executor with context (carries timeout/cancellation)
4. **Truncate** — character-based first, then line-based
5. **Emit** — `EventToolCallEnd` with full untruncated output
6. **Return** — truncated output as `ToolResult`

### Built-in Tools (Anthropic-Aligned)

#### read_file
- **Parameters:** `file_path` (required), `offset` (optional), `limit` (optional, default 2000 lines)
- **Returns:** Line-numbered content (`NNN | content` format)
- **Errors:** File not found, permission denied, binary file detected

#### write_file
- **Parameters:** `file_path` (required), `content` (required)
- **Returns:** Confirmation with bytes written
- **Behavior:** Creates parent directories as needed

#### edit_file
- **Parameters:** `file_path` (required), `old_string` (required), `new_string` (required), `replace_all` (optional, default false)
- **Returns:** Confirmation with replacement count
- **Errors:** File not found, `old_string` not found, ambiguous match (multiple matches when `replace_all` is false)

#### shell
- **Parameters:** `command` (required), `timeout_ms` (optional), `description` (optional)
- **Returns:** stdout + stderr combined, exit code, duration
- **Behavior:**
  - Runs via `/bin/bash -c`
  - Stdin closed (`/dev/null`) — prevents hanging on interactive input
  - Spawned in new process group for clean kill
  - Timeout: SIGTERM → wait 2s → SIGKILL
  - Default timeout from `SessionConfig.DefaultCommandTimeout` (10s), capped at `MaxCommandTimeout` (10min)
  - Environment variable filtering: excludes `*_API_KEY`, `*_SECRET`, `*_TOKEN`, `*_PASSWORD`, `*_CREDENTIAL` (case-insensitive). Always includes `PATH`, `HOME`, `USER`, `SHELL`, `LANG`, `TERM`, `TMPDIR`, `GOPATH`, `CARGO_HOME`, `NVM_DIR`.

#### grep
- **Parameters:** `pattern` (required), `path` (optional, default working dir), `glob_filter` (optional), `case_insensitive` (optional, default false), `max_results` (optional, default 100)
- **Returns:** Matching lines with file paths and line numbers
- **Behavior:** Uses `exec.Command("rg", ...)` if available, falls back to stdlib `regexp` + `fs.WalkDir`

#### glob
- **Parameters:** `pattern` (required), `path` (optional, default working dir)
- **Returns:** Matching file paths sorted by mtime descending
- **Behavior:** `filepath.Glob` or recursive equivalent for `**` patterns

## Tool Output Truncation

Character-based truncation runs first (handles pathological cases like 2-line files with 10MB lines). Line-based truncation runs second for readability.

### Character Truncation

```
FUNCTION truncate_output(output, max_chars, mode) -> String:
    IF LENGTH(output) <= max_chars: RETURN output

    IF mode == "head_tail":
        half = max_chars / 2
        removed = LENGTH(output) - max_chars
        RETURN output[0..half]
             + "\n\n[WARNING: Output truncated. " + removed + " characters removed from middle.]\n\n"
             + output[-half..]

    IF mode == "tail":
        removed = LENGTH(output) - max_chars
        RETURN "[WARNING: Output truncated. First " + removed + " characters removed.]\n\n"
             + output[-max_chars..]
```

### Line Truncation

```
FUNCTION truncate_lines(output, max_lines) -> String:
    lines = SPLIT(output, "\n")
    IF LENGTH(lines) <= max_lines: RETURN output

    head_count = max_lines / 2
    tail_count = max_lines - head_count
    omitted = LENGTH(lines) - head_count - tail_count

    RETURN JOIN(lines[0..head_count], "\n")
         + "\n[... " + omitted + " lines omitted ...]\n"
         + JOIN(lines[-tail_count..], "\n")
```

### Default Limits

| Tool | Max chars | Char mode | Max lines |
|------|----------|-----------|-----------|
| `read_file` | 50,000 | head/tail | — |
| `shell` | 30,000 | head/tail | 256 |
| `grep` | 20,000 | tail | 200 |
| `glob` | 20,000 | tail | 500 |
| `edit_file` | 10,000 | tail | — |
| `write_file` | 1,000 | tail | — |

Overridable via `SessionConfig.ToolOutputLimits`.

## Event System

Events flow from the session goroutine to the host via a buffered channel.

```go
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

type SessionEvent struct {
    Kind      EventKind
    Timestamp time.Time
    SessionID string
    Data      EventData
}

type EventData struct {
    Text           string
    ReasoningText  string          // ReasoningDelta
    ToolCallID     string
    ToolName       string
    ToolArgs       json.RawMessage
    ToolOutput     string          // ToolCallEnd — full untruncated output
    ToolError      string          // ToolCallEnd — error if failed
    Duration       time.Duration   // ToolCallEnd
    Usage          *llm.Usage      // cumulative usage
    FinishReason   string          // SessionEnd
    SubagentID     string          // SubagentStart/End
    SubagentTask   string          // SubagentStart
}
```

Key behaviors:

- **Streaming pass-through:** The loop iterates `client.Stream()` and forwards text/reasoning deltas as events in real time. The TUI gets live streaming; the loop accumulates internally.
- **Full output in events:** `EventToolCallEnd` carries the untruncated tool output. The model receives the truncated version.
- **Backpressure:** Channel buffer (default 256). If the host falls behind, the session blocks. Intentional — the session should not race ahead of the TUI.
- **Lifecycle events:** `EventSessionStart` on first `Submit()`, `EventSessionEnd` on close.
- **Subagent events:** Child session events forwarded to parent's channel with the child's session ID, so the TUI can distinguish sources.

## System Prompt and Project Doc Discovery

### Layered Construction

Assembled in order (later layers take precedence):

1. **Base instructions** — Anthropic-aligned prompt covering identity, tool usage conventions, `edit_file` format rules, coding best practices. Hardcoded string constant mirroring Claude Code's prompt structure.
2. **Environment context** — generated at session start (see below).
3. **Tool descriptions** — passed as the `tools` parameter on `llm.Request`; a summary is also included in the system prompt.
4. **Project instructions** — discovered from filesystem (see below).
5. **User overrides** — `SessionConfig.SystemPromptSuffix`, appended last.

### Environment Context

Generated once at session start:

```
Working directory: /path/to/project
Is jj repository: true
jj bookmark: main
Platform: darwin
OS version: Darwin 24.6.0
Today's date: 2026-03-12
Model: claude-sonnet-4-20250514
```

### jj Context Snapshot

Captured at session start for initial orientation. The model can run `jj` via shell for live state.

- Workspace root: `jj workspace root`
- Current bookmark: `jj log -r @ --no-graph -T 'bookmarks'`
- Short status: `jj status`
- Recent commits: `jj log --no-graph -r ::@ -n 5`
- Fallback: if `jj` is not available, use git equivalents (`git rev-parse --show-toplevel`, etc.)

### Project Doc Discovery

Walk from jj workspace root (or working directory if not in a repo) to the current working directory. At each directory level, load:

- `AGENTS.md` (always loaded)
- `CLAUDE.md` (Anthropic-aligned)

Loading rules:
- Root-level files loaded first
- Subdirectory files appended (deeper = higher precedence)
- 32KB total byte budget; truncate with `[Project instructions truncated at 32KB]` if exceeded
- Missing files silently skipped

Implementation: `discoverProjectDocs(workDir string) string` finds the workspace root, walks the path segments, reads matching files, concatenates with headers indicating source path.

## Loop Detection

Two heuristics, both injecting steering warnings.

### Signature Pattern Detection

Track tool call signatures (tool name + FNV hash of arguments) over a sliding window.

```go
type toolSignature struct {
    name     string
    argsHash uint64
}
```

After each tool results turn, extract signatures from the last N rounds (default: `LoopDetectionWindow = 10`). Check for repeating patterns of length 1, 2, and 3:

- Length 1: same call repeated (A A A)
- Length 2: two-call cycle (A B A B A B)
- Length 3: three-call cycle (A B C A B C)

A pattern must repeat at least 3 times to trigger.

### Consecutive Error Detection

If the last N tool results (default: `ConsecutiveErrorLimit = 5`) are all `IsError: true`, trigger regardless of whether signatures match. Catches "flailing" where the model tries different arguments that all fail.

### Response

On either trigger:
1. Emit `EventLoopDetection` event
2. Inject a `TurnSteering` into history telling the model it's in a loop, what the pattern is, and to try a different approach

The steering nudges the model; `MaxToolRoundsPerInput` provides the hard stop.

## Steering and Follow-up

### Steering

- `Steer(message)` queues a message (mutex-protected slice)
- The loop drains the queue at two points: before the first LLM call, and after each tool results turn
- Each drained message becomes a `TurnSteering` in history
- Converted to user-role messages for the LLM
- `EventSteeringInjected` emitted for each

### Follow-up

- `FollowUp(message)` queues a message (mutex-protected slice)
- Checked after the current input's loop exits, before transitioning to Idle
- If non-empty, dequeues the first message and processes it as a new input cycle
- Triggers a full new processing cycle with its own round counter
- Implementation note: use an iterative outer loop (not recursion) to avoid unbounded stack depth if many follow-ups are queued

### Thread Safety

`Steer()`, `FollowUp()`, `Abort()`, `Events()`, `State()` are safe to call from any goroutine. The loop goroutine is the sole writer to `history` and `state`. The queues are the synchronization boundary.

## Subagents

A subagent is a child `Session` with its own goroutine, history, and event channel, sharing the parent's working directory.

### Subagent Tools

| Tool | Parameters | Notes |
|------|-----------|-------|
| `spawn_agent` | `task` (required), `working_dir?`, `model?`, `reasoning_effort?`, `max_turns?` | Returns agent ID |
| `send_input` | `agent_id`, `message` | Calls `FollowUp()` on child session; queued for processing after child's current input completes. Returns error if child has already finished. |
| `wait` | `agent_id` | Blocks until subagent completes, returns final output |
| `close_agent` | `agent_id` | Terminates subagent (cancel stream, kill processes) |

### Lifecycle

```go
type subagent struct {
    id      string
    session *Session
    result  chan subagentResult
}

type subagentResult struct {
    output    string
    success   bool
    turnsUsed int
}
```

- `spawn_agent` creates a child `Session` inheriting parent defaults, overriding `Model`, `ReasoningEffort`, and `MaxTurns` as specified
- Child runs on its own goroutine
- Child shares parent's filesystem (same working dir or subdirectory)
- Child gets its own tool registry with the same built-in tools but no subagent tools (depth limiting via `MaxSubagentDepth`, default 1)
- Child events forwarded to parent's event channel with child's session ID
- `wait` blocks the parent's tool execution until the child finishes, returns child's final assistant text as tool result

### Use Cases

- Quick summarization (Haiku model, low reasoning effort)
- Documentation research (different model or reasoning effort)
- Focused subtask (scoped working directory)
- Test execution in parallel with continued planning

## Error Handling

### Tool-Level Errors (Recoverable)

Tool executor returns error → `ToolResult{IsError: true}` → model receives error as tool result content and can recover.

| Error | Recovery |
|-------|---------|
| File not found | Model searches for correct path |
| Edit conflict (old_string not found/ambiguous) | Model re-reads file, retries |
| Shell non-zero exit | Model inspects output, fixes |
| Shell timeout | Model retries with longer timeout |
| Malformed arguments | Model fixes arguments |
| Unknown tool | Error message lists available tools |

### Session-Level Errors

LLM errors arrive via `StreamEvent.Error`. The agent loop extracts the underlying `*llm.Error` using `errors.AsType[*llm.Error](err)` and uses the `Retryable` field to decide retry behavior — this avoids duplicating the retryability classification already defined in the LLM client's `classifyStatus`.

| Condition | Behavior |
|-----------|----------|
| `err.Retryable == true` | Exponential backoff: 1s, 2s, 4s (max 3 attempts) |
| `err.Code == ErrAuthentication` | Emit `EventError`, session → Closed (no retry) |
| `err.Code == ErrContextLength` | Emit `EventError`, session → Closed (no retry) |
| Other non-retryable | Emit `EventError`, session → Closed |

Retry logic lives in the agent loop. After exhausting retries, emit `EventError` and close.

### Graceful Shutdown

`Abort()` triggers:

1. Set abort flag (checked at each loop iteration)
2. Cancel context passed to `client.Stream()`
3. SIGTERM to all running shell process groups
4. Wait 2 seconds
5. SIGKILL remaining processes
6. Close all subagents
7. Flush pending events
8. Emit `EventSessionEnd` with reason "aborted"
9. State → Closed, close event channel

## Package Layout

```
internal/agent/
  session.go        — Session, SessionConfig, SessionState, New(), Submit()
  turn.go           — Turn, TurnKind, ToolResult, history-to-messages conversion
  tools.go          — ToolRegistry, ToolExecutor, dispatch, truncation
  tools_builtin.go  — read_file, write_file, edit_file, shell, grep, glob
  tools_subagent.go — spawn_agent, send_input, wait, close_agent
  events.go         — SessionEvent, EventKind, EventData
  prompt.go         — system prompt assembly, project doc discovery, jj/env context
  loop.go           — loop detection (signature patterns + consecutive errors)
  steering.go       — steer/follow-up queue draining
```
