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

func TestLexerBareMinus(t *testing.T) {
	// A bare '-' not followed by '>' or a digit should not produce tokInt
	input := `- A`
	l := newLexer(input)

	tok := l.next()
	if tok.kind == tokInt {
		t.Fatalf("bare '-' should not produce tokInt, got (%v, %q)", tok.kind, tok.text)
	}
	if tok.text != "-" {
		t.Fatalf("got text %q, want %q", tok.text, "-")
	}

	tok = l.next()
	if tok.kind != tokIdent || tok.text != "A" {
		t.Fatalf("got (%v, %q), want (ident, A)", tok.kind, tok.text)
	}
}

func TestLexerUnknownCharacter(t *testing.T) {
	input := `@`
	l := newLexer(input)

	tok := l.next()
	if tok.kind != tokError {
		t.Fatalf("got kind %v, want tokError for unknown character", tok.kind)
	}
	if tok.pos.line != 1 || tok.pos.column != 1 {
		t.Fatalf("error pos = %v, want 1:1", tok.pos)
	}
}

func TestLexerUnterminatedString(t *testing.T) {
	input := `"hello`
	l := newLexer(input)

	tok := l.next()
	if tok.kind != tokError {
		t.Fatalf("got kind %v, want tokError for unterminated string", tok.kind)
	}
	if tok.pos.line != 1 || tok.pos.column != 1 {
		t.Fatalf("error pos = %v, want 1:1", tok.pos)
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
