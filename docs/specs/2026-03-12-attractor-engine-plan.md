# Attractor Engine Implementation Plan

> **For agentic workers:** REQUIRED: Use superpowers:subagent-driven-development (if subagents available) or superpowers:executing-plans to implement this plan. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a DOT-graph pipeline runner that parses DOT files and executes multi-stage AI workflows via the existing agent loop.

**Architecture:** Two packages — `internal/dot` (standalone recursive descent parser producing a Graph model) and `internal/engine` (execution engine consuming the graph, dispatching to handlers, routing via edge selection). The codergen handler delegates to `internal/agent.Session` for LLM tasks with tools.

**Tech Stack:** Go 1.26+, stdlib only. Module: `github.com/paulsmith/attractor`.

---

## File Structure

### `internal/dot/` — DOT Parser

| File | Responsibility |
|------|---------------|
| `token.go` | Token types, position tracking |
| `lexer.go` | Lexer: tokenization, comment stripping, line/column |
| `lexer_test.go` | Lexer tests |
| `graph.go` | Graph, Node, Edge types with convenience accessors |
| `graph_test.go` | Graph model tests |
| `parser.go` | Recursive descent parser: `Parse(string) (*Graph, error)` |
| `parser_test.go` | Parser tests (simple → complex DOT inputs) |

### `internal/engine/` — Execution Engine

| File | Responsibility |
|------|---------------|
| `context.go` | Thread-safe key-value Context |
| `context_test.go` | Context tests |
| `outcome.go` | Outcome, Status enum, status.json serialization |
| `outcome_test.go` | Outcome tests |
| `condition.go` | Condition expression evaluator |
| `condition_test.go` | Condition evaluator tests |
| `validate.go` | Validate(), Diagnostic, Severity, built-in lint rules |
| `validate_test.go` | Validation tests |
| `handler.go` | Handler interface, handlerRegistry, shape mapping |
| `handler_start.go` | Start and exit handlers |
| `handler_conditional.go` | Conditional handler |
| `handler_codergen.go` | Codergen handler, CodergenBackend interface |
| `edge.go` | selectEdge(), label normalization |
| `edge_test.go` | Edge selection tests |
| `events.go` | EngineEvent, EngineEventKind, EventEmitter |
| `engine.go` | Engine, Run(), RunOptions, RunResult, core loop |
| `engine_test.go` | Integration tests for the engine |

---

## Chunk 1: DOT Parser

### Task 1: Token Types

**Files:**
- Create: `internal/dot/token.go`

- [ ] **Step 1: Define token types**

```go
package dot

import "fmt"

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokString
	tokInt
	tokFloat
	tokBool
	tokDuration
	tokArrow    // ->
	tokLBrace   // {
	tokRBrace   // }
	tokLBracket // [
	tokRBracket // ]
	tokEquals   // =
	tokComma    // ,
	tokSemicolon // ;
)

func (k tokenKind) String() string {
	switch k {
	case tokEOF:
		return "EOF"
	case tokIdent:
		return "identifier"
	case tokString:
		return "string"
	case tokInt:
		return "integer"
	case tokFloat:
		return "float"
	case tokBool:
		return "boolean"
	case tokDuration:
		return "duration"
	case tokArrow:
		return "'->' "
	case tokLBrace:
		return "'{'"
	case tokRBrace:
		return "'}'"
	case tokLBracket:
		return "'['"
	case tokRBracket:
		return "']'"
	case tokEquals:
		return "'='"
	case tokComma:
		return "','"
	case tokSemicolon:
		return "';'"
	default:
		return fmt.Sprintf("token(%d)", k)
	}
}

type position struct {
	line   int
	column int
}

func (p position) String() string {
	return fmt.Sprintf("%d:%d", p.line, p.column)
}

type token struct {
	kind tokenKind
	text string
	pos  position
}
```

- [ ] **Step 2: Commit**

```bash
jj desc -m "Add DOT token types"
jj new
```

---

### Task 2: Lexer

**Files:**
- Create: `internal/dot/lexer.go`
- Create: `internal/dot/lexer_test.go`

- [ ] **Step 1: Write lexer tests**

```go
package dot

import "testing"

func TestLexerSimpleTokens(t *testing.T) {
	input := `digraph { A -> B }`
	l := newLexer(input)

	want := []struct {
		kind tokenKind
		text string
	}{
		{tokIdent, "digraph"},
		{tokLBrace, "{"},
		{tokIdent, "A"},
		{tokArrow, "->"},
		{tokIdent, "B"},
		{tokRBrace, "}"},
		{tokEOF, ""},
	}

	for _, w := range want {
		tok := l.next()
		if tok.kind != w.kind {
			t.Fatalf("got kind %v, want %v (text=%q)", tok.kind, w.kind, tok.text)
		}
		if tok.text != w.text {
			t.Fatalf("got text %q, want %q", tok.text, w.text)
		}
	}
}

func TestLexerStringEscapes(t *testing.T) {
	input := `"hello\nworld" "tab\there" "quote\"inside"`
	l := newLexer(input)

	want := []string{"hello\nworld", "tab\there", "quote\"inside"}
	for _, w := range want {
		tok := l.next()
		if tok.kind != tokString {
			t.Fatalf("got kind %v, want string", tok.kind)
		}
		if tok.text != w {
			t.Fatalf("got %q, want %q", tok.text, w)
		}
	}
}

func TestLexerNumbers(t *testing.T) {
	input := `42 -1 3.14 0.5`
	l := newLexer(input)

	want := []struct {
		kind tokenKind
		text string
	}{
		{tokInt, "42"},
		{tokInt, "-1"},
		{tokFloat, "3.14"},
		{tokFloat, "0.5"},
	}
	for _, w := range want {
		tok := l.next()
		if tok.kind != w.kind || tok.text != w.text {
			t.Fatalf("got (%v, %q), want (%v, %q)", tok.kind, tok.text, w.kind, w.text)
		}
	}
}

func TestLexerDurations(t *testing.T) {
	input := `900s 15m 2h 250ms 1d`
	l := newLexer(input)

	want := []string{"900s", "15m", "2h", "250ms", "1d"}
	for _, w := range want {
		tok := l.next()
		if tok.kind != tokDuration {
			t.Fatalf("got kind %v for %q, want duration", tok.kind, tok.text)
		}
		if tok.text != w {
			t.Fatalf("got %q, want %q", tok.text, w)
		}
	}
}

func TestLexerBooleans(t *testing.T) {
	input := `true false`
	l := newLexer(input)

	tok := l.next()
	if tok.kind != tokBool || tok.text != "true" {
		t.Fatalf("got (%v, %q), want (bool, true)", tok.kind, tok.text)
	}
	tok = l.next()
	if tok.kind != tokBool || tok.text != "false" {
		t.Fatalf("got (%v, %q), want (bool, false)", tok.kind, tok.text)
	}
}

func TestLexerComments(t *testing.T) {
	input := "A // line comment\n-> /* block\ncomment */ B"
	l := newLexer(input)

	want := []struct {
		kind tokenKind
		text string
	}{
		{tokIdent, "A"},
		{tokArrow, "->"},
		{tokIdent, "B"},
		{tokEOF, ""},
	}
	for _, w := range want {
		tok := l.next()
		if tok.kind != w.kind || tok.text != w.text {
			t.Fatalf("got (%v, %q), want (%v, %q)", tok.kind, tok.text, w.kind, w.text)
		}
	}
}

func TestLexerAttributes(t *testing.T) {
	input := `[shape=box, label="Hello"]`
	l := newLexer(input)

	want := []struct {
		kind tokenKind
		text string
	}{
		{tokLBracket, "["},
		{tokIdent, "shape"},
		{tokEquals, "="},
		{tokIdent, "box"},
		{tokComma, ","},
		{tokIdent, "label"},
		{tokEquals, "="},
		{tokString, "Hello"},
		{tokRBracket, "]"},
	}
	for _, w := range want {
		tok := l.next()
		if tok.kind != w.kind || tok.text != w.text {
			t.Fatalf("got (%v, %q), want (%v, %q)", tok.kind, tok.text, w.kind, w.text)
		}
	}
}

func TestLexerPosition(t *testing.T) {
	input := "A\nB"
	l := newLexer(input)

	tok := l.next()
	if tok.pos.line != 1 || tok.pos.column != 1 {
		t.Fatalf("A at %v, want 1:1", tok.pos)
	}
	tok = l.next()
	if tok.pos.line != 2 || tok.pos.column != 1 {
		t.Fatalf("B at %v, want 2:1", tok.pos)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/dot/ -v -run TestLexer`
Expected: compilation error — `newLexer` not defined

- [ ] **Step 3: Implement the lexer**

```go
package dot

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type lexer struct {
	input string
	pos   int
	line  int
	col   int
}

func newLexer(input string) *lexer {
	return &lexer{input: input, line: 1, col: 1}
}

func (l *lexer) next() token {
	l.skipWhitespaceAndComments()

	if l.pos >= len(l.input) {
		return token{kind: tokEOF, pos: position{l.line, l.col}}
	}

	start := position{l.line, l.col}
	ch := l.peek()

	switch {
	case ch == '{':
		l.advance()
		return token{tokLBrace, "{", start}
	case ch == '}':
		l.advance()
		return token{tokRBrace, "}", start}
	case ch == '[':
		l.advance()
		return token{tokLBracket, "[", start}
	case ch == ']':
		l.advance()
		return token{tokRBracket, "]", start}
	case ch == '=':
		l.advance()
		return token{tokEquals, "=", start}
	case ch == ',':
		l.advance()
		return token{tokComma, ",", start}
	case ch == ';':
		l.advance()
		return token{tokSemicolon, ";", start}
	case ch == '-':
		if l.peekAt(1) == '>' {
			l.advance()
			l.advance()
			return token{tokArrow, "->", start}
		}
		return l.readNumber(start)
	case ch == '"':
		return l.readString(start)
	case ch >= '0' && ch <= '9':
		return l.readNumber(start)
	case ch == '.' && l.peekAt(1) >= '0' && l.peekAt(1) <= '9':
		return l.readNumber(start)
	case isIdentStart(ch):
		return l.readIdentOrKeyword(start)
	default:
		l.advance()
		return token{tokEOF, "", start} // unexpected char
	}
}

func (l *lexer) peek() byte {
	if l.pos >= len(l.input) {
		return 0
	}
	return l.input[l.pos]
}

func (l *lexer) peekAt(offset int) byte {
	p := l.pos + offset
	if p >= len(l.input) {
		return 0
	}
	return l.input[p]
}

func (l *lexer) advance() {
	if l.pos < len(l.input) {
		if l.input[l.pos] == '\n' {
			l.line++
			l.col = 1
		} else {
			l.col++
		}
		l.pos++
	}
}

func (l *lexer) skipWhitespaceAndComments() {
	for l.pos < len(l.input) {
		ch := l.peek()
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			l.advance()
			continue
		}
		if ch == '/' && l.peekAt(1) == '/' {
			// line comment
			l.advance()
			l.advance()
			for l.pos < len(l.input) && l.peek() != '\n' {
				l.advance()
			}
			continue
		}
		if ch == '/' && l.peekAt(1) == '*' {
			// block comment
			l.advance()
			l.advance()
			for l.pos < len(l.input) {
				if l.peek() == '*' && l.peekAt(1) == '/' {
					l.advance()
					l.advance()
					break
				}
				l.advance()
			}
			continue
		}
		break
	}
}

func (l *lexer) readString(start position) token {
	l.advance() // skip opening quote
	var b strings.Builder
	for l.pos < len(l.input) {
		ch := l.peek()
		if ch == '\\' {
			l.advance()
			esc := l.peek()
			l.advance()
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '\\':
				b.WriteByte('\\')
			case '"':
				b.WriteByte('"')
			default:
				b.WriteByte('\\')
				b.WriteByte(esc)
			}
			continue
		}
		if ch == '"' {
			l.advance()
			return token{tokString, b.String(), start}
		}
		b.WriteByte(ch)
		l.advance()
	}
	return token{tokString, b.String(), start} // unterminated
}

func (l *lexer) readNumber(start position) token {
	startPos := l.pos
	if l.peek() == '-' {
		l.advance()
	}
	for l.pos < len(l.input) && l.peek() >= '0' && l.peek() <= '9' {
		l.advance()
	}
	// check for duration suffix
	if l.pos < len(l.input) && isLetter(l.peek()) {
		suffixStart := l.pos
		for l.pos < len(l.input) && isLetter(l.peek()) {
			l.advance()
		}
		suffix := l.input[suffixStart:l.pos]
		switch suffix {
		case "ms", "s", "m", "h", "d":
			return token{tokDuration, l.input[startPos:l.pos], start}
		}
		// not a duration suffix — back up and treat as int followed by ident
		l.pos = suffixStart
		l.col -= len(suffix) // approximate
	}
	// check for float
	if l.peek() == '.' && l.peekAt(1) >= '0' && l.peekAt(1) <= '9' {
		l.advance() // skip dot
		for l.pos < len(l.input) && l.peek() >= '0' && l.peek() <= '9' {
			l.advance()
		}
		return token{tokFloat, l.input[startPos:l.pos], start}
	}
	return token{tokInt, l.input[startPos:l.pos], start}
}

func (l *lexer) readIdentOrKeyword(start position) token {
	startPos := l.pos
	for l.pos < len(l.input) && isIdentContinue(l.peek()) {
		l.advance()
	}
	text := l.input[startPos:l.pos]
	if text == "true" || text == "false" {
		return token{tokBool, text, start}
	}
	return token{tokIdent, text, start}
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentContinue(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

func isLetter(ch byte) bool {
	r, _ := utf8.DecodeRune([]byte{ch})
	return unicode.IsLetter(r)
}

// parseError creates a formatted error with position info.
func parseError(pos position, format string, args ...any) error {
	return fmt.Errorf("line %d, col %d: %s", pos.line, pos.column, fmt.Sprintf(format, args...))
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/dot/ -v -run TestLexer`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add DOT lexer with comment stripping and typed tokens"
jj new
```

---

### Task 3: Graph Model

**Files:**
- Create: `internal/dot/graph.go`
- Create: `internal/dot/graph_test.go`

- [ ] **Step 1: Write graph model tests**

```go
package dot

import "testing"

func TestNodeLabelFallback(t *testing.T) {
	n := &Node{ID: "my_node", Attrs: map[string]string{}}
	if got := n.Label(); got != "my_node" {
		t.Fatalf("got %q, want %q", got, "my_node")
	}
	n.Attrs["label"] = "My Node"
	if got := n.Label(); got != "My Node" {
		t.Fatalf("got %q, want %q", got, "My Node")
	}
}

func TestNodeShapeDefault(t *testing.T) {
	n := &Node{ID: "x", Attrs: map[string]string{}}
	if got := n.Shape(); got != "box" {
		t.Fatalf("got %q, want %q", got, "box")
	}
	n.Attrs["shape"] = "diamond"
	if got := n.Shape(); got != "diamond" {
		t.Fatalf("got %q, want %q", got, "diamond")
	}
}

func TestNodeBoolAttr(t *testing.T) {
	n := &Node{ID: "x", Attrs: map[string]string{"goal_gate": "true"}}
	if !n.BoolAttr("goal_gate") {
		t.Fatal("want true")
	}
	if n.BoolAttr("missing") {
		t.Fatal("want false for missing")
	}
}

func TestNodeIntAttr(t *testing.T) {
	n := &Node{ID: "x", Attrs: map[string]string{"max_retries": "3"}}
	if got := n.IntAttr("max_retries", 0); got != 3 {
		t.Fatalf("got %d, want 3", got)
	}
	if got := n.IntAttr("missing", 42); got != 42 {
		t.Fatalf("got %d, want 42", got)
	}
}

func TestEdgeWeight(t *testing.T) {
	e := &Edge{From: "a", To: "b", Attrs: map[string]string{"weight": "5"}}
	if got := e.Weight(); got != 5 {
		t.Fatalf("got %d, want 5", got)
	}
	e2 := &Edge{From: "a", To: "b", Attrs: map[string]string{}}
	if got := e2.Weight(); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
}

func TestGraphOutgoingEdges(t *testing.T) {
	g := &Graph{
		Edges: []*Edge{
			{From: "a", To: "b", Attrs: map[string]string{}},
			{From: "a", To: "c", Attrs: map[string]string{}},
			{From: "b", To: "c", Attrs: map[string]string{}},
		},
	}
	edges := g.OutgoingEdges("a")
	if len(edges) != 2 {
		t.Fatalf("got %d edges, want 2", len(edges))
	}
}

func TestGraphGoal(t *testing.T) {
	g := &Graph{Attrs: map[string]string{"goal": "Build X"}}
	if got := g.Goal(); got != "Build X" {
		t.Fatalf("got %q, want %q", got, "Build X")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/dot/ -v -run "TestNode|TestEdge|TestGraph"`
Expected: compilation error — types not defined

- [ ] **Step 3: Implement graph model**

```go
package dot

import (
	"strconv"
	"time"
)

// Graph represents a parsed DOT digraph.
type Graph struct {
	Name  string
	Nodes map[string]*Node
	Edges []*Edge
	Attrs map[string]string
}

// Goal returns the graph-level goal attribute.
func (g *Graph) Goal() string {
	return g.Attrs["goal"]
}

// Label returns the graph-level label attribute.
func (g *Graph) Label() string {
	return g.Attrs["label"]
}

// OutgoingEdges returns all edges originating from the given node.
func (g *Graph) OutgoingEdges(nodeID string) []*Edge {
	var edges []*Edge
	for _, e := range g.Edges {
		if e.From == nodeID {
			edges = append(edges, e)
		}
	}
	return edges
}

// IncomingEdges returns all edges targeting the given node.
func (g *Graph) IncomingEdges(nodeID string) []*Edge {
	var edges []*Edge
	for _, e := range g.Edges {
		if e.To == nodeID {
			edges = append(edges, e)
		}
	}
	return edges
}

// Node represents a node in the DOT graph.
type Node struct {
	ID      string
	Attrs   map[string]string
	Classes []string
}

// Label returns the node's label, falling back to its ID.
func (n *Node) Label() string {
	if l, ok := n.Attrs["label"]; ok && l != "" {
		return l
	}
	return n.ID
}

// Shape returns the node's shape, defaulting to "box".
func (n *Node) Shape() string {
	if s, ok := n.Attrs["shape"]; ok && s != "" {
		return s
	}
	return "box"
}

// Prompt returns the node's prompt attribute.
func (n *Node) Prompt() string {
	return n.Attrs["prompt"]
}

// Type returns the node's explicit type attribute.
func (n *Node) Type() string {
	return n.Attrs["type"]
}

// BoolAttr parses a boolean attribute, defaulting to false.
func (n *Node) BoolAttr(key string) bool {
	return n.Attrs[key] == "true"
}

// IntAttr parses an integer attribute with a default.
func (n *Node) IntAttr(key string, defaultVal int) int {
	s, ok := n.Attrs[key]
	if !ok {
		return defaultVal
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return defaultVal
	}
	return v
}

// DurationAttr parses a duration attribute (e.g., "900s", "15m").
func (n *Node) DurationAttr(key string) time.Duration {
	s, ok := n.Attrs[key]
	if !ok || s == "" {
		return 0
	}
	// try standard Go duration first
	d, err := time.ParseDuration(s)
	if err == nil {
		return d
	}
	// try DOT-style day suffix
	if len(s) > 1 && s[len(s)-1] == 'd' {
		days, err := strconv.Atoi(s[:len(s)-1])
		if err == nil {
			return time.Duration(days) * 24 * time.Hour
		}
	}
	return 0
}

// Edge represents a directed edge in the DOT graph.
type Edge struct {
	From  string
	To    string
	Attrs map[string]string
}

// Label returns the edge's label attribute.
func (e *Edge) Label() string {
	return e.Attrs["label"]
}

// Condition returns the edge's condition attribute.
func (e *Edge) Condition() string {
	return e.Attrs["condition"]
}

// Weight returns the edge's weight, defaulting to 0.
func (e *Edge) Weight() int {
	s, ok := e.Attrs["weight"]
	if !ok {
		return 0
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return v
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/dot/ -v -run "TestNode|TestEdge|TestGraph"`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add DOT graph model with typed accessors"
jj new
```

---

### Task 4: Parser

**Files:**
- Create: `internal/dot/parser.go`
- Create: `internal/dot/parser_test.go`

- [ ] **Step 1: Write parser tests**

```go
package dot

import "testing"

func TestParseMinimalGraph(t *testing.T) {
	input := `digraph G {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		start -> exit
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "G" {
		t.Fatalf("name = %q, want G", g.Name)
	}
	if len(g.Nodes) != 2 {
		t.Fatalf("got %d nodes, want 2", len(g.Nodes))
	}
	if len(g.Edges) != 1 {
		t.Fatalf("got %d edges, want 1", len(g.Edges))
	}
	if g.Nodes["start"].Shape() != "Mdiamond" {
		t.Fatalf("start shape = %q", g.Nodes["start"].Shape())
	}
}

func TestParseGraphAttributes(t *testing.T) {
	input := `digraph Test {
		graph [goal="Build X", label="Test Pipeline"]
		start [shape=Mdiamond]
		exit [shape=Msquare]
		start -> exit
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if g.Goal() != "Build X" {
		t.Fatalf("goal = %q", g.Goal())
	}
	if g.Label() != "Test Pipeline" {
		t.Fatalf("label = %q", g.Label())
	}
}

func TestParseTopLevelGraphAttr(t *testing.T) {
	input := `digraph T {
		rankdir=LR
		start [shape=Mdiamond]
		exit [shape=Msquare]
		start -> exit
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if g.Attrs["rankdir"] != "LR" {
		t.Fatalf("rankdir = %q", g.Attrs["rankdir"])
	}
}

func TestParseChainedEdges(t *testing.T) {
	input := `digraph T {
		A -> B -> C [label="next"]
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Edges) != 2 {
		t.Fatalf("got %d edges, want 2", len(g.Edges))
	}
	if g.Edges[0].From != "A" || g.Edges[0].To != "B" {
		t.Fatalf("edge 0: %s->%s", g.Edges[0].From, g.Edges[0].To)
	}
	if g.Edges[1].From != "B" || g.Edges[1].To != "C" {
		t.Fatalf("edge 1: %s->%s", g.Edges[1].From, g.Edges[1].To)
	}
	if g.Edges[0].Label() != "next" {
		t.Fatalf("edge 0 label = %q", g.Edges[0].Label())
	}
	if g.Edges[1].Label() != "next" {
		t.Fatalf("edge 1 label = %q", g.Edges[1].Label())
	}
}

func TestParseNodeDefaults(t *testing.T) {
	input := `digraph T {
		node [shape=box, timeout="900s"]
		A [label="Node A"]
		B [label="Node B", timeout="1800s"]
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if g.Nodes["A"].Shape() != "box" {
		t.Fatalf("A shape = %q", g.Nodes["A"].Shape())
	}
	if g.Nodes["A"].Attrs["timeout"] != "900s" {
		t.Fatalf("A timeout = %q", g.Nodes["A"].Attrs["timeout"])
	}
	if g.Nodes["B"].Attrs["timeout"] != "1800s" {
		t.Fatalf("B timeout = %q, want 1800s (override)", g.Nodes["B"].Attrs["timeout"])
	}
}

func TestParseEdgeDefaults(t *testing.T) {
	input := `digraph T {
		edge [weight=5]
		A -> B
		C -> D [weight=10]
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if g.Edges[0].Weight() != 5 {
		t.Fatalf("A->B weight = %d", g.Edges[0].Weight())
	}
	if g.Edges[1].Weight() != 10 {
		t.Fatalf("C->D weight = %d", g.Edges[1].Weight())
	}
}

func TestParseSubgraph(t *testing.T) {
	input := `digraph T {
		subgraph cluster_loop {
			label = "Loop A"
			node [timeout="900s"]
			Plan [label="Plan next step"]
			Implement [label="Implement", timeout="1800s"]
		}
		Plan -> Implement
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Nodes["Plan"]; !ok {
		t.Fatal("Plan node missing")
	}
	if g.Nodes["Plan"].Attrs["timeout"] != "900s" {
		t.Fatalf("Plan timeout = %q", g.Nodes["Plan"].Attrs["timeout"])
	}
	if g.Nodes["Implement"].Attrs["timeout"] != "1800s" {
		t.Fatalf("Implement timeout = %q", g.Nodes["Implement"].Attrs["timeout"])
	}
	// class derived from subgraph label "Loop A" → "loop-a"
	found := false
	for _, c := range g.Nodes["Plan"].Classes {
		if c == "loop-a" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Plan classes = %v, want loop-a", g.Nodes["Plan"].Classes)
	}
}

func TestParseEdgeConditions(t *testing.T) {
	input := `digraph T {
		A -> B [condition="outcome=success"]
		A -> C [condition="outcome=fail", label="Retry"]
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if g.Edges[0].Condition() != "outcome=success" {
		t.Fatalf("edge 0 condition = %q", g.Edges[0].Condition())
	}
	if g.Edges[1].Label() != "Retry" {
		t.Fatalf("edge 1 label = %q", g.Edges[1].Label())
	}
}

func TestParseClassAttribute(t *testing.T) {
	input := `digraph T {
		review [shape=box, class="code,critical"]
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	n := g.Nodes["review"]
	if len(n.Classes) != 2 || n.Classes[0] != "code" || n.Classes[1] != "critical" {
		t.Fatalf("classes = %v, want [code critical]", n.Classes)
	}
}

func TestParseSemicolons(t *testing.T) {
	input := `digraph T {
		A [shape=box];
		B [shape=box];
		A -> B;
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Nodes) != 2 || len(g.Edges) != 1 {
		t.Fatalf("got %d nodes, %d edges", len(g.Nodes), len(g.Edges))
	}
}

func TestParseRejectsUndirected(t *testing.T) {
	input := `graph G { A -- B }`
	_, err := Parse(input)
	if err == nil {
		t.Fatal("want error for undirected graph")
	}
}

func TestParseRejectsStrict(t *testing.T) {
	input := `strict digraph G { A -> B }`
	_, err := Parse(input)
	if err == nil {
		t.Fatal("want error for strict modifier")
	}
}

func TestParseFullPipeline(t *testing.T) {
	input := `digraph Pipeline {
		graph [goal="Implement feature X"]
		rankdir=LR
		node [shape=box, timeout="900s"]

		start     [shape=Mdiamond, label="Start"]
		exit      [shape=Msquare, label="Exit"]
		plan      [label="Plan", prompt="Plan the implementation of $goal"]
		implement [label="Implement", prompt="Implement the plan"]
		validate  [label="Validate", prompt="Run tests"]
		gate      [shape=diamond, label="Tests passing?"]

		start -> plan -> implement -> validate -> gate
		gate -> exit      [label="Yes", condition="outcome=success"]
		gate -> implement [label="No", condition="outcome!=success"]
	}`

	g, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if g.Goal() != "Implement feature X" {
		t.Fatalf("goal = %q", g.Goal())
	}
	if len(g.Nodes) != 6 {
		t.Fatalf("got %d nodes, want 6", len(g.Nodes))
	}
	// 4 chained + 2 explicit = 6 edges
	if len(g.Edges) != 6 {
		t.Fatalf("got %d edges, want 6", len(g.Edges))
	}
	if g.Nodes["gate"].Shape() != "diamond" {
		t.Fatalf("gate shape = %q", g.Nodes["gate"].Shape())
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/dot/ -v -run TestParse`
Expected: compilation error — `Parse` not defined

- [ ] **Step 3: Implement the parser**

```go
package dot

import (
	"fmt"
	"strings"
)

// Parse parses a DOT digraph and returns a Graph.
func Parse(input string) (*Graph, error) {
	p := &parser{
		lex:          newLexer(input),
		nodeDefaults: map[string]string{},
		edgeDefaults: map[string]string{},
	}
	p.advance() // prime the first token
	return p.parseGraph()
}

type parser struct {
	lex          *lexer
	cur          token
	nodeDefaults map[string]string
	edgeDefaults map[string]string
}

func (p *parser) advance() {
	p.cur = p.lex.next()
}

func (p *parser) expect(kind tokenKind) (token, error) {
	if p.cur.kind != kind {
		return p.cur, parseError(p.cur.pos, "expected %v, got %v (%q)", kind, p.cur.kind, p.cur.text)
	}
	tok := p.cur
	p.advance()
	return tok, nil
}

func (p *parser) parseGraph() (*Graph, error) {
	// reject "strict"
	if p.cur.kind == tokIdent && p.cur.text == "strict" {
		return nil, parseError(p.cur.pos, "strict modifier not supported")
	}

	// expect "digraph"
	if p.cur.kind != tokIdent || p.cur.text != "digraph" {
		if p.cur.kind == tokIdent && p.cur.text == "graph" {
			return nil, parseError(p.cur.pos, "undirected graphs not supported; use digraph")
		}
		return nil, parseError(p.cur.pos, "expected 'digraph', got %q", p.cur.text)
	}
	p.advance()

	// graph name (optional)
	g := &Graph{
		Nodes: map[string]*Node{},
		Attrs: map[string]string{},
	}
	if p.cur.kind == tokIdent {
		g.Name = p.cur.text
		p.advance()
	}

	if _, err := p.expect(tokLBrace); err != nil {
		return nil, err
	}

	if err := p.parseStatements(g, nil); err != nil {
		return nil, err
	}

	if _, err := p.expect(tokRBrace); err != nil {
		return nil, err
	}

	return g, nil
}

func (p *parser) parseStatements(g *Graph, subgraphClass *string) error {
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		if err := p.parseStatement(g, subgraphClass); err != nil {
			return err
		}
		// skip optional semicolons
		for p.cur.kind == tokSemicolon {
			p.advance()
		}
	}
	return nil
}

func (p *parser) parseStatement(g *Graph, subgraphClass *string) error {
	if p.cur.kind != tokIdent {
		return parseError(p.cur.pos, "unexpected token %v (%q)", p.cur.kind, p.cur.text)
	}

	switch p.cur.text {
	case "graph":
		return p.parseGraphAttrStmt(g)
	case "node":
		return p.parseNodeDefaults()
	case "edge":
		return p.parseEdgeDefaults()
	case "subgraph":
		return p.parseSubgraph(g)
	default:
		return p.parseNodeOrEdge(g, subgraphClass)
	}
}

func (p *parser) parseGraphAttrStmt(g *Graph) error {
	p.advance() // skip "graph"
	if p.cur.kind == tokLBracket {
		attrs, err := p.parseAttrBlock()
		if err != nil {
			return err
		}
		for k, v := range attrs {
			g.Attrs[k] = v
		}
		return nil
	}
	return parseError(p.cur.pos, "expected '[' after 'graph'")
}

func (p *parser) parseNodeDefaults() error {
	p.advance() // skip "node"
	if p.cur.kind == tokLBracket {
		attrs, err := p.parseAttrBlock()
		if err != nil {
			return err
		}
		for k, v := range attrs {
			p.nodeDefaults[k] = v
		}
		return nil
	}
	return parseError(p.cur.pos, "expected '[' after 'node'")
}

func (p *parser) parseEdgeDefaults() error {
	p.advance() // skip "edge"
	if p.cur.kind == tokLBracket {
		attrs, err := p.parseAttrBlock()
		if err != nil {
			return err
		}
		for k, v := range attrs {
			p.edgeDefaults[k] = v
		}
		return nil
	}
	return parseError(p.cur.pos, "expected '[' after 'edge'")
}

func (p *parser) parseSubgraph(g *Graph) error {
	p.advance() // skip "subgraph"

	// optional name
	if p.cur.kind == tokIdent {
		p.advance()
	}

	if _, err := p.expect(tokLBrace); err != nil {
		return err
	}

	// save defaults, restore after subgraph
	savedNodeDefaults := copyMap(p.nodeDefaults)
	savedEdgeDefaults := copyMap(p.edgeDefaults)
	defer func() {
		p.nodeDefaults = savedNodeDefaults
		p.edgeDefaults = savedEdgeDefaults
	}()

	// scan for label in subgraph to derive class
	var subgraphClass *string

	// parse subgraph body — we need to handle label attr specially
	// first check for subgraph-level attrs
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		// handle subgraph-level key=value (like label = "Loop A")
		if p.cur.kind == tokIdent && p.cur.text != "node" && p.cur.text != "edge" && p.cur.text != "subgraph" && p.cur.text != "graph" {
			// peek ahead for = (graph attr decl) vs [ (node) vs -> (edge)
			saved := p.cur
			p.advance()
			if p.cur.kind == tokEquals {
				// key = value declaration
				p.advance()
				val, err := p.parseValue()
				if err != nil {
					return err
				}
				if saved.text == "label" {
					cls := deriveClass(val)
					subgraphClass = &cls
				}
				for p.cur.kind == tokSemicolon {
					p.advance()
				}
				continue
			}
			// not an attr decl — put back and parse as node/edge
			// we can't literally put back, so handle inline
			if p.cur.kind == tokLBracket {
				// node statement: saved is node ID
				attrs, err := p.parseAttrBlock()
				if err != nil {
					return err
				}
				p.addNode(g, saved.text, attrs, subgraphClass)
				for p.cur.kind == tokSemicolon {
					p.advance()
				}
				continue
			}
			if p.cur.kind == tokArrow {
				// edge statement
				if err := p.parseEdgeChain(g, saved.text, subgraphClass); err != nil {
					return err
				}
				for p.cur.kind == tokSemicolon {
					p.advance()
				}
				continue
			}
			// bare node (no attrs, no edge)
			p.addNode(g, saved.text, nil, subgraphClass)
			for p.cur.kind == tokSemicolon {
				p.advance()
			}
			continue
		}

		if err := p.parseStatement(g, subgraphClass); err != nil {
			return err
		}
		for p.cur.kind == tokSemicolon {
			p.advance()
		}
	}

	if _, err := p.expect(tokRBrace); err != nil {
		return err
	}

	return nil
}

func (p *parser) parseNodeOrEdge(g *Graph, subgraphClass *string) error {
	id := p.cur.text
	p.advance()

	// top-level key = value (graph attr declaration)
	if p.cur.kind == tokEquals {
		p.advance()
		val, err := p.parseValue()
		if err != nil {
			return err
		}
		g.Attrs[id] = val
		return nil
	}

	// edge statement
	if p.cur.kind == tokArrow {
		return p.parseEdgeChain(g, id, subgraphClass)
	}

	// node statement
	var attrs map[string]string
	if p.cur.kind == tokLBracket {
		var err error
		attrs, err = p.parseAttrBlock()
		if err != nil {
			return err
		}
	}
	p.addNode(g, id, attrs, subgraphClass)
	return nil
}

func (p *parser) addNode(g *Graph, id string, attrs map[string]string, subgraphClass *string) {
	node, exists := g.Nodes[id]
	if !exists {
		node = &Node{
			ID:    id,
			Attrs: map[string]string{},
		}
		g.Nodes[id] = node
	}

	// apply node defaults (don't override explicit attrs)
	for k, v := range p.nodeDefaults {
		if _, has := node.Attrs[k]; !has {
			node.Attrs[k] = v
		}
	}

	// apply explicit attrs (override defaults)
	for k, v := range attrs {
		node.Attrs[k] = v
	}

	// handle class attribute
	if cls, ok := node.Attrs["class"]; ok && cls != "" {
		for _, c := range strings.Split(cls, ",") {
			c = strings.TrimSpace(c)
			if c != "" {
				node.Classes = append(node.Classes, c)
			}
		}
	}

	// add subgraph-derived class
	if subgraphClass != nil {
		found := false
		for _, c := range node.Classes {
			if c == *subgraphClass {
				found = true
				break
			}
		}
		if !found {
			node.Classes = append(node.Classes, *subgraphClass)
		}
	}
}

func (p *parser) parseEdgeChain(g *Graph, firstID string, subgraphClass *string) error {
	ids := []string{firstID}

	for p.cur.kind == tokArrow {
		p.advance() // skip ->
		if p.cur.kind != tokIdent {
			return parseError(p.cur.pos, "expected node ID after '->', got %v", p.cur.kind)
		}
		ids = append(ids, p.cur.text)
		p.advance()
	}

	// optional attr block (shared by all edges in chain)
	var attrs map[string]string
	if p.cur.kind == tokLBracket {
		var err error
		attrs, err = p.parseAttrBlock()
		if err != nil {
			return err
		}
	}

	// ensure all referenced nodes exist
	for _, id := range ids {
		if _, ok := g.Nodes[id]; !ok {
			p.addNode(g, id, nil, subgraphClass)
		}
	}

	// create edges for each pair
	for i := 0; i < len(ids)-1; i++ {
		edgeAttrs := copyMap(p.edgeDefaults)
		for k, v := range attrs {
			edgeAttrs[k] = v
		}
		g.Edges = append(g.Edges, &Edge{
			From:  ids[i],
			To:    ids[i+1],
			Attrs: edgeAttrs,
		})
	}

	return nil
}

func (p *parser) parseAttrBlock() (map[string]string, error) {
	if _, err := p.expect(tokLBracket); err != nil {
		return nil, err
	}

	attrs := map[string]string{}
	first := true
	for p.cur.kind != tokRBracket && p.cur.kind != tokEOF {
		if !first {
			if p.cur.kind == tokComma {
				p.advance()
			}
		}
		first = false

		if p.cur.kind == tokRBracket {
			break
		}

		// key
		if p.cur.kind != tokIdent {
			return nil, parseError(p.cur.pos, "expected attribute key, got %v (%q)", p.cur.kind, p.cur.text)
		}
		key := p.cur.text
		p.advance()

		// qualified key: key.subkey.subsubkey
		for p.cur.kind == tokIdent && false {
			// not handling qualified keys for now
		}

		if _, err := p.expect(tokEquals); err != nil {
			return nil, err
		}

		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}

		attrs[key] = val
	}

	if _, err := p.expect(tokRBracket); err != nil {
		return nil, err
	}

	return attrs, nil
}

func (p *parser) parseValue() (string, error) {
	switch p.cur.kind {
	case tokString, tokIdent, tokInt, tokFloat, tokBool, tokDuration:
		val := p.cur.text
		p.advance()
		return val, nil
	default:
		return "", parseError(p.cur.pos, "expected value, got %v (%q)", p.cur.kind, p.cur.text)
	}
}

// deriveClass converts a subgraph label to a CSS-like class name.
// Lowercases, replaces spaces with hyphens, strips non-alphanumeric (except hyphens).
func deriveClass(label string) string {
	label = strings.ToLower(label)
	label = strings.ReplaceAll(label, " ", "-")
	var b strings.Builder
	for _, r := range label {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func copyMap(m map[string]string) map[string]string {
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

// Helper used by qualified key parsing (future).
func (p *parser) parseQualifiedKey() (string, error) {
	key := p.cur.text
	p.advance()
	for p.cur.kind == tokIdent {
		// dot-separated qualifier — not yet supported
		break
	}
	return key, nil
}

// Errorf creates a parse error at the current position.
func (p *parser) errorf(format string, args ...any) error {
	return parseError(p.cur.pos, format, args...)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/dot/ -v -run TestParse`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add recursive descent DOT parser"
jj new
```

---

## Chunk 2: Engine Foundation

### Task 5: Context

**Files:**
- Create: `internal/engine/context.go`
- Create: `internal/engine/context_test.go`

- [ ] **Step 1: Write context tests**

```go
package engine

import (
	"sync"
	"testing"
)

func TestContextSetGet(t *testing.T) {
	c := NewContext()
	c.Set("key", "value")
	v, ok := c.Get("key")
	if !ok || v != "value" {
		t.Fatalf("got (%q, %v), want (value, true)", v, ok)
	}
}

func TestContextGetMissing(t *testing.T) {
	c := NewContext()
	_, ok := c.Get("missing")
	if ok {
		t.Fatal("want ok=false for missing key")
	}
}

func TestContextGetDefault(t *testing.T) {
	c := NewContext()
	if got := c.GetDefault("missing", "fallback"); got != "fallback" {
		t.Fatalf("got %q, want fallback", got)
	}
	c.Set("key", "val")
	if got := c.GetDefault("key", "fallback"); got != "val" {
		t.Fatalf("got %q, want val", got)
	}
}

func TestContextSnapshot(t *testing.T) {
	c := NewContext()
	c.Set("a", "1")
	c.Set("b", "2")
	snap := c.Snapshot()
	if len(snap) != 2 || snap["a"] != "1" || snap["b"] != "2" {
		t.Fatalf("snapshot = %v", snap)
	}
	// mutating snapshot doesn't affect context
	snap["c"] = "3"
	if _, ok := c.Get("c"); ok {
		t.Fatal("snapshot mutation leaked")
	}
}

func TestContextApplyUpdates(t *testing.T) {
	c := NewContext()
	c.Set("a", "1")
	c.ApplyUpdates(map[string]string{"a": "2", "b": "3"})
	if v, _ := c.Get("a"); v != "2" {
		t.Fatalf("a = %q, want 2", v)
	}
	if v, _ := c.Get("b"); v != "3" {
		t.Fatalf("b = %q, want 3", v)
	}
}

func TestContextConcurrency(t *testing.T) {
	c := NewContext()
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := "key"
			c.Set(key, "val")
			c.Get(key)
			c.Snapshot()
		}(i)
	}
	wg.Wait()
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestContext`
Expected: compilation error

- [ ] **Step 3: Implement Context**

```go
package engine

import "sync"

// Context is a thread-safe key-value store for pipeline state.
type Context struct {
	mu     sync.RWMutex
	values map[string]string
}

// NewContext creates an empty Context.
func NewContext() *Context {
	return &Context{values: map[string]string{}}
}

// Set stores a value.
func (c *Context) Set(key, value string) {
	c.mu.Lock()
	c.values[key] = value
	c.mu.Unlock()
}

// Get retrieves a value. Returns ("", false) if not found.
func (c *Context) Get(key string) (string, bool) {
	c.mu.RLock()
	v, ok := c.values[key]
	c.mu.RUnlock()
	return v, ok
}

// GetDefault retrieves a value with a fallback.
func (c *Context) GetDefault(key, defaultVal string) string {
	if v, ok := c.Get(key); ok {
		return v
	}
	return defaultVal
}

// Snapshot returns a copy of all values.
func (c *Context) Snapshot() map[string]string {
	c.mu.RLock()
	cp := make(map[string]string, len(c.values))
	for k, v := range c.values {
		cp[k] = v
	}
	c.mu.RUnlock()
	return cp
}

// ApplyUpdates merges updates into the context.
func (c *Context) ApplyUpdates(updates map[string]string) {
	c.mu.Lock()
	for k, v := range updates {
		c.values[k] = v
	}
	c.mu.Unlock()
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestContext`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add thread-safe pipeline context"
jj new
```

---

### Task 6: Outcome and Status

**Files:**
- Create: `internal/engine/outcome.go`
- Create: `internal/engine/outcome_test.go`

- [ ] **Step 1: Write outcome tests**

```go
package engine

import (
	"encoding/json"
	"testing"
)

func TestStatusString(t *testing.T) {
	tests := []struct {
		s    Status
		want string
	}{
		{StatusSuccess, "success"},
		{StatusFail, "fail"},
		{StatusPartialSuccess, "partial_success"},
		{StatusRetry, "retry"},
		{StatusSkipped, "skipped"},
	}
	for _, tt := range tests {
		if got := tt.s.String(); got != tt.want {
			t.Errorf("Status(%d).String() = %q, want %q", tt.s, got, tt.want)
		}
	}
}

func TestOutcomeJSON(t *testing.T) {
	o := &Outcome{
		Status:         StatusSuccess,
		PreferredLabel: "next",
		ContextUpdates: map[string]string{"last_stage": "plan"},
		Notes:          "done",
	}
	data, err := json.Marshal(o.StatusFile())
	if err != nil {
		t.Fatal(err)
	}
	var sf statusFile
	if err := json.Unmarshal(data, &sf); err != nil {
		t.Fatal(err)
	}
	if sf.Outcome != "success" {
		t.Fatalf("outcome = %q", sf.Outcome)
	}
	if sf.PreferredNextLabel != "next" {
		t.Fatalf("preferred = %q", sf.PreferredNextLabel)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run "TestStatus|TestOutcome"`
Expected: compilation error

- [ ] **Step 3: Implement Outcome**

```go
package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Status represents the outcome of a node execution.
type Status int

const (
	StatusSuccess Status = iota
	StatusFail
	StatusPartialSuccess
	StatusRetry
	StatusSkipped
)

// String returns the lowercase string representation.
func (s Status) String() string {
	switch s {
	case StatusSuccess:
		return "success"
	case StatusFail:
		return "fail"
	case StatusPartialSuccess:
		return "partial_success"
	case StatusRetry:
		return "retry"
	case StatusSkipped:
		return "skipped"
	default:
		return "unknown"
	}
}

// Outcome is the result of executing a node handler.
type Outcome struct {
	Status           Status
	PreferredLabel   string
	SuggestedNextIDs []string
	ContextUpdates   map[string]string
	Notes            string
	FailureReason    string
}

// statusFile is the JSON representation written to status.json.
type statusFile struct {
	Outcome            string            `json:"outcome"`
	PreferredNextLabel string            `json:"preferred_next_label,omitempty"`
	SuggestedNextIDs   []string          `json:"suggested_next_ids,omitempty"`
	ContextUpdates     map[string]string `json:"context_updates,omitempty"`
	Notes              string            `json:"notes,omitempty"`
}

// StatusFile returns the serializable form of the outcome.
func (o *Outcome) StatusFile() statusFile {
	return statusFile{
		Outcome:            o.Status.String(),
		PreferredNextLabel: o.PreferredLabel,
		SuggestedNextIDs:   o.SuggestedNextIDs,
		ContextUpdates:     o.ContextUpdates,
		Notes:              o.Notes,
	}
}

// writeStatusFile writes the outcome to status.json in the given directory.
func writeStatusFile(dir string, o *Outcome) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(o.StatusFile(), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "status.json"), data, 0o644)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run "TestStatus|TestOutcome"`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add outcome model with status.json serialization"
jj new
```

---

### Task 7: Condition Evaluator

**Files:**
- Create: `internal/engine/condition.go`
- Create: `internal/engine/condition_test.go`

- [ ] **Step 1: Write condition evaluator tests**

```go
package engine

import "testing"

func TestEvaluateConditionEmpty(t *testing.T) {
	ok, err := EvaluateCondition("", &Outcome{Status: StatusSuccess}, NewContext())
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("empty condition should be true")
	}
}

func TestEvaluateConditionOutcome(t *testing.T) {
	tests := []struct {
		expr   string
		status Status
		want   bool
	}{
		{"outcome=success", StatusSuccess, true},
		{"outcome=success", StatusFail, false},
		{"outcome=fail", StatusFail, true},
		{"outcome!=success", StatusFail, true},
		{"outcome!=success", StatusSuccess, false},
	}
	for _, tt := range tests {
		got, err := EvaluateCondition(tt.expr, &Outcome{Status: tt.status}, NewContext())
		if err != nil {
			t.Fatalf("%q: %v", tt.expr, err)
		}
		if got != tt.want {
			t.Fatalf("%q with status=%v: got %v, want %v", tt.expr, tt.status, got, tt.want)
		}
	}
}

func TestEvaluateConditionContext(t *testing.T) {
	ctx := NewContext()
	ctx.Set("tests_passed", "true")

	ok, err := EvaluateCondition("context.tests_passed=true", &Outcome{Status: StatusSuccess}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true")
	}
}

func TestEvaluateConditionAnd(t *testing.T) {
	ctx := NewContext()
	ctx.Set("tests_passed", "true")

	ok, err := EvaluateCondition("outcome=success && context.tests_passed=true",
		&Outcome{Status: StatusSuccess}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true")
	}

	ok, err = EvaluateCondition("outcome=success && context.tests_passed=false",
		&Outcome{Status: StatusSuccess}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("want false")
	}
}

func TestEvaluateConditionPreferredLabel(t *testing.T) {
	o := &Outcome{Status: StatusSuccess, PreferredLabel: "Fix"}
	ok, err := EvaluateCondition("preferred_label=Fix", o, NewContext())
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true")
	}
}

func TestEvaluateConditionMissingKey(t *testing.T) {
	ok, err := EvaluateCondition("context.missing=something", &Outcome{}, NewContext())
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("missing key should not match non-empty value")
	}
}

func TestEvaluateConditionBareKey(t *testing.T) {
	ctx := NewContext()
	ctx.Set("status", "ready")
	ok, err := EvaluateCondition("status=ready", &Outcome{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true for bare key lookup")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestEvaluateCondition`
Expected: compilation error

- [ ] **Step 3: Implement condition evaluator**

```go
package engine

import "strings"

// EvaluateCondition evaluates a condition expression against an outcome and context.
// Empty conditions are always true.
func EvaluateCondition(expr string, outcome *Outcome, ctx *Context) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true, nil
	}

	clauses := strings.Split(expr, "&&")
	for _, clause := range clauses {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}
		ok, err := evaluateClause(clause, outcome, ctx)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func evaluateClause(clause string, outcome *Outcome, ctx *Context) (bool, error) {
	if idx := strings.Index(clause, "!="); idx >= 0 {
		key := strings.TrimSpace(clause[:idx])
		val := strings.TrimSpace(clause[idx+2:])
		resolved := resolveKey(key, outcome, ctx)
		return resolved != val, nil
	}
	if idx := strings.Index(clause, "="); idx >= 0 {
		key := strings.TrimSpace(clause[:idx])
		val := strings.TrimSpace(clause[idx+1:])
		resolved := resolveKey(key, outcome, ctx)
		return resolved == val, nil
	}
	// bare key — truthy check
	resolved := resolveKey(strings.TrimSpace(clause), outcome, ctx)
	return resolved != "" && resolved != "false" && resolved != "0", nil
}

func resolveKey(key string, outcome *Outcome, ctx *Context) string {
	switch key {
	case "outcome":
		return outcome.Status.String()
	case "preferred_label":
		return outcome.PreferredLabel
	}
	if strings.HasPrefix(key, "context.") {
		stripped := key[len("context."):]
		if v, ok := ctx.Get(key); ok {
			return v
		}
		if v, ok := ctx.Get(stripped); ok {
			return v
		}
		return ""
	}
	// bare key — direct context lookup
	if v, ok := ctx.Get(key); ok {
		return v
	}
	return ""
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestEvaluateCondition`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add condition expression evaluator"
jj new
```

---

### Task 8: Validation

**Files:**
- Create: `internal/engine/validate.go`
- Create: `internal/engine/validate_test.go`

- [ ] **Step 1: Write validation tests**

```go
package engine

import (
	"testing"

	"github.com/paulsmith/attractor/internal/dot"
)

func mustParse(t *testing.T, input string) *dot.Graph {
	t.Helper()
	g, err := dot.Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestValidateValidGraph(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		work [shape=box, prompt="Do work"]
		start -> work -> exit
	}`)
	diags := Validate(g)
	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Fatalf("unexpected error: %s: %s", d.Rule, d.Message)
		}
	}
}

func TestValidateMissingStart(t *testing.T) {
	g := mustParse(t, `digraph T {
		exit [shape=Msquare]
		A -> exit
	}`)
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "start_node" && d.Severity == SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatal("want start_node error")
	}
}

func TestValidateMissingExit(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		A [shape=box]
		start -> A
	}`)
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "terminal_node" && d.Severity == SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatal("want terminal_node error")
	}
}

func TestValidateUnreachableNode(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		orphan [shape=box]
		start -> exit
	}`)
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "reachability" && d.Severity == SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatal("want reachability error")
	}
}

func TestValidateEdgeTargetExists(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"start": {ID: "start", Attrs: map[string]string{"shape": "Mdiamond"}},
		},
		Edges: []*dot.Edge{
			{From: "start", To: "nonexistent", Attrs: map[string]string{}},
		},
		Attrs: map[string]string{},
	}
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "edge_target_exists" && d.Severity == SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatal("want edge_target_exists error")
	}
}

func TestValidateStartNoIncoming(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		start -> exit
		exit -> start
	}`)
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "start_no_incoming" && d.Severity == SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatal("want start_no_incoming error")
	}
}

func TestValidateExitNoOutgoing(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		start -> exit
		exit -> start
	}`)
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "exit_no_outgoing" && d.Severity == SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatal("want exit_no_outgoing error")
	}
}

func TestValidatePromptWarning(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		work [shape=box]
		start -> work -> exit
	}`)
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "prompt_on_llm_nodes" && d.Severity == SeverityWarning {
			found = true
		}
	}
	if !found {
		t.Fatal("want prompt_on_llm_nodes warning for node without prompt")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestValidate`
Expected: compilation error

- [ ] **Step 3: Implement validation**

```go
package engine

import (
	"fmt"

	"github.com/paulsmith/attractor/internal/dot"
)

// Severity represents a diagnostic severity level.
type Severity int

const (
	SeverityError Severity = iota
	SeverityWarning
	SeverityInfo
)

// Diagnostic represents a validation finding.
type Diagnostic struct {
	Rule     string
	Severity Severity
	Message  string
	NodeID   string
	Edge     *[2]string
	Fix      string
}

// Validate checks a graph for structural errors and warnings.
func Validate(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	diags = append(diags, checkStartNode(g)...)
	diags = append(diags, checkTerminalNode(g)...)
	diags = append(diags, checkEdgeTargets(g)...)
	diags = append(diags, checkStartNoIncoming(g)...)
	diags = append(diags, checkExitNoOutgoing(g)...)
	diags = append(diags, checkReachability(g)...)
	diags = append(diags, checkConditionSyntax(g)...)
	diags = append(diags, checkPromptOnLLMNodes(g)...)
	return diags
}

// HasErrors returns true if any diagnostic is error severity.
func HasErrors(diags []Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

func findStartNodes(g *dot.Graph) []*dot.Node {
	var nodes []*dot.Node
	for _, n := range g.Nodes {
		if n.Shape() == "Mdiamond" {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func findExitNodes(g *dot.Graph) []*dot.Node {
	var nodes []*dot.Node
	for _, n := range g.Nodes {
		if n.Shape() == "Msquare" {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func checkStartNode(g *dot.Graph) []Diagnostic {
	starts := findStartNodes(g)
	if len(starts) == 0 {
		return []Diagnostic{{
			Rule:     "start_node",
			Severity: SeverityError,
			Message:  "pipeline must have exactly one start node (shape=Mdiamond)",
			Fix:      "add a node with shape=Mdiamond",
		}}
	}
	if len(starts) > 1 {
		return []Diagnostic{{
			Rule:     "start_node",
			Severity: SeverityError,
			Message:  fmt.Sprintf("pipeline has %d start nodes, want exactly 1", len(starts)),
		}}
	}
	return nil
}

func checkTerminalNode(g *dot.Graph) []Diagnostic {
	exits := findExitNodes(g)
	if len(exits) == 0 {
		return []Diagnostic{{
			Rule:     "terminal_node",
			Severity: SeverityError,
			Message:  "pipeline must have at least one exit node (shape=Msquare)",
			Fix:      "add a node with shape=Msquare",
		}}
	}
	return nil
}

func checkEdgeTargets(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	for _, e := range g.Edges {
		if _, ok := g.Nodes[e.From]; !ok {
			pair := [2]string{e.From, e.To}
			diags = append(diags, Diagnostic{
				Rule:     "edge_target_exists",
				Severity: SeverityError,
				Message:  fmt.Sprintf("edge source %q does not exist", e.From),
				Edge:     &pair,
			})
		}
		if _, ok := g.Nodes[e.To]; !ok {
			pair := [2]string{e.From, e.To}
			diags = append(diags, Diagnostic{
				Rule:     "edge_target_exists",
				Severity: SeverityError,
				Message:  fmt.Sprintf("edge target %q does not exist", e.To),
				Edge:     &pair,
			})
		}
	}
	return diags
}

func checkStartNoIncoming(g *dot.Graph) []Diagnostic {
	starts := findStartNodes(g)
	var diags []Diagnostic
	for _, s := range starts {
		if edges := g.IncomingEdges(s.ID); len(edges) > 0 {
			diags = append(diags, Diagnostic{
				Rule:     "start_no_incoming",
				Severity: SeverityError,
				Message:  fmt.Sprintf("start node %q has incoming edges", s.ID),
				NodeID:   s.ID,
			})
		}
	}
	return diags
}

func checkExitNoOutgoing(g *dot.Graph) []Diagnostic {
	exits := findExitNodes(g)
	var diags []Diagnostic
	for _, e := range exits {
		if edges := g.OutgoingEdges(e.ID); len(edges) > 0 {
			diags = append(diags, Diagnostic{
				Rule:     "exit_no_outgoing",
				Severity: SeverityError,
				Message:  fmt.Sprintf("exit node %q has outgoing edges", e.ID),
				NodeID:   e.ID,
			})
		}
	}
	return diags
}

func checkReachability(g *dot.Graph) []Diagnostic {
	starts := findStartNodes(g)
	if len(starts) == 0 {
		return nil // already reported by checkStartNode
	}

	reachable := map[string]bool{}
	queue := []string{starts[0].ID}
	reachable[starts[0].ID] = true

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, e := range g.OutgoingEdges(cur) {
			if !reachable[e.To] {
				reachable[e.To] = true
				queue = append(queue, e.To)
			}
		}
	}

	var diags []Diagnostic
	for id := range g.Nodes {
		if !reachable[id] {
			diags = append(diags, Diagnostic{
				Rule:     "reachability",
				Severity: SeverityError,
				Message:  fmt.Sprintf("node %q is not reachable from start", id),
				NodeID:   id,
			})
		}
	}
	return diags
}

func checkConditionSyntax(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	for _, e := range g.Edges {
		cond := e.Condition()
		if cond == "" {
			continue
		}
		// try evaluating with dummy data — catches syntax errors
		_, err := EvaluateCondition(cond, &Outcome{}, NewContext())
		if err != nil {
			pair := [2]string{e.From, e.To}
			diags = append(diags, Diagnostic{
				Rule:     "condition_syntax",
				Severity: SeverityError,
				Message:  fmt.Sprintf("invalid condition on edge %s->%s: %v", e.From, e.To, err),
				Edge:     &pair,
			})
		}
	}
	return diags
}

func checkPromptOnLLMNodes(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	for _, n := range g.Nodes {
		shape := n.Shape()
		// codergen nodes are shape=box (default) with no special type
		if shape != "box" {
			continue
		}
		typ := n.Type()
		if typ != "" && typ != "codergen" {
			continue
		}
		if n.Prompt() == "" && n.Label() == n.ID {
			diags = append(diags, Diagnostic{
				Rule:     "prompt_on_llm_nodes",
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("codergen node %q has no prompt or label", n.ID),
				NodeID:   n.ID,
				Fix:      "add a prompt or label attribute",
			})
		}
	}
	return diags
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestValidate`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add graph validation with lint rules"
jj new
```

---

## Chunk 3: Handlers, Edge Selection, and Engine Loop

### Task 9: Handler Interface and Registry

**Files:**
- Create: `internal/engine/handler.go`

- [ ] **Step 1: Define handler interface and registry**

```go
package engine

import (
	"context"

	"github.com/paulsmith/attractor/internal/dot"
)

// Handler executes a pipeline node and returns an outcome.
type Handler interface {
	Execute(ctx context.Context, node *dot.Node, ec *ExecutionContext) (*Outcome, error)
}

// ExecutionContext bundles the dependencies a handler needs.
type ExecutionContext struct {
	PipelineCtx *Context
	Graph       *dot.Graph
	LogsRoot    string
	Events      EventEmitter
}

// shapeToHandlerType maps DOT shapes to handler type strings.
var shapeToHandlerType = map[string]string{
	"Mdiamond": "start",
	"Msquare":  "exit",
	"box":      "codergen",
	"diamond":  "conditional",
}

type handlerRegistry struct {
	handlers       map[string]Handler
	defaultHandler Handler
}

func newHandlerRegistry() *handlerRegistry {
	return &handlerRegistry{
		handlers: map[string]Handler{},
	}
}

func (r *handlerRegistry) register(typeStr string, h Handler) {
	r.handlers[typeStr] = h
}

func (r *handlerRegistry) resolve(node *dot.Node) Handler {
	// 1. explicit type attribute
	if typ := node.Type(); typ != "" {
		if h, ok := r.handlers[typ]; ok {
			return h
		}
	}
	// 2. shape-based resolution
	if handlerType, ok := shapeToHandlerType[node.Shape()]; ok {
		if h, ok := r.handlers[handlerType]; ok {
			return h
		}
	}
	// 3. default
	return r.defaultHandler
}
```

- [ ] **Step 2: Commit**

```bash
jj desc -m "Add handler interface and registry"
jj new
```

---

### Task 10: Start, Exit, and Conditional Handlers

**Files:**
- Create: `internal/engine/handler_start.go`
- Create: `internal/engine/handler_conditional.go`

- [ ] **Step 1: Implement start and exit handlers**

```go
package engine

import (
	"context"

	"github.com/paulsmith/attractor/internal/dot"
)

type startHandler struct{}

func (h *startHandler) Execute(_ context.Context, _ *dot.Node, _ *ExecutionContext) (*Outcome, error) {
	return &Outcome{Status: StatusSuccess}, nil
}

type exitHandler struct{}

func (h *exitHandler) Execute(_ context.Context, _ *dot.Node, _ *ExecutionContext) (*Outcome, error) {
	return &Outcome{Status: StatusSuccess}, nil
}
```

- [ ] **Step 2: Implement conditional handler**

```go
package engine

import (
	"context"
	"fmt"

	"github.com/paulsmith/attractor/internal/dot"
)

type conditionalHandler struct{}

func (h *conditionalHandler) Execute(_ context.Context, node *dot.Node, _ *ExecutionContext) (*Outcome, error) {
	return &Outcome{
		Status: StatusSuccess,
		Notes:  fmt.Sprintf("conditional node evaluated: %s", node.ID),
	}, nil
}
```

- [ ] **Step 3: Commit**

```bash
jj desc -m "Add start, exit, and conditional handlers"
jj new
```

---

### Task 11: Codergen Handler and Backend Interface

**Files:**
- Create: `internal/engine/handler_codergen.go`

- [ ] **Step 1: Implement codergen handler and backend interface**

```go
package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/paulsmith/attractor/internal/dot"
)

// CodergenBackend runs an LLM task for a codergen node.
type CodergenBackend interface {
	Run(ctx context.Context, node *dot.Node, prompt string, ec *ExecutionContext) (*Outcome, error)
}

type codergenHandler struct {
	backend CodergenBackend
}

func (h *codergenHandler) Execute(ctx context.Context, node *dot.Node, ec *ExecutionContext) (*Outcome, error) {
	// 1. Build prompt
	prompt := node.Prompt()
	if prompt == "" {
		prompt = node.Label()
	}
	prompt = expandVariables(prompt, ec.Graph, ec.PipelineCtx)

	// 2. Create stage directory and write prompt
	stageDir := filepath.Join(ec.LogsRoot, node.ID)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return nil, fmt.Errorf("create stage dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stageDir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		return nil, fmt.Errorf("write prompt: %w", err)
	}

	// 3. Call backend
	if h.backend == nil {
		// simulation mode
		responseText := fmt.Sprintf("[Simulated] Response for stage: %s", node.ID)
		if err := os.WriteFile(filepath.Join(stageDir, "response.md"), []byte(responseText), 0o644); err != nil {
			return nil, fmt.Errorf("write response: %w", err)
		}
		outcome := &Outcome{
			Status: StatusSuccess,
			Notes:  fmt.Sprintf("stage completed (simulated): %s", node.ID),
			ContextUpdates: map[string]string{
				"last_stage":    node.ID,
				"last_response": truncateString(responseText, 200),
			},
		}
		if err := writeStatusFile(stageDir, outcome); err != nil {
			return nil, fmt.Errorf("write status: %w", err)
		}
		return outcome, nil
	}

	outcome, err := h.backend.Run(ctx, node, prompt, ec)
	if err != nil {
		failOutcome := &Outcome{
			Status:        StatusFail,
			FailureReason: err.Error(),
		}
		_ = writeStatusFile(stageDir, failOutcome)
		return failOutcome, nil
	}

	// 4. Write response if backend returned context with last_response
	if outcome.ContextUpdates != nil {
		if resp, ok := outcome.ContextUpdates["last_response"]; ok {
			_ = os.WriteFile(filepath.Join(stageDir, "response.md"), []byte(resp), 0o644)
		}
	}

	// 5. Write status
	if err := writeStatusFile(stageDir, outcome); err != nil {
		return nil, fmt.Errorf("write status: %w", err)
	}

	return outcome, nil
}

// expandVariables replaces $goal with the graph's goal attribute.
func expandVariables(prompt string, g *dot.Graph, ctx *Context) string {
	return strings.ReplaceAll(prompt, "$goal", g.Goal())
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
```

- [ ] **Step 2: Commit**

```bash
jj desc -m "Add codergen handler with backend interface"
jj new
```

---

### Task 12: Edge Selection

**Files:**
- Create: `internal/engine/edge.go`
- Create: `internal/engine/edge_test.go`

- [ ] **Step 1: Write edge selection tests**

```go
package engine

import (
	"testing"

	"github.com/paulsmith/attractor/internal/dot"
)

func TestSelectEdgeConditionMatch(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{"condition": "outcome=success"}},
			{From: "A", To: "C", Attrs: map[string]string{"condition": "outcome=fail"}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge == nil || edge.To != "B" {
		t.Fatalf("got edge to %v, want B", edge)
	}
}

func TestSelectEdgePreferredLabel(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{"label": "[Y] Yes"}},
			{From: "A", To: "C", Attrs: map[string]string{"label": "[N] No"}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess, PreferredLabel: "No"}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge == nil || edge.To != "C" {
		t.Fatalf("got edge to %v, want C", edge)
	}
}

func TestSelectEdgeWeight(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{"weight": "1"}},
			{From: "A", To: "C", Attrs: map[string]string{"weight": "5"}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge == nil || edge.To != "C" {
		t.Fatalf("got edge to %v, want C (higher weight)", edge)
	}
}

func TestSelectEdgeLexicalTiebreak(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "C", Attrs: map[string]string{}},
			{From: "A", To: "B", Attrs: map[string]string{}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge == nil || edge.To != "B" {
		t.Fatalf("got edge to %v, want B (lexical first)", edge)
	}
}

func TestSelectEdgeNoEdges(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{"A": {ID: "A", Attrs: map[string]string{}}},
		Edges: []*dot.Edge{},
	}
	edge := selectEdge(g.Nodes["A"], &Outcome{Status: StatusSuccess}, NewContext(), g)
	if edge != nil {
		t.Fatalf("got edge %v, want nil", edge)
	}
}

func TestSelectEdgeSuggestedNextIDs(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{}},
			{From: "A", To: "C", Attrs: map[string]string{}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess, SuggestedNextIDs: []string{"C"}}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge == nil || edge.To != "C" {
		t.Fatalf("got edge to %v, want C", edge)
	}
}

func TestSelectEdgeConditionBeatsWeight(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{"weight": "100"}},
			{From: "A", To: "C", Attrs: map[string]string{"condition": "outcome=success", "weight": "1"}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge == nil || edge.To != "C" {
		t.Fatalf("got edge to %v, want C (condition beats weight)", edge)
	}
}

func TestNormalizeLabel(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"Yes", "yes"},
		{"[Y] Yes, deploy", "yes, deploy"},
		{"Y) Yes", "yes"},
		{"Y - Yes", "yes"},
		{"  Approve  ", "approve"},
	}
	for _, tt := range tests {
		got := normalizeLabel(tt.input)
		if got != tt.want {
			t.Errorf("normalizeLabel(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run "TestSelectEdge|TestNormalizeLabel"`
Expected: compilation error

- [ ] **Step 3: Implement edge selection**

```go
package engine

import (
	"regexp"
	"slices"
	"strings"

	"github.com/paulsmith/attractor/internal/dot"
)

// selectEdge implements the 5-step edge selection algorithm.
func selectEdge(node *dot.Node, outcome *Outcome, ctx *Context, g *dot.Graph) *dot.Edge {
	edges := g.OutgoingEdges(node.ID)
	if len(edges) == 0 {
		return nil
	}

	// Step 1: condition-matched edges
	var condMatched []*dot.Edge
	for _, e := range edges {
		cond := e.Condition()
		if cond == "" {
			continue
		}
		ok, err := EvaluateCondition(cond, outcome, ctx)
		if err == nil && ok {
			condMatched = append(condMatched, e)
		}
	}
	if len(condMatched) > 0 {
		return bestByWeightThenLexical(condMatched)
	}

	// Step 2: preferred label match
	if outcome.PreferredLabel != "" {
		normalizedPref := normalizeLabel(outcome.PreferredLabel)
		for _, e := range edges {
			if normalizeLabel(e.Label()) == normalizedPref {
				return e
			}
		}
	}

	// Step 3: suggested next IDs
	if len(outcome.SuggestedNextIDs) > 0 {
		for _, suggestedID := range outcome.SuggestedNextIDs {
			for _, e := range edges {
				if e.To == suggestedID {
					return e
				}
			}
		}
	}

	// Step 4 & 5: weight with lexical tiebreak (unconditional edges only)
	var unconditional []*dot.Edge
	for _, e := range edges {
		if e.Condition() == "" {
			unconditional = append(unconditional, e)
		}
	}
	if len(unconditional) > 0 {
		return bestByWeightThenLexical(unconditional)
	}

	// fallback: any edge
	return bestByWeightThenLexical(edges)
}

func bestByWeightThenLexical(edges []*dot.Edge) *dot.Edge {
	if len(edges) == 0 {
		return nil
	}
	slices.SortFunc(edges, func(a, b *dot.Edge) int {
		wa, wb := a.Weight(), b.Weight()
		if wa != wb {
			return wb - wa // descending weight
		}
		return strings.Compare(a.To, b.To) // ascending lexical
	})
	return edges[0]
}

// acceleratorPattern matches patterns like "[Y] ", "Y) ", "Y - "
var acceleratorPattern = regexp.MustCompile(`^(?:\[.\]\s*|.\)\s*|.\s*-\s*)`)

func normalizeLabel(label string) string {
	label = strings.TrimSpace(label)
	label = strings.ToLower(label)
	label = acceleratorPattern.ReplaceAllString(label, "")
	return strings.TrimSpace(label)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run "TestSelectEdge|TestNormalizeLabel"`
Expected: all PASS

- [ ] **Step 5: Commit**

```bash
jj desc -m "Add 5-step edge selection algorithm"
jj new
```

---

### Task 13: Events

**Files:**
- Create: `internal/engine/events.go`

- [ ] **Step 1: Define engine events and emitter**

```go
package engine

import "time"

// EngineEventKind identifies the type of engine event.
type EngineEventKind int

const (
	EventPipelineStarted EngineEventKind = iota
	EventPipelineCompleted
	EventPipelineFailed
	EventStageStarted
	EventStageCompleted
	EventStageFailed
)

// EngineEvent is an event emitted during pipeline execution.
type EngineEvent struct {
	Kind      EngineEventKind
	Timestamp time.Time
	NodeID    string
	Data      EngineEventData
}

// EngineEventData carries event-specific fields.
type EngineEventData struct {
	PipelineName string
	Duration     time.Duration
	Error        string
	Outcome      *Outcome
}

// EventEmitter sends engine events to a consumer.
type EventEmitter interface {
	Emit(event EngineEvent)
}

// channelEmitter sends events to a buffered channel.
type channelEmitter struct {
	ch chan<- EngineEvent
}

func (e *channelEmitter) Emit(event EngineEvent) {
	event.Timestamp = time.Now()
	select {
	case e.ch <- event:
	default:
		// drop if full — avoids blocking the engine
	}
}

// noopEmitter discards events (for testing).
type noopEmitter struct{}

func (e *noopEmitter) Emit(_ EngineEvent) {}
```

- [ ] **Step 2: Commit**

```bash
jj desc -m "Add engine event types and emitter"
jj new
```

---

### Task 14: Engine Core Loop

**Files:**
- Create: `internal/engine/engine.go`
- Create: `internal/engine/engine_test.go`

- [ ] **Step 1: Write engine integration tests**

```go
package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/paulsmith/attractor/internal/dot"
)

func TestEngineLinearPipeline(t *testing.T) {
	g := mustParse(t, `digraph T {
		graph [goal="Test goal"]
		start [shape=Mdiamond]
		exit [shape=Msquare]
		work [shape=box, prompt="Do work for $goal"]
		start -> work -> exit
	}`)

	logsRoot := t.TempDir()
	e := New()
	result, err := e.Run(context.Background(), g, RunOptions{
		LogsRoot: logsRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusSuccess {
		t.Fatalf("status = %v, want success", result.Status)
	}
	if len(result.CompletedNodes) != 3 {
		t.Fatalf("completed %d nodes, want 3", len(result.CompletedNodes))
	}

	// check prompt was written with variable expansion
	promptData, err := os.ReadFile(filepath.Join(logsRoot, "work", "prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(promptData); got != "Do work for Test goal" {
		t.Fatalf("prompt = %q", got)
	}

	// check status.json
	statusData, err := os.ReadFile(filepath.Join(logsRoot, "work", "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(statusData) == 0 {
		t.Fatal("status.json is empty")
	}
}

func TestEngineConditionalRouting(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		gate [shape=diamond]
		yes_path [shape=box, prompt="Yes"]
		no_path [shape=box, prompt="No"]

		start -> gate
		gate -> yes_path [condition="outcome=success"]
		gate -> no_path [condition="outcome=fail"]
		yes_path -> exit
		no_path -> exit
	}`)

	e := New()
	result, err := e.Run(context.Background(), g, RunOptions{LogsRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// conditional handler returns success, so yes_path should be taken
	found := false
	for _, id := range result.CompletedNodes {
		if id == "yes_path" {
			found = true
		}
		if id == "no_path" {
			t.Fatal("no_path should not be visited")
		}
	}
	if !found {
		t.Fatal("yes_path not visited")
	}
}

func TestEngineValidationFailure(t *testing.T) {
	g := mustParse(t, `digraph T {
		A -> B
	}`)

	e := New()
	_, err := e.Run(context.Background(), g, RunOptions{LogsRoot: t.TempDir()})
	if err == nil {
		t.Fatal("want error for invalid graph (no start node)")
	}
}

func TestEngineContextPropagation(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		A [shape=box, prompt="Step A"]
		B [shape=box, prompt="Step B"]
		start -> A -> B -> exit
	}`)

	e := New()
	result, err := e.Run(context.Background(), g, RunOptions{LogsRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// last_stage should be "B"
	if result.FinalContext["last_stage"] != "B" {
		t.Fatalf("last_stage = %q, want B", result.FinalContext["last_stage"])
	}
}

func TestEngineManifest(t *testing.T) {
	g := mustParse(t, `digraph MyPipeline {
		graph [goal="Build it"]
		start [shape=Mdiamond]
		exit [shape=Msquare]
		start -> exit
	}`)

	logsRoot := t.TempDir()
	e := New()
	_, err := e.Run(context.Background(), g, RunOptions{LogsRoot: logsRoot})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(logsRoot, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("manifest.json is empty")
	}
}

func TestEngineFailEdge(t *testing.T) {
	// custom backend that returns FAIL for specific node
	backend := &testBackend{
		outcomes: map[string]*Outcome{
			"fragile": {Status: StatusFail, FailureReason: "broke"},
		},
	}

	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		fragile [shape=box, prompt="Might fail"]
		recover [shape=box, prompt="Recovery"]

		start -> fragile
		fragile -> exit [condition="outcome=success"]
		fragile -> recover [condition="outcome=fail"]
		recover -> exit
	}`)

	e := New(WithBackend(backend))
	result, err := e.Run(context.Background(), g, RunOptions{LogsRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, id := range result.CompletedNodes {
		if id == "recover" {
			found = true
		}
	}
	if !found {
		t.Fatal("recover node not visited after failure")
	}
}

// testBackend returns predetermined outcomes per node ID.
type testBackend struct {
	outcomes map[string]*Outcome
}

func (b *testBackend) Run(_ context.Context, node *dot.Node, _ string, _ *ExecutionContext) (*Outcome, error) {
	if o, ok := b.outcomes[node.ID]; ok {
		return o, nil
	}
	return &Outcome{
		Status: StatusSuccess,
		ContextUpdates: map[string]string{
			"last_stage":    node.ID,
			"last_response": "test response",
		},
	}, nil
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestEngine`
Expected: compilation error

- [ ] **Step 3: Implement the engine**

```go
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/paulsmith/attractor/internal/dot"
)

// Engine runs DOT-graph pipelines.
type Engine struct {
	registry *handlerRegistry
	backend  CodergenBackend
}

// Option configures the engine.
type Option func(*Engine)

// WithBackend sets the CodergenBackend.
func WithBackend(b CodergenBackend) Option {
	return func(e *Engine) {
		e.backend = b
	}
}

// New creates an Engine with built-in handlers registered.
func New(opts ...Option) *Engine {
	e := &Engine{
		registry: newHandlerRegistry(),
	}
	for _, opt := range opts {
		opt(e)
	}
	e.registry.register("start", &startHandler{})
	e.registry.register("exit", &exitHandler{})
	e.registry.register("conditional", &conditionalHandler{})
	e.registry.register("codergen", &codergenHandler{backend: e.backend})
	e.registry.defaultHandler = &codergenHandler{backend: e.backend}
	return e
}

// RunOptions configures a pipeline run.
type RunOptions struct {
	LogsRoot string
	Events   chan<- EngineEvent
}

// RunResult is the outcome of a pipeline run.
type RunResult struct {
	Status         Status
	CompletedNodes []string
	FinalContext   map[string]string
}

// Run executes a pipeline.
func (e *Engine) Run(ctx context.Context, g *dot.Graph, opts RunOptions) (*RunResult, error) {
	// Validate
	diags := Validate(g)
	if HasErrors(diags) {
		var msgs []string
		for _, d := range diags {
			if d.Severity == SeverityError {
				msgs = append(msgs, fmt.Sprintf("%s: %s", d.Rule, d.Message))
			}
		}
		return nil, fmt.Errorf("validation failed: %s", strings.Join(msgs, "; "))
	}

	// Set up event emitter
	var emitter EventEmitter
	if opts.Events != nil {
		emitter = &channelEmitter{ch: opts.Events}
	} else {
		emitter = &noopEmitter{}
	}

	// Initialize context
	pctx := NewContext()
	if goal := g.Goal(); goal != "" {
		pctx.Set("graph.goal", goal)
	}

	// Create logs dir and write manifest
	if opts.LogsRoot != "" {
		if err := os.MkdirAll(opts.LogsRoot, 0o755); err != nil {
			return nil, fmt.Errorf("create logs root: %w", err)
		}
		manifest := map[string]string{
			"name":       g.Name,
			"goal":       g.Goal(),
			"started_at": time.Now().UTC().Format(time.RFC3339),
		}
		data, _ := json.MarshalIndent(manifest, "", "  ")
		_ = os.WriteFile(filepath.Join(opts.LogsRoot, "manifest.json"), data, 0o644)
	}

	// Find start node
	var startNode *dot.Node
	for _, n := range g.Nodes {
		if n.Shape() == "Mdiamond" {
			startNode = n
			break
		}
	}
	if startNode == nil {
		return nil, fmt.Errorf("no start node found")
	}

	ec := &ExecutionContext{
		PipelineCtx: pctx,
		Graph:       g,
		LogsRoot:    opts.LogsRoot,
		Events:      emitter,
	}

	emitter.Emit(EngineEvent{
		Kind: EventPipelineStarted,
		Data: EngineEventData{PipelineName: g.Name},
	})

	current := startNode
	var completedNodes []string
	pipelineStart := time.Now()

	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// Terminal node?
		if current.Shape() == "Msquare" {
			handler := e.registry.resolve(current)
			outcome, err := handler.Execute(ctx, current, ec)
			if err != nil {
				emitter.Emit(EngineEvent{
					Kind:   EventPipelineFailed,
					NodeID: current.ID,
					Data:   EngineEventData{Error: err.Error()},
				})
				return nil, fmt.Errorf("exit handler error: %w", err)
			}
			completedNodes = append(completedNodes, current.ID)
			_ = outcome // exit handler always succeeds
			break
		}

		// Execute handler
		handler := e.registry.resolve(current)
		emitter.Emit(EngineEvent{Kind: EventStageStarted, NodeID: current.ID})
		stageStart := time.Now()

		outcome, err := handler.Execute(ctx, current, ec)
		if err != nil {
			emitter.Emit(EngineEvent{
				Kind:   EventStageFailed,
				NodeID: current.ID,
				Data:   EngineEventData{Error: err.Error()},
			})
			emitter.Emit(EngineEvent{
				Kind: EventPipelineFailed,
				Data: EngineEventData{Error: err.Error()},
			})
			return nil, fmt.Errorf("handler error at %s: %w", current.ID, err)
		}

		completedNodes = append(completedNodes, current.ID)

		// Update context
		pctx.Set("outcome", outcome.Status.String())
		pctx.Set("current_node", current.ID)
		if outcome.PreferredLabel != "" {
			pctx.Set("preferred_label", outcome.PreferredLabel)
		}
		if outcome.ContextUpdates != nil {
			pctx.ApplyUpdates(outcome.ContextUpdates)
		}

		emitter.Emit(EngineEvent{
			Kind:   EventStageCompleted,
			NodeID: current.ID,
			Data: EngineEventData{
				Duration: time.Since(stageStart),
				Outcome:  outcome,
			},
		})

		// Select next edge
		nextEdge := selectEdge(current, outcome, pctx, g)
		if nextEdge == nil {
			if outcome.Status == StatusFail {
				emitter.Emit(EngineEvent{
					Kind: EventPipelineFailed,
					Data: EngineEventData{Error: fmt.Sprintf("stage %s failed with no outgoing fail edge", current.ID)},
				})
				return &RunResult{
					Status:         StatusFail,
					CompletedNodes: completedNodes,
					FinalContext:   pctx.Snapshot(),
				}, fmt.Errorf("stage %s failed with no outgoing fail edge", current.ID)
			}
			break
		}

		nextNode, ok := g.Nodes[nextEdge.To]
		if !ok {
			return nil, fmt.Errorf("edge target %q not found", nextEdge.To)
		}
		current = nextNode
	}

	emitter.Emit(EngineEvent{
		Kind: EventPipelineCompleted,
		Data: EngineEventData{Duration: time.Since(pipelineStart)},
	})

	return &RunResult{
		Status:         StatusSuccess,
		CompletedNodes: completedNodes,
		FinalContext:   pctx.Snapshot(),
	}, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/engine/ -v -run TestEngine`
Expected: all PASS

- [ ] **Step 5: Run all tests across both packages**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./internal/dot/ ./internal/engine/ -v`
Expected: all PASS

- [ ] **Step 6: Commit**

```bash
jj desc -m "Add engine core loop with graph traversal"
jj new
```

---

### Task 15: Final Integration — Squash and Advance Bookmark

- [ ] **Step 1: Run full test suite**

Run: `cd /Users/paul/projects/incubator/attractor && go test ./...`
Expected: all PASS

- [ ] **Step 2: Review commit history and squash**

```bash
jj log
```

Squash the implementation commits into a single commit:

```bash
jj new @- # start fresh above the chain
# (use jj squash as appropriate to consolidate)
jj desc -m "Add attractor engine: DOT parser and pipeline runner"
```

- [ ] **Step 3: Advance main bookmark**

```bash
jj tug
```
