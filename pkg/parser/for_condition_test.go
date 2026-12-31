package parser

import (
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

func parseForSource(src string) (*ast.Program, []string) {
	p := NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	return prog, p.Errors()
}

func TestParseForCondition(t *testing.T) {
	bodies := []struct {
		name string
		src  string // source after the condition
	}{
		{"block", ":\n    print \"a\"\nprint \"b\"\n"},
		{"inline", ": print \"a\"\nprint \"b\"\n"},
		{"explicit-indent", ": +;\nprint \"a\"\n;;\nprint \"b\"\n"},
	}
	conds := []struct {
		name    string
		header  string
		hasCond bool
	}{
		{"variable", "for c", true},
		{"true", "for true", true},
		{"false", "for false", true},
		{"integer", "for 0", true},
		{"nil", "for nil", true},
		{"parenthesised", "for (c)", true},
		{"unary", "for !c", true},
		{"binary", "for i < 3", true},
		{"bare", "for", false},
	}
	for _, cond := range conds {
		for _, body := range bodies {
			t.Run(cond.name+"/"+body.name, func(t *testing.T) {
				src := cond.header + body.src
				prog, errs := parseForSource(src)
				if len(errs) > 0 {
					t.Fatalf("parse %q: %v", src, errs)
				}
				if len(prog.Body) != 2 {
					t.Fatalf("parse %q: got %d statements, want 2", src, len(prog.Body))
				}
				loop, ok := prog.Body[0].(*ast.ForStmt)
				if !ok {
					t.Fatalf("parse %q: first statement is %T", src, prog.Body[0])
				}
				if got := loop.Cond != nil; got != cond.hasCond {
					t.Errorf("parse %q: has condition = %v, want %v", src, got, cond.hasCond)
				}
				if len(loop.Body) != 1 {
					t.Errorf("parse %q: got %d body statements, want 1", src, len(loop.Body))
				}
				if _, ok := prog.Body[1].(*ast.ExprStmt); !ok {
					t.Errorf("parse %q: second statement is %T", src, prog.Body[1])
				}
			})
		}
	}
}

// A header that does not hold an expression before the colon is a syntax error,
// not an unconditional loop.
func TestParseForMalformedCondition(t *testing.T) {
	for _, tc := range []struct{ name, cond string }{
		{"right-paren", ")"},
		{"right-bracket", "]"},
		{"right-brace", "}"},
		{"left-paren", "("},
		{"left-bracket", "["},
		{"left-brace", "{"},
		{"plus", "+"},
		{"minus", "-"},
		{"not", "!"},
		{"comma", ","},
		{"assign", "="},
		{"semicolon", ";"},
		{"newline", "\n"},
		{"if", "if"},
		{"for", "for"},
		{"break", "break"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runInlineBodySubprocess(t) {
				return
			}
			src := "for " + tc.cond + ":\n    break\nprint \"b\"\n"
			_, errs := parseForSource(src)
			if len(errs) == 0 {
				t.Fatalf("parse %q: no syntax error", src)
			}
			if !strings.Contains(errs[0], "unexpected token") {
				t.Errorf("parse %q: first error = %q", src, errs[0])
			}
		})
	}
}
