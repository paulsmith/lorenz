package dot

import "fmt"

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokError
	tokIdent
	tokString
	tokInt
	tokFloat
	tokBool
	tokDuration
	tokArrow     // ->
	tokLBrace    // {
	tokRBrace    // }
	tokLBracket  // [
	tokRBracket  // ]
	tokEquals    // =
	tokComma     // ,
	tokSemicolon // ;
)

func (k tokenKind) String() string {
	switch k {
	case tokEOF:
		return "EOF"
	case tokError:
		return "error"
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
		return "'->'"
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
