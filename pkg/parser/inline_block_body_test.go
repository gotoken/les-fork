package parser

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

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

// requirePrintCall checks that s is a call to print.
func requirePrintCall(t *testing.T, s ast.Stmt) {
	t.Helper()
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		t.Fatalf("statement has type %T, want *ast.ExprStmt", s)
	}
	call, ok := es.Value.(*ast.CallExpr)
	if !ok {
		t.Fatalf("expression has type %T, want *ast.CallExpr", es.Value)
	}
	if id, ok := call.Callee.(*ast.Identifier); !ok || id.Name != "print" {
		t.Fatalf("callee is %#v, want identifier print", call.Callee)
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
			if len(stmts) == 0 {
				t.Fatalf("no statements were parsed")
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
				requirePrintCall(t, s)
			}
			for _, s := range ifs.ElseBody {
				requirePrintCall(t, s)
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

func TestInlineDoBodyStaysInsideBlock(t *testing.T) {
	for _, tc := range []struct {
		name, src string
	}{
		{"same-line", "def g(&b): 1\ng() do: print \"B\", \"\\n\"\n"},
		{"indented", "def g(&b): 1\ng() do:\n    print \"B\", \"\\n\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog := parseInlineBodyProgram(t, tc.src)
			if len(prog.Body) != 2 {
				t.Fatalf("got %d top-level statements, want function and call: %#v", len(prog.Body), prog.Body)
			}
			callStmt, ok := prog.Body[1].(*ast.ExprStmt)
			if !ok {
				t.Fatalf("second statement has type %T, want *ast.ExprStmt", prog.Body[1])
			}
			call, ok := callStmt.Value.(*ast.CallExpr)
			if !ok {
				t.Fatalf("expression has type %T, want *ast.CallExpr", callStmt.Value)
			}
			if call.Block == nil || len(call.Block.Body) != 1 {
				t.Fatalf("call block=%#v, want one statement", call.Block)
			}
			requirePrintCall(t, call.Block.Body[0])
		})
	}
}

// An else on a following line belongs to the enclosing if when the if before it
// is itself a same-line body, as it does when that inner if is written on its
// own indented line.
func TestInlineNestedIfElseBinding(t *testing.T) {
	for _, tc := range []struct {
		name, src            string
		outerElse, innerElse int
		wantTop              int
	}{
		{"inline-nested", "if c: if d: print \"a\"\nelse: print \"b\"\n", 1, 0, 1},
		{"indented-nested", "if c:\n    if d: print \"a\"\nelse: print \"b\"\n", 1, 0, 1},
		{"indented-nested-inner-else", "if c:\n    if d: print \"a\"\n    else: print \"in\"\nelse: print \"b\"\n", 1, 1, 1},
		{"inline-nested-after", "if c: if d: print \"a\"\nelse: print \"b\"\nprint \"after\"\n", 1, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog := parseInlineBodyProgram(t, tc.src)
			if len(prog.Body) == 0 {
				t.Fatalf("no statements were parsed")
			}
			if len(prog.Body) != tc.wantTop {
				t.Fatalf("got %d top-level statements, want %d", len(prog.Body), tc.wantTop)
			}
			outer, ok := prog.Body[0].(*ast.IfStmt)
			if !ok {
				t.Fatalf("first statement has type %T, want *ast.IfStmt", prog.Body[0])
			}
			if len(outer.ThenBody) != 1 {
				t.Fatalf("outer then body has %d statements, want 1", len(outer.ThenBody))
			}
			inner, ok := outer.ThenBody[0].(*ast.IfStmt)
			if !ok {
				t.Fatalf("outer then body holds %T, want *ast.IfStmt", outer.ThenBody[0])
			}
			if len(outer.ElseBody) != tc.outerElse || len(inner.ElseBody) != tc.innerElse {
				t.Fatalf("outer else=%d inner else=%d, want %d and %d", len(outer.ElseBody), len(inner.ElseBody), tc.outerElse, tc.innerElse)
			}
		})
	}
}

// An else with no if to bind to is an error in the same-line form, exactly as
// in the indented form.
func TestInlineDanglingElse(t *testing.T) {
	for _, src := range []string{
		"for c: if d: print \"a\"\nelse: print \"b\"\n",
		"for c:\n    if d: print \"a\"\nelse: print \"b\"\n",
	} {
		p := NewParser(lexer.NewLexer(src))
		p.ParseProgram()
		if len(p.Errors()) == 0 {
			t.Errorf("no diagnostic for dangling else in %q", src)
		}
	}
}

// Malformed same-line bodies are reported once, parsing stops, and the next
// well-formed clause or statement is still parsed. Each case runs in a child
// process with a deadline so that a parser that does not stop is detected.
func TestInlineBodyDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		wantErr   string
		wantCases int // for match sources: clauses kept; -1 if not a match
	}{
		{"case-second-statement", "match 1:\n    case Int: print \"A\"; print \"B\"\n    case _: print \"N\"\nprint \"C\"\n", "in match body", 2},
		{"case-semicolon-paren", "match 1:\n    case Int: print \"A\"; )\n    case _: print \"N\"\nprint \"C\"\n", "in match body", 2},
		{"case-extra-line-at-case-depth", "match 1:\n    case Int: print \"A\"\n    print \"X\"\n    case _: print \"N\"\nprint \"C\"\n", "in match body", 2},
		{"case-extra-deeper-line", "match 1:\n    case Int: print \"A\"\n        print \"X\"\n    case _: print \"N\"\nprint \"C\"\n", "in match body", 2},
		{"case-bad-body", "match 1:\n    case Int: )\n    case _: print \"N\"\nprint \"C\"\n", "unexpected token ')'", 2},
		{"if-bad-body", "if c: )\nprint \"C\"\n", "unexpected token ')'", -1},
		{"if-else-after-inline-if-body", "if c: else: print \"x\"\nprint \"C\"\n", "unexpected token 'else'", -1},
		{"for-bad-body", "for c: )\nprint \"C\"\n", "unexpected token ')'", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runInlineBodySubprocess(t) {
				return
			}
			p := NewParser(lexer.NewLexer(tc.src))
			prog := p.ParseProgram()
			errs := p.Errors()
			if len(errs) != 1 || !strings.Contains(errs[0], tc.wantErr) {
				t.Fatalf("want one diagnostic containing %q, got %v", tc.wantErr, errs)
			}
			// The statement after the construct is still parsed.
			last, ok := prog.Body[len(prog.Body)-1].(*ast.ExprStmt)
			if !ok {
				t.Fatalf("last statement has type %T, want the print after the construct", prog.Body[len(prog.Body)-1])
			}
			requirePrintCall(t, last)
			if tc.wantCases >= 0 {
				m, ok := prog.Body[0].(*ast.ExprStmt).Value.(*ast.MatchExpr)
				if !ok {
					t.Fatalf("first statement is not a match")
				}
				if len(m.Cases) != tc.wantCases {
					t.Fatalf("match kept %d cases, want %d", len(m.Cases), tc.wantCases)
				}
			}
		})
	}
}

// Valid forms around the diagnostics above must stay valid.
func TestInlineBodyValidNeighbours(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"case-trailing-semicolon", "match 1:\n    case Int: print \"A\";\n    case _: print \"N\"\nprint \"C\"\n"},
		{"case-explicit-indent", "match 1:\n    case Int:\n        print \"A\"\n        print \"B\"\n    case _: print \"N\"\nprint \"C\"\n"},
		{"case-dedent", "def f(x: Int | String) -> String:\n    match x:\n        case Int: \"i\"\n        case String: \"s\"\nprint f(1)\n"},
		{"case-eof", "match 1:\n    case Int: print \"A\""},
		{"error-else-in-inline-if-body", "def g() -> Int | Error:\n    1\nif true: x = g() else: 0\nprint \"C\"\n"},
		{"error-else-handler-in-case", "def g() -> Int | Error:\n    1\nmatch 1:\n    case Int: g() else |e|: 0\nprint \"C\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { parseInlineBodyProgram(t, tc.src) })
	}
}

func runInlineBodySubprocess(t *testing.T) bool {
	t.Helper()
	const childEnv = "LES_TEST_INLINE_BODY_PARSER_CHILD"
	if os.Getenv(childEnv) == t.Name() {
		return false
	}
	const deadline = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	parts := strings.Split(t.Name(), "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", strings.Join(parts, "/"), "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("parser did not terminate within %s:\n%s", deadline, out)
	}
	if err != nil {
		t.Fatalf("parser subprocess failed: %v\n%s", err, out)
	}
	passPrefix := "--- PASS: " + t.Name() + " ("
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), passPrefix) {
			return true
		}
	}
	t.Fatalf("parser subprocess did not report PASS for %s:\n%s", t.Name(), out)
	return true
}

// A same-line def between two ifs does not hide the same-line context: the else
// on the next line still belongs to the outer if, in both spellings.
func TestInlineElseBindingThroughDef(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"inline-def", "if c: def f(): if d: print \"a\"\nelse: print \"b\"\n"},
		{"indented-outer", "if c:\n    def f(): if d: print \"a\"\nelse: print \"b\"\n"},
		{"indented-def", "if c:\n    def f():\n        if d: print \"a\"\nelse: print \"b\"\n"},
		{"inline-def-in-case", "match x:\n    case Int: def f(): if d: print \"a\"\nprint \"b\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog := parseInlineBodyProgram(t, tc.src)
			if tc.name == "inline-def-in-case" {
				return
			}
			outer, ok := prog.Body[0].(*ast.IfStmt)
			if !ok || len(outer.ThenBody) != 1 {
				t.Fatalf("unexpected outer statement: %#v", prog.Body[0])
			}
			def, ok := outer.ThenBody[0].(*ast.FuncDef)
			if !ok || len(def.Body) != 1 {
				t.Fatalf("outer then body holds %#v, want one def with one statement", outer.ThenBody[0])
			}
			inner, ok := def.Body[0].(*ast.IfStmt)
			if !ok {
				t.Fatalf("def body holds %T, want *ast.IfStmt", def.Body[0])
			}
			if len(outer.ElseBody) != 1 || len(inner.ElseBody) != 0 {
				t.Fatalf("outer else=%d inner else=%d, want 1 and 0", len(outer.ElseBody), len(inner.ElseBody))
			}
		})
	}
}

// Outside a same-line body, a def keeps taking the else of the if inside it.
func TestInlineDefKeepsElseOfItsOwnIf(t *testing.T) {
	prog := parseInlineBodyProgram(t, "def f(): if c: print \"a\"\nelse: print \"b\"\n")
	def, ok := prog.Body[0].(*ast.FuncDef)
	if !ok || len(def.Body) != 1 {
		t.Fatalf("unexpected first statement: %#v", prog.Body[0])
	}
	if inner, ok := def.Body[0].(*ast.IfStmt); !ok || len(inner.ElseBody) != 1 {
		t.Fatalf("def body holds %#v, want an if with an else", def.Body[0])
	}
}

// After a stray statement in a one-line match, parsing resumes at the next
// case that follows a ';' at the same depth, and not at a case nested deeper.
func TestInlineOneLineMatchRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		wantErrs  int
		wantCases int
	}{
		{"valid", "match 1: +; case Int: print \"1\"; case _: print \"2\";; print \"ok\"\n", 0, 2},
		{"stray-statement", "match 1: +; case Int: print \"1\"; bad; case _: print \"2\";; print \"ok\"\n", 1, 2},
		{"stray-paren", "match 1: +; case Int: print \"1\"; ); case _: print \"2\";; print \"ok\"\n", 1, 2},
		{"stray-then-more-cases", "match 1: +; case Int: print \"1\"; bad; case String: print \"2\"; case _: print \"3\";; print \"ok\"\n", 1, 3},
		{"nested-block-skipped", "match 1: +; case Int: print \"1\"; bad; +; case Float: print \"3\"; -; case _: print \"2\";; print \"ok\"\n", 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runInlineBodySubprocess(t) {
				return
			}
			p := NewParser(lexer.NewLexer(tc.src))
			prog := p.ParseProgram()
			if len(p.Errors()) != tc.wantErrs {
				t.Fatalf("got %d diagnostics %v, want %d", len(p.Errors()), p.Errors(), tc.wantErrs)
			}
			if len(prog.Body) == 0 {
				t.Fatalf("no statements were parsed")
			}
			m, ok := prog.Body[0].(*ast.ExprStmt).Value.(*ast.MatchExpr)
			if !ok {
				t.Fatalf("first statement is not a match")
			}
			if len(m.Cases) != tc.wantCases {
				t.Fatalf("match kept %d cases, want %d", len(m.Cases), tc.wantCases)
			}
			last, ok := prog.Body[len(prog.Body)-1].(*ast.ExprStmt)
			if !ok {
				t.Fatalf("last statement has type %T, want the print after the match", prog.Body[len(prog.Body)-1])
			}
			requirePrintCall(t, last)
		})
	}
}
