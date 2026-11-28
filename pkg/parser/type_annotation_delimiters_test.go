package parser

import (
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

func TestTypeAnnotationDelimiterErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"unclosed variable annotation", "t:(", "expected ')' to close"},
		{"unclosed case pattern", "match v:\n    case [", "expected ']' to close"},
		{"wrong closer in parenthesized annotation", "(x: In{)", "expected '}' to close"},
		{"crossed delimiters with equal counts", "t: ([Int)] = 0", "expected ']' to close"},
		{"wrong closer in case pattern", "match v:\n    case {String: [Int}:\n        1", "expected ']' to close"},
		{"case pattern starts with closer", "match v:\n    case ):\n        1", "unmatched ')' in case pattern"},
		{"case pattern followed by extra closer", "match v:\n    case [T]]:\n        1", "unmatched ']' in case pattern"},
		{"case binding followed by extra closer", "match v:\n    case T as value}:\n        1", "unmatched '}' in case pattern"},
		{"function parameter missing closer", "def f(x: [Int):\n    x", "expected ']' to close"},
		{"type parameter constraint missing closer", "def f[T: (Int](x: T):\n    x", "expected ')' to close"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewParser(lexer.NewLexer(tt.input))
			p.ParseProgram()
			for _, err := range p.Errors() {
				if strings.Contains(err, tt.want) {
					return
				}
			}
			t.Fatalf("expected error containing %q, got %v", tt.want, p.Errors())
		})
	}
}

func TestTypeAnnotationNestedDelimiters(t *testing.T) {
	input := `def f[T: [Int]](x: {
    String: [(T, Int)]
}, y: (Int, String)) -> [T]:
    x
`
	p := NewParser(lexer.NewLexer(input))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("unexpected parser errors: %v", p.Errors())
	}
	if len(program.Body) != 1 {
		t.Fatalf("expected one function, got %d statements", len(program.Body))
	}
	fn, ok := program.Body[0].(*ast.FuncDef)
	if !ok {
		t.Fatalf("expected function declaration, got %T", program.Body[0])
	}
	if len(fn.TypeParams) != 1 || fn.TypeParams[0].Constraint != "[Int]" {
		t.Errorf("unexpected type parameters: %+v", fn.TypeParams)
	}
	if len(fn.Params) != 2 || fn.Params[0].TypeAnnot != "{String: [(T, Int)]}" || fn.Params[1].TypeAnnot != "(Int, String)" {
		t.Errorf("unexpected parameters: %+v", fn.Params)
	}
	if fn.ReturnType != "[T]" || len(fn.Body) != 1 {
		t.Errorf("unexpected function return type or body: %+v", fn)
	}
}

func TestCasePatternNestedDelimiters(t *testing.T) {
	input := `match v:
    case {String: [
        (Int, String)
    ]} as items:
        items
    case _:
        nil
`
	p := NewParser(lexer.NewLexer(input))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("unexpected parser errors: %v", p.Errors())
	}
	if len(program.Body) != 1 {
		t.Fatalf("expected one match statement, got %d statements", len(program.Body))
	}
	stmt, ok := program.Body[0].(*ast.ExprStmt)
	if !ok {
		t.Fatalf("expected expression statement, got %T", program.Body[0])
	}
	match, ok := stmt.Value.(*ast.MatchExpr)
	if !ok {
		t.Fatalf("expected match expression, got %T", stmt.Value)
	}
	if len(match.Cases) != 2 {
		t.Fatalf("expected two cases, got %d", len(match.Cases))
	}
	first := match.Cases[0]
	if first.Pattern != "{String: [(Int, String)]}" || first.AsName != "items" || len(first.Body) != 1 {
		t.Errorf("unexpected first case: %+v", first)
	}
	fallback := match.Cases[1]
	if fallback.Pattern != "_" || len(fallback.Body) != 1 {
		t.Errorf("unexpected fallback case: %+v", fallback)
	}
}
