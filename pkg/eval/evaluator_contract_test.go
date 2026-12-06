package eval

import (
	"strings"
	"testing"
	"unsafe"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typeid"
	"les/pkg/types"
)

const localPattern = `struct L:
    x: Int
def f():
    struct L:
        x: Int
    L(x: 1)
print f() is L, "\n"
`

func TestEvaluatorContracts(t *testing.T) {
	for _, code := range []string{localPattern, localPattern + `bad: Int = "s"` + "\n"} {
		got, err := runLesCode(code)
		if err != nil || got != "true" {
			t.Fatalf("unchecked: %q, %v", got, err)
		}
	}
	want := "true"
	if typeid.LexicalIdentity {
		want = "false"
	}
	if got, err := runCheckedLesCode(localPattern); err != nil || got != want {
		t.Fatalf("checked: %q, %v", got, err)
	}
	parse := func(s string) *ast.Program {
		p := parser.NewParser(lexer.NewLexer(s))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatal(p.Errors())
		}
		return prog
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	prog := parse(localPattern)
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	ev := NewEvaluator()
	if _, err := ev.EvalCheckedProgram(parse(localPattern), inf); err == nil {
		t.Fatal("wrong AST accepted")
	}
	var out strings.Builder
	ev.SetOutput(&out)
	if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != want {
		t.Fatal(out.String())
	}
	if _, err := ev.EvalProgram(prog); err == nil {
		t.Fatal("stale checked snapshot reused")
	}
	bad := parse(`bad: Int = "s"` + "\n")
	failed := types.NewInferencer()
	failed.EnableTypeEvidence()
	if err := failed.InferProgram(bad); err == nil {
		t.Fatal("expected inference failure")
	}
	if _, err := NewEvaluator().EvalCheckedProgram(bad, failed); err == nil {
		t.Fatal("failed inference accepted")
	}
}

func TestLocalIdentityCompatibility(t *testing.T) {
	cases := []struct{ name, code, want, diagnostic string }{
		{"same-shape assignment", `def f():
    struct L:
        x: Int
    L(x: 1)
def g():
    struct L:
        x: Int
    L(x: 2)
a = f()
a = g()
print a.x, "\n"
`, "2", "declared at"},
		{"union member", `def f(b: Bool):
    if b:
        struct L:
            x: Int
        L(x: 3)
    else:
        struct L:
            x: Int
        L(x: 4)
print f(true).x, "\n"
`, "3", "declared at"},
		{"same-shape argument", `def f():
    struct L:
        x: Int
    L(x: 1)
def g():
    struct L:
        x: Int
    def read(v: L) -> Int:
        v.x
    read(f())
print g(), "\n"
`, "1", "declared at"},
		{"different-shape argument", `def f():
    struct L:
        x: Int
    L(x: 1)
def g():
    struct L:
        y: Int
    def read(v: L) -> Int:
        v.y
    read(f())
print g(), "\n"
`, "", "declared at"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runCheckedLesCode(tc.code)
			if typeid.LexicalIdentity {
				if err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
					t.Fatalf("expected disambiguated type error, got %q, %v", got, err)
				}
			} else if tc.name == "different-shape argument" {
				if err == nil || !strings.Contains(err.Error(), "has no field or method 'y'") {
					t.Fatalf("expected existing runtime limitation, got %q, %v", got, err)
				}
			} else if err != nil || got != tc.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func TestTypeEvidenceSizes(t *testing.T) {
	t.Logf("Thunk=%d Environment=%d Closure=%d", unsafe.Sizeof(Thunk{}), unsafe.Sizeof(Environment{}), unsafe.Sizeof(Closure{}))
}
