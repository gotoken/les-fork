package parser

import (
	"context"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"les/pkg/ast"
	"les/pkg/lexer"
)

func TestInterfaceOperatorSignaturesAndFollowingDeclaration(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		wantDecls    int
	}{
		{"eof", "interface Numeric:\n    +(other: Numeric): Numeric\n    [](index: Int): Int\n    value(): Int", 1},
		{"dedent", "interface Numeric:\n    +(other: Numeric): Numeric\n    [](index: Int): Int\n    value(): Int\nx = 1\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser(lexer.NewLexer(tc.source))
			prog := p.ParseProgram()
			if len(p.Errors()) != 0 || len(prog.Body) != tc.wantDecls {
				t.Fatalf("errors=%v declarations=%d, want %d declarations and no errors", p.Errors(), len(prog.Body), tc.wantDecls)
			}
			node, ok := prog.Body[0].(*ast.InterfaceDef)
			if !ok {
				t.Fatalf("first declaration has type %T", prog.Body[0])
			}
			var names []string
			for _, m := range node.Methods {
				names = append(names, m.Name)
			}
			if !reflect.DeepEqual(names, []string{"+", "[]", "value"}) {
				t.Fatalf("method names=%v", names)
			}
			if tc.wantDecls == 2 {
				if d, ok := prog.Body[1].(*ast.VarDecl); !ok || d.Name != "x" {
					t.Fatalf("unexpected following declaration: %#v", prog.Body[1])
				}
			}
		})
	}
}

func TestMalformedInterfaceOperatorRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantError string
		wantMethod, wantDecl  bool
	}{
		{"plus-following-method", "    +\n    foo(): Int\n", "expected '('", true, false},
		{"plus-eof", "    +", "expected '('", false, false},
		{"bracket-following-method", "    [x\n    foo(): Int\n", "expected ']' in interface operator method name, got identifier 'x'", false, false},
		{"bracket-only-following-method", "    [\n    foo(): Int\n", "expected ']' in interface operator method name, got identifier 'foo'", false, false},
		{"bracket-eof", "    [", "expected ']' in interface operator method name, got dedent", false, false},
		{"minus-colon", "    -: Int\n", "expected '('", false, false},
		{"index-missing-paren", "    []\n    foo(): Int\n", "expected '('", true, false},
		{"balanced-invalid-index", "    [x]\n    foo(): Int\n", "expected ']' in interface operator method name, got identifier 'x'", true, false},
		// Include a regexp metacharacter to exercise literal subprocess selection.
		{"semi+colon", "    + ; foo(): Int\n", "expected '('", true, false},
		{"dedent", "    +\nx = 1\n", "expected '('", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runInterfaceRecoverySubprocess(t) {
				return
			}
			p := NewParser(lexer.NewLexer("interface Foo:\n" + tc.body))
			prog := p.ParseProgram()
			if errs := p.Errors(); len(errs) != 1 || !strings.Contains(errs[0], tc.wantError) {
				t.Fatalf("expected one diagnostic containing %q, got %v", tc.wantError, errs)
			}
			wantDecls := 1
			if tc.wantDecl {
				wantDecls++
			}
			if len(prog.Body) != wantDecls {
				t.Fatalf("expected %d declarations, got %d", wantDecls, len(prog.Body))
			}
			node, ok := prog.Body[0].(*ast.InterfaceDef)
			if !ok || node.Name != "Foo" {
				t.Fatalf("unexpected first declaration: %#v", prog.Body[0])
			}
			if tc.wantMethod {
				if len(node.Methods) != 1 || node.Methods[0].Name != "foo" || node.Methods[0].ReturnType != "Int" {
					t.Fatalf("expected recovered foo(): Int, got %+v", node.Methods)
				}
			} else if len(node.Methods) != 0 {
				t.Fatalf("unexpected methods: %+v", node.Methods)
			}
			if tc.wantDecl {
				if d, ok := prog.Body[1].(*ast.VarDecl); !ok || d.Name != "x" {
					t.Fatalf("unexpected following declaration: %#v", prog.Body[1])
				}
			}
		})
	}
}

// Run each malformed-input case in its own process so a stuck parser can
// be killed without leaving a runaway goroutine in the test process.
// The child runs the assertions directly; the parent enforces the deadline.
func runInterfaceRecoverySubprocess(t *testing.T) bool {
	t.Helper()
	const childEnv = "LES_TEST_INTERFACE_RECOVERY_CHILD"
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
	pattern := strings.Join(parts, "/")
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", pattern, "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("parser did not terminate within %s:\n%s", deadline, out)
	}
	if err != nil {
		t.Fatalf("parser subprocess failed: %v\n%s", err, out)
	}
	// A successful exit alone does not prove that -test.run matched the case.
	passPrefix := "--- PASS: " + t.Name() + " ("
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), passPrefix) {
			return true
		}
	}
	t.Fatalf("parser subprocess did not report PASS for %s:\n%s", t.Name(), out)
	return true
}
