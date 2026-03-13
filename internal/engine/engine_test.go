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

func TestEngineContextCancellation(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		A [shape=box, prompt="Step A"]
		B [shape=box, prompt="Step B"]
		start -> A -> B -> exit
	}`)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	e := New()
	_, err := e.Run(ctx, g, RunOptions{LogsRoot: t.TempDir()})
	if err == nil {
		t.Fatal("want error for cancelled context")
	}
}

func TestEngineAllConditionalEdgesFail(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		gate [shape=diamond]
		A [shape=box, prompt="A"]

		start -> gate
		gate -> A [condition="outcome=fail"]
		gate -> exit [condition="outcome=retry"]
	}`)

	e := New()
	// conditional handler returns success, so neither condition matches
	// engine should break out of the loop (no valid next edge, outcome != fail)
	result, err := e.Run(context.Background(), g, RunOptions{LogsRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusSuccess {
		t.Fatalf("status = %v, want success (graceful exit when no edge matches)", result.Status)
	}
}

func TestEngineNoLogsRoot(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		work [shape=box, prompt="Do work"]
		start -> work -> exit
	}`)

	e := New()
	result, err := e.Run(context.Background(), g, RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusSuccess {
		t.Fatalf("status = %v, want success", result.Status)
	}
}

func TestEngineNilOutcomeFromBackend(t *testing.T) {
	backend := &nilBackend{}
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		work [shape=box, prompt="Do work"]
		start -> work
		work -> exit [condition="outcome=success"]
		work -> exit [condition="outcome=fail"]
	}`)

	e := New(WithBackend(backend))
	result, err := e.Run(context.Background(), g, RunOptions{LogsRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// nil outcome should be converted to fail, but pipeline should still complete
	if result == nil {
		t.Fatal("want non-nil result")
	}
}

// nilBackend returns (nil, nil) to test nil outcome guard.
type nilBackend struct{}

func (b *nilBackend) Run(_ context.Context, _ *dot.Node, _ string, _ *ExecutionContext) (*Outcome, error) {
	return nil, nil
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
