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

func TestSelectEdgePreferredLabelRespectsCondition(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{"label": "retry", "condition": "outcome=fail"}},
			{From: "A", To: "C", Attrs: map[string]string{}},
		},
	}
	// outcome is success but preferred label matches a fail-condition edge
	outcome := &Outcome{Status: StatusSuccess, PreferredLabel: "retry"}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	// should NOT take the condition-guarded edge; should fall through to unconditional
	if edge == nil || edge.To != "C" {
		t.Fatalf("got edge to %v, want C (preferred label should not bypass condition)", edge)
	}
}

func TestSelectEdgeSuggestedIDRespectsCondition(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{"condition": "outcome=fail"}},
			{From: "A", To: "C", Attrs: map[string]string{}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess, SuggestedNextIDs: []string{"B"}}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge == nil || edge.To != "C" {
		t.Fatalf("got edge to %v, want C (suggested ID should not bypass condition)", edge)
	}
}

func TestSelectEdgeAllConditionalNoneMatch(t *testing.T) {
	g := &dot.Graph{
		Nodes: map[string]*dot.Node{
			"A": {ID: "A", Attrs: map[string]string{}},
			"B": {ID: "B", Attrs: map[string]string{}},
			"C": {ID: "C", Attrs: map[string]string{}},
		},
		Edges: []*dot.Edge{
			{From: "A", To: "B", Attrs: map[string]string{"condition": "outcome=fail"}},
			{From: "A", To: "C", Attrs: map[string]string{"condition": "outcome=retry"}},
		},
	}
	outcome := &Outcome{Status: StatusSuccess}
	edge := selectEdge(g.Nodes["A"], outcome, NewContext(), g)
	if edge != nil {
		t.Fatalf("got edge to %v, want nil (all conditional, none match)", edge.To)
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
