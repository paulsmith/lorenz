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

func TestValidateTypeKnown(t *testing.T) {
	g := mustParse(t, `digraph T {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		work [shape=box, type="bogus"]
		start -> work -> exit
	}`)
	diags := Validate(g)
	found := false
	for _, d := range diags {
		if d.Rule == "type_known" && d.Severity == SeverityWarning {
			found = true
		}
	}
	if !found {
		t.Fatal("want type_known warning for unrecognized type")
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
