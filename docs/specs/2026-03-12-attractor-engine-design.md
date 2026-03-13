# Attractor Engine Design

Design for the third layer of Attractor: a DOT-graph pipeline runner that orchestrates multi-stage AI workflows using directed graphs.

Based on the [Attractor Specification](https://github.com/strongdm/attractor/blob/main/attractor-spec.md) from strongdm/attractor, scoped to our constraints.

## Scope

**In scope (this phase):**
- Custom recursive descent DOT parser (`internal/dot`)
- Graph model: nodes, edges, typed attributes, subgraphs, defaults
- Validation with diagnostics (error/warning/info severity)
- Execution engine: core loop, edge selection (5-step priority)
- Context key-value store
- Outcome model (SUCCESS, FAIL, PARTIAL_SUCCESS, RETRY, SKIPPED)
- Handlers: start, exit, codergen, conditional
- CodergenBackend interface backed by `internal/agent.Session`
- Condition expression evaluator (`=`, `!=`, `&&`)
- Variable expansion (`$goal`)
- Run directory structure (prompt.md, response.md, status.json per node)
- Event stream for TUI consumption

**Out of scope (deferred):**
- Checkpoint/resume
- Retry logic with backoff — nodes execute once; failure routes to fail edge or terminates
- Goal gate enforcement
- Model stylesheet parser
- Human-in-the-loop (Interviewer, `wait.human` handler)
- Parallel/fan-in handlers
- Context fidelity modes
- Thread/session reuse
- Artifact store
- Tool handler
- Manager loop handler
- HTTP server mode

## Constraints

- Go 1.26+, stdlib only
- All packages under `internal/`
- TUI-only (no HTTP/web)
- `internal/agent.Session` is the CodergenBackend — the agent loop from Phase 2 executes LLM tasks with tools
- `internal/llm.Client` injected into the agent session, not directly used by the engine

## Architecture

### Package Boundaries

Two packages with a clean dependency direction:

- `internal/dot` — standalone DOT parser. No engine dependencies. Produces a `Graph` model from DOT source text.
- `internal/engine` — execution engine. Depends on `internal/dot` for the graph model and `internal/agent` for the codergen backend.

The parser is purely syntactic. Attribute values are stored as strings in the graph model. The engine layer parses them into typed values (int, bool, Duration) as needed via convenience accessors.

### Relationship to Prior Layers

The engine builds on the agent loop (Phase 2) and LLM client (Phase 1):

```
internal/engine  →  internal/agent  →  internal/llm
       ↓
  internal/dot
```

Each codergen node creates an `agent.Session`, submits the node's prompt, and drains events until the session completes. The engine does not call `llm.Client` directly — all LLM interaction is mediated through the agent loop, which provides tools, loop detection, and streaming.

## DOT Parser (`internal/dot`)

### Supported Subset

The parser accepts the DOT subset from the spec: `digraph` only, directed edges (`->`), typed attribute values, subgraphs, node/edge default blocks, comments.

Key constraints:
- One `digraph` per input. Multiple graphs, undirected graphs, and `strict` rejected.
- Bare identifiers for node IDs: `[A-Za-z_][A-Za-z0-9_]*`.
- Commas required between attributes inside `[...]` blocks.
- Both `//` line and `/* */` block comments stripped.
- Semicolons optional.

### Lexer

Token-based lexer tracking line/column for error messages.

```go
type tokenKind int

const (
    tokEOF tokenKind = iota
    tokIdent         // bare identifier
    tokString        // double-quoted string with escape sequences
    tokInt           // optional sign + digits
    tokFloat         // decimal number
    tokBool          // true, false
    tokDuration      // integer + unit suffix (ms, s, m, h, d)
    tokArrow         // ->
    tokLBrace        // {
    tokRBrace        // }
    tokLBracket      // [
    tokRBracket      // ]
    tokEquals        // =
    tokComma         // ,
    tokSemicolon     // ;
)

type token struct {
    kind tokenKind
    text string
    pos  position
}

type position struct {
    line   int
    column int
}
```

Keywords (`digraph`, `subgraph`, `graph`, `node`, `edge`) are recognized as identifiers and distinguished by the parser based on context.

### Parser

Recursive descent, single public entry point:

```go
func Parse(input string) (*Graph, error)
```

The parser handles:
- Graph-level attribute declarations: `goal = "..."` (top-level `key = value`) and `graph [key=value, ...]`
- Node/edge default blocks: `node [...]`, `edge [...]` — defaults apply to subsequent declarations within their scope (subgraph scope resets on exit)
- Node statements: `identifier [attrs]`
- Edge statements including chains: `A -> B -> C [attrs]` expands to edges A→B and B→C, both sharing the attribute block
- Subgraphs: `subgraph name { ... }` — contents flattened into parent graph, scoped defaults applied to contained nodes, class name derived from subgraph label (lowercased, spaces to hyphens, non-alphanumeric stripped)

### Graph Model

```go
type Graph struct {
    Name  string
    Nodes map[string]*Node
    Edges []*Edge
    Attrs map[string]string
}

type Node struct {
    ID      string
    Attrs   map[string]string
    Classes []string // derived from class attr + enclosing subgraph labels
}

type Edge struct {
    From  string
    To    string
    Attrs map[string]string
}
```

Convenience accessors on `Graph`:
- `Goal() string` — `attrs["goal"]`
- `Label() string` — `attrs["label"]`
- `OutgoingEdges(nodeID string) []*Edge`

Convenience accessors on `Node`:
- `Label() string` — falls back to ID
- `Shape() string` — defaults to `"box"`
- `Prompt() string`
- `Type() string`
- `BoolAttr(key string) bool` — parses `"true"`/`"false"`
- `IntAttr(key string, defaultVal int) int`
- `DurationAttr(key string) time.Duration`

Convenience accessors on `Edge`:
- `Label() string`
- `Condition() string`
- `Weight() int` — defaults to 0

## Execution Engine (`internal/engine`)

### Handler Interface

```go
type Handler interface {
    Execute(ctx context.Context, node *dot.Node, ec *ExecutionContext) (*Outcome, error)
}
```

`ExecutionContext` bundles everything a handler needs:

```go
type ExecutionContext struct {
    PipelineCtx *Context     // thread-safe key-value store
    Graph       *dot.Graph
    LogsRoot    string
    Events      EventEmitter
}
```

### Handler Registry

Maps type strings to handler instances. Resolution order:

1. Explicit `type` attribute on the node
2. Shape-based mapping (see table below)
3. Default handler (codergen)

```go
type handlerRegistry struct {
    handlers       map[string]Handler
    defaultHandler Handler
}

func (r *handlerRegistry) register(typeStr string, h Handler)
func (r *handlerRegistry) resolve(node *dot.Node) Handler
```

Shape-to-handler-type mapping (this phase):

| Shape       | Handler Type  | Behavior                              |
|-------------|---------------|---------------------------------------|
| `Mdiamond`  | `start`       | No-op, returns SUCCESS                |
| `Msquare`   | `exit`        | No-op, returns SUCCESS                |
| `box`       | `codergen`    | LLM task via CodergenBackend          |
| `diamond`   | `conditional` | No-op; engine evaluates edge conditions |

### Built-in Handlers

**Start/Exit** — return `Outcome{Status: StatusSuccess}` immediately.

**Conditional** — returns SUCCESS with a note. The engine's edge selection evaluates conditions on outgoing edges. Routing logic stays in the engine where it is deterministic and inspectable.

**Codergen** — the handler that invokes the LLM via `CodergenBackend`:

1. Build prompt from `node.Prompt()` (falls back to `node.Label()`), expand `$goal`
2. Create stage directory `{logs_root}/{node_id}/`
3. Write `prompt.md`
4. Call `backend.Run(ctx, node, prompt, ec)`
5. Write `response.md` and `status.json`
6. Return the outcome

### CodergenBackend

```go
type CodergenBackend interface {
    Run(ctx context.Context, node *dot.Node, prompt string, ec *ExecutionContext) (*Outcome, error)
}
```

The agent-backed implementation:

1. Creates an `agent.Session` with the engine's `llm.Client` and working directory
2. Calls `session.Submit(prompt)`
3. Drains `session.Events()`, forwarding agent streaming events to the engine's event emitter so the TUI gets live LLM output
4. On completion, extracts the final assistant text
5. Returns an `Outcome` with `ContextUpdates` for `last_stage` (node ID) and `last_response` (truncated to 200 chars)
6. If the agent session errors, returns `Outcome{Status: StatusFail, FailureReason: ...}`

### Outcome

```go
type Status int

const (
    StatusSuccess Status = iota
    StatusFail
    StatusPartialSuccess
    StatusRetry
    StatusSkipped
)

type Outcome struct {
    Status           Status
    PreferredLabel   string
    SuggestedNextIDs []string
    ContextUpdates   map[string]string
    Notes            string
    FailureReason    string
}
```

`status.json` serialization matches the spec's status file contract:

```json
{
    "outcome": "success",
    "preferred_next_label": "",
    "suggested_next_ids": [],
    "context_updates": {"last_stage": "plan"},
    "notes": "Stage completed: plan"
}
```

### Context

Thread-safe key-value store. Values are strings for simplicity and serializability.

```go
type Context struct {
    mu     sync.RWMutex
    values map[string]string
}

func NewContext() *Context
func (c *Context) Set(key, value string)
func (c *Context) Get(key string) (string, bool)
func (c *Context) GetDefault(key, defaultVal string) string
func (c *Context) Snapshot() map[string]string
func (c *Context) ApplyUpdates(updates map[string]string)
```

Built-in context keys set by the engine:

| Key              | Set By  | Description                           |
|------------------|---------|---------------------------------------|
| `outcome`        | Engine  | Last handler outcome status           |
| `preferred_label`| Engine  | Last handler's preferred edge label   |
| `graph.goal`     | Engine  | Mirrored from graph `goal` attribute  |
| `current_node`   | Engine  | ID of the currently executing node    |
| `last_stage`     | Handler | ID of the last completed stage        |
| `last_response`  | Handler | Truncated text of the last LLM response |

### Core Execution Loop

```go
func (e *Engine) Run(ctx context.Context, g *dot.Graph, opts RunOptions) (*RunResult, error)

type RunOptions struct {
    LogsRoot string
    Backend  CodergenBackend
}

type RunResult struct {
    Status         Status
    CompletedNodes []string
    FinalContext   map[string]string
}
```

The loop:

```
FUNCTION run(graph, opts):
    diagnostics = validate(graph)
    IF any error-severity diagnostics: RETURN error

    context = new Context()
    mirror graph.goal into context

    current = find_start_node(graph)  // shape=Mdiamond
    create logs_root directory

    emit PipelineStarted

    LOOP:
        IF is_terminal(current):  // shape=Msquare
            BREAK

        handler = registry.resolve(current)
        emit StageStarted(current.id)

        outcome, err = handler.Execute(ctx, current, execution_context)
        IF err != nil:
            emit StageFailed
            emit PipelineFailed
            RETURN error

        // Record
        completed_nodes.append(current.id)
        write status.json

        // Update context
        context.Set("outcome", outcome.Status.String())
        context.Set("current_node", current.id)
        IF outcome.PreferredLabel != "":
            context.Set("preferred_label", outcome.PreferredLabel)
        context.ApplyUpdates(outcome.ContextUpdates)

        emit StageCompleted(current.id)

        // Select next edge
        next_edge = select_edge(current, outcome, context, graph)
        IF next_edge is nil:
            IF outcome.Status == StatusFail:
                emit PipelineFailed
                RETURN error "stage failed with no outgoing fail edge"
            BREAK

        current = graph.Nodes[next_edge.To]

    emit PipelineCompleted
    RETURN RunResult
```

No retry logic — handlers execute once. A FAIL outcome looks for a condition-matched fail edge; if none exists, the pipeline terminates.

### Edge Selection

Five-step priority, matching the spec:

```go
func selectEdge(node *dot.Node, outcome *Outcome, ctx *Context, g *dot.Graph) *dot.Edge
```

1. **Condition-matched edges** — evaluate each edge's `condition` against outcome and context. Among matches, pick best by weight then lexical target ID.
2. **Preferred label match** — if outcome has `PreferredLabel`, find edge whose normalized label matches. Normalization: lowercase, trim whitespace, strip accelerator prefixes (`[Y] `, `Y) `, `Y - `).
3. **Suggested next IDs** — match edge target node IDs against `SuggestedNextIDs`.
4. **Highest weight** among unconditional edges.
5. **Lexical tiebreak** on target node ID.

### Condition Evaluator

Parses and evaluates the minimal condition language.

```go
func EvaluateCondition(expr string, outcome *Outcome, ctx *Context) (bool, error)
```

Grammar: `clause && clause && ...` where each clause is `key=value` or `key!=value`.

Key resolution:
- `outcome` → outcome status as lowercase string (`success`, `fail`, etc.)
- `preferred_label` → outcome's preferred label
- `context.*` → context lookup (also tries without `context.` prefix)
- Bare key → direct context lookup
- Missing keys resolve to empty string

### Variable Expansion

Simple string replacement applied to node prompts before execution:

```go
func expandVariables(prompt string, g *dot.Graph, ctx *Context) string
```

The only built-in variable is `$goal`, replaced with `graph.Goal()`.

### Validation

```go
func Validate(g *dot.Graph) []Diagnostic

type Severity int

const (
    SeverityError Severity = iota
    SeverityWarning
    SeverityInfo
)

type Diagnostic struct {
    Rule     string
    Severity Severity
    Message  string
    NodeID   string
    Edge     *[2]string // [from, to] or nil
    Fix      string
}
```

Built-in lint rules:

| Rule ID              | Severity | Description                                              |
|----------------------|----------|----------------------------------------------------------|
| `start_node`         | ERROR    | Exactly one start node (shape=Mdiamond)                  |
| `terminal_node`      | ERROR    | At least one terminal node (shape=Msquare)               |
| `reachability`       | ERROR    | All nodes reachable from start via BFS                   |
| `edge_target_exists` | ERROR    | Every edge target references an existing node ID         |
| `start_no_incoming`  | ERROR    | Start node has no incoming edges                         |
| `exit_no_outgoing`   | ERROR    | Exit node has no outgoing edges                          |
| `condition_syntax`   | ERROR    | Edge conditions parse without errors                     |
| `type_known`         | WARNING  | Node `type` values recognized by handler registry        |
| `prompt_on_llm_nodes`| WARNING  | Codergen nodes have non-empty `prompt` or `label`        |

### Events

Channel-based event delivery, consistent with the agent layer's pattern:

```go
type EngineEventKind int

const (
    EventPipelineStarted EngineEventKind = iota
    EventPipelineCompleted
    EventPipelineFailed
    EventStageStarted
    EventStageCompleted
    EventStageFailed
)

type EngineEvent struct {
    Kind      EngineEventKind
    Timestamp time.Time
    NodeID    string
    Data      EngineEventData
}

type EngineEventData struct {
    PipelineName string          // PipelineStarted
    Duration     time.Duration   // StageCompleted, PipelineCompleted
    Error        string          // StageFailed, PipelineFailed
    Outcome      *Outcome        // StageCompleted
}
```

The codergen handler forwards `agent.SessionEvent` values through the engine's event emitter, so the TUI receives live streaming text from LLM calls within pipeline nodes. The engine wraps agent events with the pipeline/stage context so the TUI can distinguish sources.

### Run Directory

Each pipeline execution produces:

```
{logs_root}/
    manifest.json               // pipeline name, goal, start time
    {node_id}/
        prompt.md               // rendered prompt sent to LLM
        response.md             // LLM response text
        status.json             // serialized Outcome
```

`manifest.json` contains pipeline metadata written at initialization:

```json
{
    "name": "my_pipeline",
    "goal": "Implement feature X",
    "started_at": "2026-03-12T10:30:00Z"
}
```

## Package Layout

```
internal/
  dot/
    token.go                    // tokenKind, token, position
    lexer.go                    // lexer, comment stripping, line/column tracking
    parser.go                   // Parse(), recursive descent
    graph.go                    // Graph, Node, Edge, convenience accessors
  engine/
    engine.go                   // Engine, Run(), RunOptions, RunResult
    handler.go                  // Handler interface, handlerRegistry, shape mapping
    handler_start.go            // start and exit handlers
    handler_codergen.go         // codergen handler, CodergenBackend interface
    handler_conditional.go      // conditional handler
    context.go                  // Context (thread-safe key-value store)
    outcome.go                  // Outcome, Status, status.json serialization
    edge.go                     // selectEdge(), label normalization
    condition.go                // EvaluateCondition(), clause parsing
    validate.go                 // Validate(), Diagnostic, Severity, built-in rules
    events.go                   // EngineEvent, EngineEventKind, EventEmitter
```
