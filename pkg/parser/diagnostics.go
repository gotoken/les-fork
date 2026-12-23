package parser

import (
	"les/pkg/ast"
	"les/pkg/lexer"
)

// Diagnostic is one syntax error as values.
type Diagnostic struct {
	Pos     ast.Position
	Message string // without file name and position
	AtEOF   bool   // reported after the last token of the input
}

// Diagnostics returns the same errors as Errors, in the same order.
func (p *Parser) Diagnostics() []Diagnostic {
	last := p.lastSignificant
	var res []Diagnostic
	for i, pos := range p.errorPositions {
		atEOF := pos.Line > last.Line || (pos.Line == last.Line && pos.Col > last.Col)
		res = append(res, Diagnostic{Pos: pos, Message: p.errorMessages[i], AtEOF: atEOF})
	}
	return res
}

// Incomplete reports whether appending more input is needed: the first error is
// at the end of the input, the input ends right after '\', or it ends right
// after a ':' with no body. It is meaningful after ParseProgram.
func (p *Parser) Incomplete() bool {
	continued := p.l.EndedInContinuation()
	if diags := p.Diagnostics(); len(diags) > 0 {
		first := diags[0]
		last := ast.Position{Line: p.lastSignificant.Line, Col: p.lastSignificant.Col}
		return first.AtEOF || (continued && first.Pos == last)
	}
	return continued || p.lastSignificant.Type == lexer.TokenColon
}

// OpenBlock reports whether the input ends inside an indented block. Such an
// input may be complete and still be continued.
func (p *Parser) OpenBlock() bool { return p.l.EndedIndented() }
