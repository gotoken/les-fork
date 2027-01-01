package types

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func inferNestedParams(t *testing.T, src string) error {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v\n%s", p.Errors(), src)
	}
	return NewInferencer().InferProgram(prog)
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
		{"recursion through the inner function", "def f[T](x: T, n: Int) -> Int:\n    def g[T](y: T) -> Int: f((x, y), n - 1)\n    if n == 0: return 0\n    g(\"s\")\n"},
		{"parameter as a member of a union", "def maybe[T](x: T) -> T | Nil: x\n"},
		{"generic minus beside a unary one", "struct S:\n    a: Int\n    def -[U](y: U) -> U: y\n    def -() -> Int: 0\nn: String = S(1).-(\"s\")\n"},
		{"member of a union with the parameter", "def f[T](x: T):\n    def find[D, A](d: {String: D}, y: A) -> D | A: d.Get(\"z\", y)\n    find({\"k\": 1}, x)\n"},
		{"callee parameter named like the outer one", "def ap[A, T](h: (A) -> T, x: A) -> T: h(x)\ndef id[B](x: B) -> B: x\ndef f[T](x: T) -> T:\n    def g[W](y: W) -> T: ap(id, x)\n    g(1)\ns: String = f(\"s\")\n"},
		{"parameter of the enclosing function from a callee", "def ap[U, T](h: (U) -> T, x: U) -> T: h(x)\ndef id[A](x: A) -> A: x\ndef f[T](x: T) -> Int:\n    def g[V](v: V) -> V:\n        def k[W](w: W) -> V: ap(id, v)\n        k(v)\n    g(1)\n"},
	}
	for _, tt := range tests {
		if err := inferNestedParams(t, tt.src); err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

// Positions are shown only where one name stands for two parameters.
func TestNestedTypeParamMessages(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"two of one name", "def f[T](x: T):\n    def g[T](y: T) -> T: x\n    g(1)\n", "expected T (declared at 2:11), got T (declared at 1:7)"},
		{"one name", "def f[T](x: T):\n    def g[U](y: U) -> U: x\n    g(1)\n", "expected U, got T at"},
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
