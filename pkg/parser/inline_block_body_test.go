package parser

import (
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

func parseInlineBodyProgram(t *testing.T, src string) *ast.Program {
	t.Helper()
	p := NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) != 0 {
		t.Fatalf("unexpected parser errors for %q: %v", src, errs)
	}
	return prog
}

func printCallee(t *testing.T, s ast.Stmt) {
	t.Helper()
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		t.Fatalf("statement has type %T, want *ast.ExprStmt", s)
	}
	if _, ok := es.Value.(*ast.CallExpr); !ok {
		t.Fatalf("expression has type %T, want *ast.CallExpr", es.Value)
	}
}

// A body written after the colon on the same line is the body of the
// statement, exactly as if it were on the next line, indented.
func TestInlineIfBody(t *testing.T) {
	for _, tc := range []struct {
		name, src         string
		wantTop, wantThen int
		wantElse          int
	}{
		{"then", "if c: print \"a\"\nprint \"after\"\n", 2, 1, 0},
		{"then-eof", "if c: print \"a\"", 1, 1, 0},
		{"then-else", "if c: print \"a\"\nelse: print \"b\"\nprint \"after\"\n", 2, 1, 1},
		{"block-then-inline-else", "if c:\n    print \"a\"\nelse: print \"b\"\nprint \"after\"\n", 2, 1, 1},
		{"inline-then-block-else", "if c: print \"a\"\nelse:\n    print \"b\"\nprint \"after\"\n", 2, 1, 1},
		{"trailing-comment", "if c: print \"a\" # note\nelse: print \"b\" # note\nprint \"after\"\n", 2, 1, 1},
		{"semicolon-after-body", "if c: print \"a\"; print \"after\"\n", 2, 1, 0},
		{"nested-in-block", "def f():\n    if c: print \"a\"\n    else: print \"b\"\n    print \"after\"\nf()\n", 2, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog := parseInlineBodyProgram(t, tc.src)
			stmts := prog.Body
			if fd, ok := stmts[0].(*ast.FuncDef); ok {
				stmts = fd.Body
			}
			if len(stmts) != tc.wantTop {
				t.Fatalf("got %d statements, want %d", len(stmts), tc.wantTop)
			}
			ifs, ok := stmts[0].(*ast.IfStmt)
			if !ok {
				t.Fatalf("first statement has type %T, want *ast.IfStmt", stmts[0])
			}
			if len(ifs.ThenBody) != tc.wantThen || len(ifs.ElseBody) != tc.wantElse {
				t.Fatalf("then=%d else=%d, want then=%d else=%d", len(ifs.ThenBody), len(ifs.ElseBody), tc.wantThen, tc.wantElse)
			}
			for _, s := range ifs.ThenBody {
				printCallee(t, s)
			}
			for _, s := range ifs.ElseBody {
				printCallee(t, s)
			}
		})
	}
}

func TestInlineForBody(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		wantCond  bool
	}{
		{"cond", "i = 0\nfor i < 3: i = i + 1\nprint i\n", true},
		{"infinite-break", "for: break\nprint \"done\"\n", false},
		{"cond-comment", "i = 0\nfor i < 3: i = i + 1 # step\nprint i\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog := parseInlineBodyProgram(t, tc.src)
			var fs *ast.ForStmt
			for _, s := range prog.Body {
				if f, ok := s.(*ast.ForStmt); ok {
					fs = f
				}
			}
			if fs == nil {
				t.Fatalf("no for statement in %#v", prog.Body)
			}
			if (fs.Cond != nil) != tc.wantCond {
				t.Fatalf("cond present = %v, want %v", fs.Cond != nil, tc.wantCond)
			}
			if len(fs.Body) != 1 {
				t.Fatalf("for body has %d statements, want 1", len(fs.Body))
			}
			last := prog.Body[len(prog.Body)-1]
			if _, ok := last.(*ast.ExprStmt); !ok || len(prog.Body) != 2+boolInt(tc.wantCond) {
				t.Fatalf("the statement after the loop was absorbed or lost: %d top-level statements", len(prog.Body))
			}
		})
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestInlineCaseBody(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		wantCases int
		wantTop   int
	}{
		{"value", "match 1:\n    case Int: \"int\"\n    case String: \"str\"\nprint \"after\"\n", 2, 2},
		{"call", "match 1:\n    case Int: print \"matched\"\nprint \"after\"\n", 1, 2},
		{"mixed-inline-and-block", "match 1:\n    case Int: \"int\"\n    case String:\n        \"str\"\n    case _: \"other\"\nprint \"after\"\n", 3, 2},
		{"comment", "match 1:\n    case Int: \"int\" # c\n    case _: \"other\"\n", 2, 1},
		{"eof", "match 1:\n    case Int: \"int\"", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog := parseInlineBodyProgram(t, tc.src)
			if len(prog.Body) != tc.wantTop {
				t.Fatalf("got %d top-level statements, want %d", len(prog.Body), tc.wantTop)
			}
			es, ok := prog.Body[0].(*ast.ExprStmt)
			if !ok {
				t.Fatalf("first statement has type %T", prog.Body[0])
			}
			m, ok := es.Value.(*ast.MatchExpr)
			if !ok {
				t.Fatalf("expression has type %T, want *ast.MatchExpr", es.Value)
			}
			if len(m.Cases) != tc.wantCases {
				t.Fatalf("got %d cases, want %d", len(m.Cases), tc.wantCases)
			}
			for i, c := range m.Cases {
				if len(c.Body) != 1 {
					t.Errorf("case %d (%s) has %d body statements, want 1", i, c.Pattern, len(c.Body))
				}
			}
		})
	}
}

// Forms that already worked must keep their meaning.
func TestInlineBodyKeepsExistingForms(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"inline-def", "def f(x): x\nprint f(1)\n"},
		{"inline-def-return-type", "def f(x: Int): Int: x\nprint f(1)\n"},
		{"error-else-inline", "def f() -> Int | Error:\n    1\nv = f() else: 0\nprint v\n"},
		{"error-else-handler", "def f() -> Int | Error:\n    1\nv = f() else |e|: 0\nprint v\n"},
		{"inline-lambda", "g = |x|: x + 1\nprint g(1)\n"},
		{"block-if", "if true:\n    print \"a\"\nelse:\n    print \"b\"\n"},
		{"block-for", "i = 0\nfor i < 3:\n    i = i + 1\n"},
		{"block-match", "match 1:\n    case Int:\n        \"int\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { parseInlineBodyProgram(t, tc.src) })
	}
}
