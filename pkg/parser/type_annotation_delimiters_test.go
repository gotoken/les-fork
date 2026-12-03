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
		{"wrong closer in parenthesized annotation", "t: (In{) = 0", "expected '}' to close"},
		{"crossed delimiters with equal counts", "t: ([Int)] = 0", "expected ']' to close"},
		{"wrong closer in case pattern", "match v:\n    case {String: [Int}:\n        1", "expected ']' to close"},
		{"case pattern starts with closer", "match v:\n    case ):\n        1", "unmatched ')' in case pattern"},
		{"case pattern followed by extra closer", "match v:\n    case [T]]:\n        1", "unmatched ']' in case pattern"},
		{"case binding followed by extra closer", "match v:\n    case T as value}:\n        1", "unmatched '}' in case pattern"},
		{"function parameter missing closer", "def f(x: [Int):\n    x", "expected ']' to close"},
		{"type parameter constraint missing closer", "def f[T: (Int](x: T):\n    x", "expected ')' to close"},
		{"is expression unclosed paren", "x is (", "expected ')' to close"},
		{"is expression unclosed bracket", "x is [", "expected ']' to close"},
		{"is expression wrong closer in parens", "(x is {)", "expected '}' to close"},
		{"is expression crossed delimiters", "x is ([Int)]", "expected ']' to close"},
		{"is expression unclosed inside block", "if cond:\n    x is [\n", "expected ']' to close"},
		{"variable annotation starts with closer", "t: ] = 0", "expected type annotation, got ']'"},
		{"variable annotation empty before assign", "t: = 0", "expected type annotation, got '='"},
		{"type parameter constraint starts with closer", "def f[T: )](x: T):\n    x", "expected type annotation, got ')'"},
		{"function parameter starts with closer", "def f(x: ]):\n    x", "expected type annotation, got ']'"},
		{"return type starts with closer", "def f(x: Int) -> ]:\n    x", "expected type annotation, got ']'"},
		{"lambda parameter starts with closer", "|x: ], y|: x", "expected type annotation, got ']'"},
		{"case binding without pattern followed by extra closer", "match v:\n    case as value}:\n        1", "unmatched '}' in case pattern"},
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

func TestIsExprNestedDelimiters(t *testing.T) {
	input := `a = x is {
    String: [(Int, String)]
}
b = (x is (Int | String)) ? 1 : 0
c = x is [Int] | nil
`
	p := NewParser(lexer.NewLexer(input))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("unexpected parser errors: %v", p.Errors())
	}
	if len(program.Body) != 3 {
		t.Fatalf("expected 3 statements, got %d", len(program.Body))
	}

	declA, ok := program.Body[0].(*ast.VarDecl)
	if !ok {
		t.Fatalf("expected VarDecl for a, got %T", program.Body[0])
	}
	isA, ok := declA.Value.(*ast.IsExpr)
	if !ok || isA.TypeAnnot != "{String: [(Int, String)]}" {
		t.Errorf("unexpected first is expr: %+v", declA.Value)
	}

	declB, ok := program.Body[1].(*ast.VarDecl)
	if !ok {
		t.Fatalf("expected VarDecl for b, got %T", program.Body[1])
	}
	ternB, ok := declB.Value.(*ast.TernaryExpr)
	if !ok {
		t.Fatalf("expected TernaryExpr for b, got %T", declB.Value)
	}
	isB, ok := ternB.Cond.(*ast.IsExpr)
	if !ok || isB.TypeAnnot != "(Int | String)" {
		t.Errorf("unexpected parenthesized is expr: %+v", ternB.Cond)
	}

	declC, ok := program.Body[2].(*ast.VarDecl)
	if !ok {
		t.Fatalf("expected VarDecl for c, got %T", program.Body[2])
	}
	isC, ok := declC.Value.(*ast.IsExpr)
	if !ok || isC.TypeAnnot != "[Int] | nil" {
		t.Errorf("unexpected third is expr: %+v", declC.Value)
	}
}
