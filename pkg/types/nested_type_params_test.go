package types

import (
	"strings"
	"testing"
	"time"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// inferNestedParams checks src. A check that does not end stops the whole test
// run, as it cannot be interrupted.
func inferNestedParams(t *testing.T, src string) (err error) {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v\n%s", p.Errors(), src)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = NewInferencer().InferProgram(prog)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		panic("the check did not end:\n" + src)
	}
	return err
}

// In each program the outer type parameter is T and the inner one "$". It is
// checked with "$" as the same name and as another one: the verdict must be the
// same, and no message may show the names that the checker uses.
func TestNestedTypeParamRejected(t *testing.T) {
	const box = "struct S[T]:\n    v: T\n"
	tests := []struct {
		name, src, want string
	}{
		{"declared return", "def f[T](x: T):\n    def g[$](y: $) -> $: x\n    g(1)\nn: Int = f(\"s\")\n", "return type mismatch in function 'g'"},
		{"inferred return", "def f[T](x: T):\n    def g[$](y: $): x\n    g(1)\nn: Int = f(\"s\")\n", "expected Int, got String"},
		{"annotation", "def f[T](x: T) -> T:\n    def g[$](y: $):\n        z: $ = x\n        z\n    g(1)\n    x\n", "type mismatch for variable 'z'"},
		{"argument", "def f[T](x: T, h: (T) -> Int) -> Int:\n    def g[$](y: $) -> Int: h(y)\n    g(1)\n", "type mismatch in argument 1"},
		{"type argument of a struct", "struct Cell[A]:\n    v: A\ndef f[T](x: T):\n    def g[$](y: $) -> Cell[$]: Cell(x)\n    g(1)\n", "return type mismatch in function 'g'"},
		{"function in a block", "def f[T](x: T):\n    if true:\n        def g[$](y: $) -> $: x\n        g(1)\n    1\n", "return type mismatch in function 'g'"},
		{"method of a generic struct", box + "    def bad[$](y: $) -> $: self.v\n", "return type mismatch in method 'bad'"},
		{"generic init", box + "    def init[$](k: $):\n        self.v = k\n", "cannot assign type"},
		{"operator method", box + "    def +[$](y: $) -> $: self.v\n", "return type mismatch in method '+'"},
		{"index method", box + "    def [][$](y: $) -> $: self.v\n", "return type mismatch in method '[]'"},
		{"method of a local struct", "def f[T](x: T):\n    struct L[$]:\n        v: $\n        def get() -> $: x\n    L(1).get()\n", "return type mismatch in method 'get'"},
		{"method of a local interface", "def f[T](i: T):\n    interface I:\n        m[$](x: $): $\n    struct P:\n        a: Int\n        def m[$](x: $) -> $: i\n    v: I = P(1)\n", "return type mismatch in method 'm'"},
		{"lambda", "def f[T](x: T):\n    def g[$](y: $):\n        h = |z: $|: x\n        w: $ = h(y)\n    g(1)\n", "mismatch"},
		{"stricter constraint of a method", "interface I:\n    m[V](x: V): Int\n" + box + "    def m[$: Comparable](x: $) -> Int: 1\ni: I = S(1)\n", "expected I, got S"},
		// The method's parameter is not the one of the caller, and not
		// the type of the struct either.
		{"capture by a method", box + "    def pick[U](y: U) -> T: self.v\ndef f[U](s: S[U]) -> Int: s.pick(1)\n", "expected Int, got U"},
		{"capture by a function", "def f[T](x: T):\n    def g[U](y: U) -> T: x\n    (g,)\ndef h[U](z: U) -> Int:\n    (k,) = f(z)\n    k(1)\n", "expected Int, got U"},
		{"capture by an interface method", "interface P[T]:\n    pick[U](y: U): T\ndef f[U](s: P[U]) -> Int: s.pick(1)\n", "expected Int, got U"},
		{"parameter that a callee brings back", "def ap[A, $](h: (A) -> $, x: A) -> $: h(x)\ndef id[B](x: B) -> B: x\ndef f[T](x: T) -> Int:\n    def g[W](y: W) -> Int: ap(id, x)\n    g(1)\nn: Int = f(\"s\")\n", "return type mismatch in function 'g'"},
		{"sibling of a bare interface's constraint", "interface Conv[A]:\n    conv(a: A): String\nstruct P:\n    def conv(a: String) -> String: a\nstruct S[T]:\n    v: T\n    def write[A, C: Conv](x: A, c: C) -> String: c.conv(x)\nS(1).write(3, P())\n", "does not satisfy constraint Conv"},
		{"built-in constraint of an inner parameter", "struct E:\n    a: Int\nstruct S[T]:\n    v: T\n    def less[$: Comparable](a: $, b: $) -> Bool: a < b\nS(1).less(E(1), E(2))\n", "does not satisfy constraint Comparable"},
		{"built-in constraint takes its default", "struct Age:\n    v: Int\n    def <(o: Int) -> Bool: self.v < o\n    def ==(o: Int) -> Bool: self.v == o\nstruct S[T]:\n    v: T\n    def m[$: Comparable](a: $) -> $: a\nprint S(1).m(Age(2)).v\n", "does not satisfy constraint Comparable"},
		{"constraint that names its own interface", "interface J:\n    m[B: J](a: B): String\nstruct P:\n    def m[T: J](a: T) -> String: \"s\"\nstruct S[T]:\n    f: T\n    def +[$: J](a: $) -> String: \"s\"\nprint S(P()) + P()\n", "expected J, got P"},
		{"method against an interface that names itself", "interface I:\n    m(a: Int): String\ninterface J:\n    m[B: J](a: B): String\nstruct S[T]:\n    f: T\n    def m[$: J](a: $) -> String: \"s\"\ni: I = S(1)\n", "expected I, got S"},
	}
	for _, tt := range tests {
		for _, name := range []string{"T", "U"} {
			err := inferNestedParams(t, strings.ReplaceAll(tt.src, "$", name))
			switch {
			case err == nil:
				t.Errorf("%s with %s: accepted", tt.name, name)
			case !strings.Contains(err.Error(), tt.want):
				t.Errorf("%s with %s: got %v, want %q", tt.name, name, err, tt.want)
			case strings.Contains(err.Error(), "@"):
				t.Errorf("%s with %s: internal name shown: %v", tt.name, name, err)
			}
		}
	}
}

func TestNestedTypeParamAccepted(t *testing.T) {
	tests := []struct {
		name, src string
	}{
		{"capture of the struct's type argument", "struct S[T]:\n    t: T\n    def pick[U](y: U) -> T: self.t\ndef f[U](s: S[U], y: U) -> U: s.pick(1)\nn: String = f(S(\"s\"), \"q\")\n"},
		{"both parameters in a union", "def two[A](xs: (A, ...)) -> Int: 2\ndef f[T](x: T) -> Int:\n    def g[U](y: U) -> Int: two((x, y))\n    g(\"s\")\n"},
		{"parameter as a member of a union", "def maybe[T](x: T) -> T | Nil: x\n"},
		{"generic minus beside a unary one", "struct S:\n    a: Int\n    def -[U](y: U) -> U: y\n    def -() -> Int: 0\nn: String = S(1).-(\"s\")\n"},
		{"member of a union with the parameter", "def f[T](x: T):\n    def find[D, A](d: {String: D}, y: A) -> D | A: d.Get(\"z\", y)\n    find({\"k\": 1}, x)\n"},
		{"callee parameter named like the outer one", "def ap[A, T](h: (A) -> T, x: A) -> T: h(x)\ndef id[B](x: B) -> B: x\ndef f[T](x: T) -> T:\n    def g[W](y: W) -> T: ap(id, x)\n    g(1)\ns: String = f(\"s\")\n"},
		{"parameter of the enclosing function from a callee", "def ap[U, T](h: (U) -> T, x: U) -> T: h(x)\ndef id[A](x: A) -> A: x\ndef f[T](x: T) -> Int:\n    def g[V](v: V) -> V:\n        def k[W](w: W) -> V: ap(id, v)\n        k(v)\n    g(1)\n"},
		{"constraint names itself and does end", "interface F[T]:\n    M(x: F[T]): T\nstruct Q:\n    def M(x: F[Int]) -> Int: 1\ndef f[U](x: U):\n    def g[U: F, T](a: U, b: T) -> Int: 1\n    print g(Q(), 2)\n"},
	}
	for _, tt := range tests {
		if err := inferNestedParams(t, tt.src); err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

// A method can have a constraint that the interface's method does not have, if
// the parameters of the two are written with the same name.
func TestNestedTypeParamSameNameOtherConstraint(t *testing.T) {
	const src = `interface I9[T]:
    m[V](y: V): T
struct S[T]:
    v: T
    def m[V: $](x: V) -> T: self.v
i: I9[String] = S("s")
print i.m(1), "\n"
`
	for _, constraint := range []string{"Comparable", "Int"} {
		if err := inferNestedParams(t, strings.ReplaceAll(src, "$", constraint)); err != nil {
			t.Errorf("%s: %v", constraint, err)
		}
	}
}

// The parameters of an interface's method can be bounded by one another, and
// one parameter of the method that stands for it then takes both.
func TestNestedTypeParamBoundedByAnother(t *testing.T) {
	const src = `interface Pick[R]:
    Pick[A, $: A](b: (A, ...), x: $): A
struct S[Q]:
    F: Q
    def Pick[A](b: (A, ...), x: A) -> A: x
m: Pick[String] = S("s")
r: Int = m.Pick((1, 2), 2)
print r, r is Int, "\n"
`
	for _, name := range []string{"T", "Q"} {
		if err := inferNestedParams(t, strings.ReplaceAll(src, "$", name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The method is compared with the constraint's interface as it is for the
// parameter, which is what the interface's own parameter stands for.
func TestNestedTypeParamConstrainedBySelf(t *testing.T) {
	const src = `interface I:
    m[V: Comparable](x: V, y: V): Bool
struct S[Q]:
    q: Q
    def m[U: Comparable[U]](x: U, y: U) -> Bool: x < y
i: I = S(1)
print i.m(1, 2), "\n"
`
	if err := inferNestedParams(t, src); err != nil {
		t.Error(err)
	}
}

// F names ever larger instances of itself, so the parameter of a method that is
// compared with one constrained by F is not replaced by a fresh copy.
func TestNestedTypeParamEndlessConstraint(t *testing.T) {
	const src = `interface F[T]:
    next(): F[(T, Int)]
interface H:
    m[T: F](x: T): Int
struct S[A]:
    a: A
    def m[U](x: U) -> Int: 1
i: H = S(1)
print "ok\n"
`
	if err := inferNestedParams(t, src); err != nil {
		t.Error(err)
	}
}

// Instances of generic interfaces are cached by the names of their arguments, so
// the constraints are part of the names of fresh parameters: the method does not
// fit A2 although it was compared with A1, whose parameter is constrained
// otherwise.
func TestNestedTypeParamFreshNamesByConstraint(t *testing.T) {
	const src = `interface G[A]:
    Get(): A
interface A1:
    m[V: Int](g: G[V]): Int
interface A2:
    m[V: String](g: G[V]): Int
struct S[Q]:
    q: Q
    def m[U: Int](g: G[U]) -> Int: 1
a: A1 = S(1)
b: A2 = S(1)
`
	p := parser.NewParser(lexer.NewLexer(src))
	inf := NewInferencer()
	inf.UseLegacyEvaluation()
	err := inf.InferProgram(p.ParseProgram())
	if err == nil || !strings.Contains(err.Error(), "type mismatch for variable 'b'") {
		t.Errorf("got %v", err)
	}
}

// F without arguments takes the parameter of S.m, so S.m is not instantiated
// for the argument: an instance would name F[F[T]], F[F[F[T]]] and so on.
func TestNestedTypeParamSharedList(t *testing.T) {
	const src = `def dyn(x): x
interface F[T]:
    M(x: Int): F[F[T]]
struct Q:
    n: Int = 0
    def M(x: Int) -> Q: self
struct S[A]:
    v: A
    def m[T: F](a: T) -> Int: 1
def ap[X](h: (X) -> Int, x: X) -> Int: h(x)
def f[B](b: B):
    def g[C: F](c: C):
        print ap(S(1).m, c), "\n"
    g(dyn(Q()))
f(1)
`
	err := inferNestedParams(t, src)
	if err == nil || !strings.Contains(err.Error(), "type mismatch in argument 1") {
		t.Errorf("got %v", err)
	}
}

// The constraint of an instance is checked also where only the result type of the
// function says what its parameter is.
func TestNestedTypeParamBoundByResult(t *testing.T) {
	const src = `def dyn(x): x
def f[A](a: A):
    def g[T: String]() -> T: dyn("s")
    h: () -> Int = g
    n: Int = h()
    print n, " ", n is Int, "\n"
f(1)
`
	err := inferNestedParams(t, src)
	if err == nil || !strings.Contains(err.Error(), "type mismatch for variable 'h'") {
		t.Errorf("got %v", err)
	}
}

// Positions are shown only where one name stands for two parameters.
func TestNestedTypeParamMessages(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"two of one name", "def f[T](x: T):\n    def g[T](y: T) -> T: x\n    g(1)\n", "expected T (declared at 2:11), got T (declared at 1:7)"},
		{"default of an inner parameter", "def f[T](x: T):\n    def g[T: Int = String]() -> Int: 1\n    g()\n", "default type String does not satisfy constraint Int for type parameter T at"},
		{"argument of an inner parameter", "def f[T](x: T):\n    def g[T: Int](y: T) -> T: y\n    g(\"s\")\n", "type String does not satisfy constraint Int for type parameter T at"},
		{"names outside identifiers of letters", "struct 箱[型]:\n    v: 型\n    def 変[型](y: 型) -> 型: self.v\n", "expected 型 (declared at 3:11), got 型 (declared at 1:10)"},
		{"constraint of an operator", "struct S[T]:\n    v: T\n    def +[T: Int](y: T) -> T: y\nprint S(1) + 2.5\n", "expected Int, got Float"},
		{"constraint of init", "struct S[T]:\n    v: T\n    def init[U: Int](v: T, k: U):\n        self.v = v\ns = S(\"a\", \"b\")\n", "expected Int, got String"},
		{"operand of an outer parameter", "struct B[A]:\n    a: A\n    def +(o: A) -> A: o\ndef f[T](p: T):\n    def g[T: Int](s: B[T]) -> T: s + \"x\"\n    1\n", "expected T, got String"},
		{"generic function value given another name", "def ap[A](h: (A | Int) -> String, x: A) -> Int: 1\ndef id[T](z: T) -> T: z\ndef f[T](x: T) -> Int:\n    def g[T](y: T) -> Int: ap(id, y)\n    1\n", "got (T (declared at 2:8)) -> T (declared at 2:8)"},
	}
	for _, tt := range tests {
		err := inferNestedParams(t, tt.src)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %v, want %q", tt.name, err, tt.want)
		}
	}
}
