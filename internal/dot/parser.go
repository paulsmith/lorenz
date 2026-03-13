package dot

import "strings"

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
	if p.cur.kind == tokError {
		return p.cur, parseError(p.cur.pos, "%s", p.cur.text)
	}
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
	if p.cur.kind == tokError {
		return nil, parseError(p.cur.pos, "%s", p.cur.text)
	}
	if p.cur.kind == tokIdent || p.cur.kind == tokString {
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
	if p.cur.kind == tokError {
		return parseError(p.cur.pos, "%s", p.cur.text)
	}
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

	var subgraphClass *string

	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		// handle subgraph-level key=value (like label = "Loop A")
		if p.cur.kind == tokIdent && p.cur.text != "node" && p.cur.text != "edge" && p.cur.text != "subgraph" && p.cur.text != "graph" {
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
			// not an attr decl — handle inline
			if p.cur.kind == tokLBracket {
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

	// handle class attribute (process when classes haven't been set yet)
	if len(node.Classes) == 0 {
		if cls, ok := node.Attrs["class"]; ok && cls != "" {
			for _, c := range strings.Split(cls, ",") {
				c = strings.TrimSpace(c)
				if c != "" {
					node.Classes = append(node.Classes, c)
				}
			}
		}
	}

	// add subgraph-derived class (deduplicated)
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
	if p.cur.kind == tokError {
		return "", parseError(p.cur.pos, "%s", p.cur.text)
	}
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
