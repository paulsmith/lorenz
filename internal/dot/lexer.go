package dot

import (
	"fmt"
	"strings"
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
		return token{tokError, fmt.Sprintf("unexpected character %q", ch), start}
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
			l.advance()
			l.advance()
			for l.pos < len(l.input) && l.peek() != '\n' {
				l.advance()
			}
			continue
		}
		if ch == '/' && l.peekAt(1) == '*' {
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
	return token{tokError, fmt.Sprintf("unterminated string starting at line %d, col %d", start.line, start.column), start}
}

func (l *lexer) readNumber(start position) token {
	startPos := l.pos
	if l.peek() == '-' {
		l.advance()
		// bare '-' with no following digit is not a number
		if l.pos >= len(l.input) || l.peek() < '0' || l.peek() > '9' {
			return token{tokIdent, "-", start}
		}
	}
	for l.pos < len(l.input) && l.peek() >= '0' && l.peek() <= '9' {
		l.advance()
	}
	// check for duration suffix by peeking ahead without advancing
	if l.pos < len(l.input) && isLetter(l.peek()) {
		savedPos, savedLine, savedCol := l.pos, l.line, l.col
		for l.pos < len(l.input) && isLetter(l.peek()) {
			l.advance()
		}
		suffix := l.input[savedPos:l.pos]
		switch suffix {
		case "ms", "s", "m", "h", "d":
			return token{tokDuration, l.input[startPos:l.pos], start}
		}
		// not a duration suffix — restore position and treat as int followed by ident
		l.pos, l.line, l.col = savedPos, savedLine, savedCol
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
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

// parseError creates a formatted error with position info.
func parseError(pos position, format string, args ...any) error {
	return fmt.Errorf("line %d, col %d: %s", pos.line, pos.column, fmt.Sprintf(format, args...))
}
