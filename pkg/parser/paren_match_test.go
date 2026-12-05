package parser

import (
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

// A match expression inside parentheses cannot use indentation, because the
// lexer does not emit INDENT/DEDENT inside brackets. The parser must report a
// syntax error for it instead of panicking.
func TestParenthesizedMatchWithoutBlockMarkersReportsError(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"assignment", "v = 1\nx = (match v:\n    case _: 1)\n"},
		{"call argument", "v = 1\nprint (match v:\n    case _: 1)\n"},
		{"closing paren on its own line", "v = 1\nx = (match v:\n    case _: 1\n)\n"},
		{"without a trailing newline", "x = (match v:\n    case _: 1)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewParser(lexer.NewLexer(tt.input))
			p.ParseProgram()
			if len(p.Errors()) == 0 {
				t.Fatalf("expected a syntax error for %q, got none", tt.input)
			}
		})
	}
}

// A parenthesized match that uses explicit block markers still parses and is
// marked as wrapped in parentheses.
func TestParenthesizedMatchWithBlockMarkers(t *testing.T) {
	input := "n = 5\nx = (match n: +; case Int: +; 1;;)\n"
	p := NewParser(lexer.NewLexer(input))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	var found *ast.MatchExpr
	for _, stmt := range prog.Body {
		if d, ok := stmt.(*ast.VarDecl); ok {
			if m, ok := d.Value.(*ast.MatchExpr); ok {
				found = m
			}
		}
	}
	if found == nil {
		t.Fatalf("expected a variable declaration whose value is a match expression")
	}
	if !found.WrappedInParens {
		t.Errorf("expected the match expression to be marked as wrapped in parentheses")
	}
}
