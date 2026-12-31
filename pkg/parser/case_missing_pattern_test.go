package parser

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"les/pkg/ast"
	"les/pkg/lexer"
)

// matchOutline lists the clauses of m with the statements of each body.
func matchOutline(m *ast.MatchExpr) string {
	var clauses []string
	for _, c := range m.Cases {
		var body []string
		for _, s := range c.Body {
			body = append(body, stmtOutline(s))
		}
		clauses = append(clauses, fmt.Sprintf("%s{%s}", c.Pattern, strings.Join(body, " ")))
	}
	return "match[" + strings.Join(clauses, " ") + "]"
}

func stmtOutline(s ast.Stmt) string {
	if e, ok := s.(*ast.ExprStmt); ok {
		switch v := e.Value.(type) {
		case *ast.MatchExpr:
			return matchOutline(v)
		case *ast.IntLit:
			return fmt.Sprint(v.Value)
		}
	}
	return fmt.Sprintf("%T", s)
}

// parseOutline parses input, failing the test if the parser does not finish.
func parseOutline(t *testing.T, input string) (string, []string) {
	t.Helper()
	p := NewParser(lexer.NewLexer(input))
	done := make(chan *ast.Program, 1)
	go func() { done <- p.ParseProgram() }()
	select {
	case prog := <-done:
		var stmts []string
		for _, s := range prog.Body {
			stmts = append(stmts, stmtOutline(s))
		}
		return strings.Join(stmts, " "), p.Errors()
	case <-time.After(5 * time.Second):
		t.Fatalf("parsing %q did not terminate", input)
		return "", nil
	}
}

// A 'case' without a pattern is a syntax error. The clause is dropped, together
// with its body, and what surrounds it is parsed as usual.
func TestCaseWithoutPattern(t *testing.T) {
	const newline = "expected pattern after 'case', got newline"
	const semicolon = "expected pattern after 'case', got ';'"
	const dedent = "expected pattern after 'case', got dedent"
	tests := []struct {
		name  string
		input string
		want  string
		errs  []string
	}{
		{"before a clause", "match v:\n    case\n    case Int:\n        1\n2\n", "match[Int{1}] 2", []string{newline}},
		{"comment only", "match v:\n    case # none\n    case Int: 1\n2\n", "match[Int{1}] 2", []string{newline}},
		{"with an indented body", "match v:\n    case\n        8\n        9\n    case Int: 1\n2\n", "match[Int{1}] 2", []string{newline}},
		{"last clause", "match v:\n    case Int: 1\n    case\n2\n", "match[Int{1}] 2", []string{newline}},
		{"only clause", "match v:\n    case\n        8\n2\n", "match[] 2", []string{newline}},
		{"end of file", "match v:\n    case Int: 1\n    case", "match[Int{1}]", []string{dedent}},
		{"end of file after newline", "match v:\n    case\n", "match[]", []string{dedent}},
		{"semicolon", "match v:\n    case; 8\n    case Int: 1\n2\n", "match[Int{1}] 2", []string{semicolon}},
		{"explicit indentation", "match v: +; case; case Int: 1;;\n2\n", "match[Int{1}] 2", []string{semicolon}},
		{"explicit block body", "match v: +;\ncase +;\n8\n-;\ncase Int: 1\n-;\n2\n", "match[Int{1}] 2", []string{newline}},
		{"nested match", "match v:\n    case Int:\n        match w:\n            case\n            case Int: 1\n    case _: 3\n2\n", "match[Int{match[Int{1}]} _{3}] 2", []string{newline}},
		{"several clauses", "match v:\n    case\n    case\n        8\n    case Int: 1\n    case\n2\n", "match[Int{1}] 2", []string{newline, newline, newline}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, errs := parseOutline(t, tt.input)
			if got != tt.want {
				t.Errorf("parsed %q as %s, want %s", tt.input, got, tt.want)
			}
			if len(errs) != len(tt.errs) {
				t.Fatalf("got errors %q, want %q", errs, tt.errs)
			}
			for i, want := range tt.errs {
				if !strings.Contains(errs[i], want) {
					t.Errorf("error %d is %q, want it to contain %q", i, errs[i], want)
				}
			}
		})
	}
}

// Clauses that omit the type name but have a colon or an 'as' binding are
// accepted as before, as is the wildcard.
func TestCaseWithoutTypeNameIsStillAccepted(t *testing.T) {
	tests := []struct{ input, want string }{
		{"match v:\n    case:\n        1\n", "match[{1}]"},
		{"match v:\n    case: 1\n", "match[{1}]"},
		{"match v:\n    case as n: 1\n", "match[{1}]"},
		{"match v:\n    case _: 1\n", "match[_{1}]"},
	}
	for _, tt := range tests {
		got, errs := parseOutline(t, tt.input)
		if got != tt.want || len(errs) != 0 {
			t.Errorf("parsed %q as %s with errors %q, want %s", tt.input, got, errs, tt.want)
		}
	}
}
