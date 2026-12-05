package parser

import (
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

func TestStmtEndRejectsTrailingTokens(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantToken string
	}{
		{
			name:      "parenthesized ident rhs trailing token",
			input:     "y = (f) 42",
			wantToken: "integer 42",
		},
		{
			name:      "parenthesized ident statement start trailing token",
			input:     "(f) 42",
			wantToken: "integer 42",
		},
		{
			name:      "parenthesized member rhs trailing token",
			input:     "y = (obj.m) 42",
			wantToken: "integer 42",
		},
		{
			name:      "generic index callee rhs trailing token",
			input:     "y = id[Int] 42",
			wantToken: "integer 42",
		},
		{
			name:      "generic multi-arg callee rhs trailing token",
			input:     "y = Pair[Int, String] 42",
			wantToken: "integer 42",
		},
		{
			name:      "var decl trailing literal",
			input:     "y = 1 2",
			wantToken: "integer 2",
		},
		{
			name:      "var decl trailing string",
			input:     "y = \"a\" 2",
			wantToken: "integer 2",
		},
		{
			name:      "var decl trailing nil",
			input:     "y = nil 2",
			wantToken: "integer 2",
		},
		{
			name:      "unpack without paren trailing literal",
			input:     "a, b = 1 2",
			wantToken: "integer 2",
		},
		{
			name:      "unpack with paren trailing literal",
			input:     "(a, b) = 1 2",
			wantToken: "integer 2",
		},
		{
			name:      "member assign trailing literal",
			input:     "obj.x = 1 2",
			wantToken: "integer 2",
		},
		{
			name:      "at member assign trailing literal",
			input:     "@x = 1 2",
			wantToken: "integer 2",
		},
		{
			name:      "return rhs trailing literal",
			input:     "def g():\n    return 1 2\n",
			wantToken: "integer 2",
		},
		{
			name:      "break rhs trailing literal",
			input:     "def g():\n    for:\n        break 1 2\n",
			wantToken: "integer 2",
		},
		{
			name:      "continue trailing token",
			input:     "def g():\n    for:\n        continue extra\n",
			wantToken: "identifier 'extra'",
		},
		{
			name:      "inline func body trailing literal",
			input:     "def g(): y = 1 2\n",
			wantToken: "integer 2",
		},
		{
			name:      "import trailing token",
			input:     "import math extra\n",
			wantToken: "identifier 'extra'",
		},
		{
			name:      "module decl trailing token",
			input:     "module mymod extra\n",
			wantToken: "identifier 'extra'",
		},
		{
			name:      "struct embedded trailing token",
			input:     "struct S:\n    Person extra\n",
			wantToken: "identifier 'extra'",
		},
		{
			name:      "struct typed field default trailing token",
			input:     "struct S:\n    x: Int = 1 2\n",
			wantToken: "integer 2",
		},
		{
			name:      "struct untyped field default trailing token",
			input:     "struct S:\n    mk = 1 2\n",
			wantToken: "integer 2",
		},
		{
			name:      "interface embedded trailing token",
			input:     "interface I:\n    Reader extra\n",
			wantToken: "identifier 'extra'",
		},
		{
			name:      "interface method trailing token",
			input:     "interface I:\n    Foo() extra\n",
			wantToken: "identifier 'extra'",
		},
		{
			name:      "inline else return trailing literal",
			input:     "x = a else return 1 2\n",
			wantToken: "integer 2",
		},
		{
			name:      "parenthesized block expr followed by trailing token",
			input:     "x = (1 + a else: +; 2 ;;) 2\n",
			wantToken: "integer 2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewParser(lexer.NewLexer(tt.input))
			_ = p.ParseProgram()
			if len(p.Errors()) == 0 {
				t.Fatalf("expected syntax error for %q, got none", tt.input)
			}
			want := "unexpected token " + tt.wantToken + " at end of statement (expected newline or ';')"
			found := false
			for _, err := range p.Errors() {
				if strings.Contains(err, want) {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected error containing %q, got %v", want, p.Errors())
			}
		})
	}
}

func TestStmtEndErrorRecoveryAndValidBoundaries(t *testing.T) {
	t.Run("trailing token error recovers cleanly on next line", func(t *testing.T) {
		p := NewParser(lexer.NewLexer("y = 1 2\nz = 1\n"))
		prog := p.ParseProgram()
		if len(p.Errors()) != 1 {
			t.Fatalf("expected exactly 1 parser error, got %v", p.Errors())
		}
		if len(prog.Body) != 2 {
			t.Fatalf("expected 2 statements (y = 1 and z = 1), got %d: %#v", len(prog.Body), prog.Body)
		}
		v1, ok1 := prog.Body[0].(*ast.VarDecl)
		v2, ok2 := prog.Body[1].(*ast.VarDecl)
		if !ok1 || v1.Name != "y" || !ok2 || v2.Name != "z" {
			t.Fatalf("unexpected recovered AST statements: %#v", prog.Body)
		}
	})

	t.Run("does not emit duplicate statement end error after delimited expr error", func(t *testing.T) {
		p := NewParser(lexer.NewLexer("x = (1 + 2 3)\nz = 1\n"))
		prog := p.ParseProgram()
		if len(p.Errors()) != 1 {
			t.Fatalf("expected 1 parser error without cascade, got %v", p.Errors())
		}
		if !strings.Contains(p.Errors()[0], "expected ')'") {
			t.Fatalf("expected delimiter error, got %v", p.Errors())
		}
		if len(prog.Body) != 2 {
			t.Fatalf("expected 2 statements after recovery, got %d", len(prog.Body))
		}
	})

	validCases := []struct {
		name  string
		input string
	}{
		{"standalone paren omitted call", "f 42"},
		{"rhs regular call", "y = f(42)"},
		{"rhs function value", "y = f"},
		{"semicolon separator", "x = 1; y = 2"},
		{"module decl newline", "module mymod\nx = 1"},
		{"continue at dedent without trailing newline", "def g():\n    for:\n        continue"},
		{"embedded struct at dedent without trailing newline", "struct S:\n    Person"},
		{"embedded interface at dedent without trailing newline", "interface I:\n    Reader"},
		{"untyped struct field with default", "struct W:\n    mk = 1\n    gid = get_gid()\n"},
		{"struct field default ending with match block", "struct S:\n    x: Int = match v:\n        case Int: 10\n        case _: 20\n    y: Int = 2\n"},
		{"inline lambda wrapping do block", "f = |x|: each() do:\n    print x\nz = 1\n"},
		{"pipe into multiline lambda", "x = a |> |y|:\n    y + 1\nz = 2\n"},
		{"chained pipe into multiline lambda", "x = a |> b |> |y|:\n    y + 1\nz = 2\n"},
		{"binary expr ending with match block", "x = 1 + match v:\n    case Int: 2\n    case _: 3\nz = 4\n"},
		{"ternary ending with match block", "x = cond ? 1 : match v:\n    case Int: 2\n    case _: 3\nz = 4\n"},
		{"parenthesized block expr continues with infix", "x = (1 + a else: +; 2 ;;) + 3\nz = 4\n"},
		{"inline else paren omitted call", "x = a else exit 1\nz = 2\n"},
		{"inline else continue", "def g():\n    for:\n        x = a else continue\n        y = 1\n"},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser(lexer.NewLexer(tc.input))
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("unexpected parser errors for %q: %v", tc.input, p.Errors())
			}
			if len(prog.Body) == 0 {
				t.Fatalf("expected non-empty program for %q", tc.input)
			}
		})
	}
}
