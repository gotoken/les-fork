package eval

import (
	"bytes"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func TestSameNamedInterfacesAsTypeArguments(t *testing.T) {
	const box = "struct Box[T]:\n    v: T\n"
	tests := []struct{ name, src, want string }{
		{"builtin generic", `interface I:
    A(): Int
def h(d: Indexable[Int, I]): Int: 1
def k():
    interface I:
        B(): Int
    def h2(d: Indexable[Int, I]): Int:
        d[0].B()
    1
print k()
`, "1"},
		{"user generic", box + `def f():
    interface I:
        A(): Int
    struct S:
        def A() -> Int: 1
    x: Box[I] = Box[I](S())
    x.v.A()
def g():
    interface I:
        B(): Int
    struct S:
        def B() -> Int: 2
    x: Box[I] = Box[I](S())
    x.v.B()
print f(), g()
`, "12"},
		{"local generic interface", box + `def f():
    interface J[T]:
        A(): T
    struct S:
        def A() -> Int: 1
    x: Box[J[Int]] = Box[J[Int]](S())
    x.v.A()
def g():
    interface J[T]:
        B(): T
    struct S:
        def B() -> Int: 2
    x: Box[J[Int]] = Box[J[Int]](S())
    x.v.B()
print f(), g()
`, "12"},
		{"missing method", box + `struct S:
    def A() -> Int: 1
def f():
    interface I:
        A(): Int
    Box[I](S()).v.A()
def g():
    interface I:
        B(): Int
    Box[I](S())
    1
print f(), g()
`, "error: 12: type mismatch in argument 1 of struct 'Box' constructor: expected I, got S at col 13"},
		// The instance used here is the one made by type inference.
		{"local interface at run time", box + `def f():
    interface K:
        B(): Int
    struct S:
        def B() -> Int: 1
    struct W:
        def C() -> Int: 0
    x: Box[Indexable[Int, K]] = Box[Indexable[Int, K]]((S(), S()))
    print Box((S(), S())) is Box[Indexable[Int, K]], Box((W(), W())) is Box[Indexable[Int, K]]
f()
`, "truefalse"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := parser.NewParser(lexer.NewLexer(tt.src))
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatal(p.Errors())
			}
			var out bytes.Buffer
			got := ""
			inf := types.NewInferencer()
			inf.EnableTypeEvidence()
			if err := inf.InferProgram(prog); err != nil {
				got = "error: " + err.Error()
			} else {
				ev := NewEvaluator()
				ev.SetOutput(&out)
				if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
					t.Fatal(err)
				}
				got = out.String()
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
