package dot

import (
	"strings"
	"testing"
)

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

func TestParseUnterminatedStringInAttr(t *testing.T) {
	_, err := Parse(`digraph G {
		a [label="forgot to close]
	}`)
	if err == nil {
		t.Fatal("want error for unterminated string in attribute")
	}
	if got := err.Error(); !strings.Contains(got, "unterminated string") {
		t.Fatalf("error = %q, want mention of unterminated string", got)
	}
}

func TestParseUnterminatedStringAsGraphName(t *testing.T) {
	_, err := Parse(`digraph "my graph {
		a -> b
	}`)
	if err == nil {
		t.Fatal("want error for unterminated string as graph name")
	}
	if got := err.Error(); !strings.Contains(got, "unterminated string") {
		t.Fatalf("error = %q, want mention of unterminated string", got)
	}
}

func TestParseClassOnLateDeclaration(t *testing.T) {
	// Node first appears in edge chain, then gets class attribute
	g, err := Parse(`digraph T {
		A -> B
		A [class="code"]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	node := g.Nodes["A"]
	if len(node.Classes) != 1 || node.Classes[0] != "code" {
		t.Fatalf("Classes = %v, want [code]", node.Classes)
	}
}

func TestParseQuotedGraphName(t *testing.T) {
	g, err := Parse(`digraph "My Pipeline" {
		start [shape=Mdiamond]
		exit [shape=Msquare]
		start -> exit
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "My Pipeline" {
		t.Fatalf("name = %q, want %q", g.Name, "My Pipeline")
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
