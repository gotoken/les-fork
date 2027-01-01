package eval

import (
	"bytes"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// runNested checks and runs src the way the command line does.
func runNested(t *testing.T, src string) (out string, typeErr, runErr error) {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v\n%s", p.Errors(), src)
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		return "", err, nil
	}
	var buf bytes.Buffer
	ev := NewEvaluator()
	ev.SetOutput(&buf)
	_, runErr = ev.EvalCheckedProgram(prog, inf)
	return buf.String(), nil, runErr
}

// In each program the outer type parameter is T and the inner one "$". It is run
// with "$" as the same name and as another one, which must make no difference.
func TestEvalNestedTypeParamNames(t *testing.T) {
	const (
		box  = "struct S[T]:\n    v: T\n"
		id   = "def id[T](x: T) -> T: x\n"
		impl = "struct P:\n    v: Int\n    def get() -> Int: self.v\n"
	)
	tests := []struct {
		name, src, want string
	}{
		{"sibling of a bare interface, in a method", "interface Conv[$]:\n    conv(a: $): String\nstruct P:\n    def conv(a: Int) -> String: \"ok\"\nstruct Log[T]:\n    tag: T\n    def write[$, C: Conv](x: $, c: C) -> String: c.conv(x)\nprint Log(\"t\").write(3, P())\n", "ok"},
		{"sibling of a bare interface, declared after it", "interface Conv[$]:\n    conv(a: $): String\nstruct P:\n    def conv(a: Int) -> String: \"ok\"\nstruct Log[T]:\n    tag: T\n    def write[C: Conv, $](c: C, x: $) -> String: c.conv(x)\nprint Log(\"t\").write(P(), 3)\n", "ok"},
		{"sibling of a bare interface, in a function", "interface Conv[$]:\n    conv(a: $): String\nstruct P:\n    def conv(a: Int) -> String: \"ok\"\ndef f[T](t: T) -> String:\n    def write[$, C: Conv](x: $, c: C) -> String: c.conv(x)\n    write(3, P())\nprint f(\"t\")\n", "ok"},
		{"sibling of a bare interface, at top level", "interface Conv[$]:\n    conv(a: $): String\nstruct P:\n    def conv(a: Int) -> String: \"ok\"\ndef write[$, C: Conv](x: $, c: C) -> String: c.conv(x)\nprint write(3, P())\n", "ok"},
		{"two siblings of a bare interface", "interface Pair[A, $]:\n    fst(): A\n    snd(): $\nstruct Q:\n    def fst() -> Int: 1\n    def snd() -> String: \"b\"\nstruct S[T]:\n    v: T\n    def g[A, $, V: Pair](a: A, b: $, v: V) -> $: v.snd()\nprint S(1).g(1, \"s\", Q())\n", "b"},
		{"parameters from two scopes, one method embedded", "interface Get2[B]:\n    snd(): B\ninterface Pair[A, B]:\n    Get2[B]\n    fst(): A\nstruct S[A]:\n    a: A\n    def m[B](b: B):\n        x = a\n        struct Q:\n            def fst() -> A: x\n            def snd() -> B: b\n        def g[V: Pair](v: V) -> B: v.snd()\n        g(Q())\nprint S(1).m(\"q\")\n", "q"},
		{"parameter of a sibling through an embedded interface", "interface Get2[$]:\n    snd(): $\ninterface Pair[A, $]:\n    Get2[$]\n    fst(): A\nstruct Q:\n    def fst() -> Int: 1\n    def snd() -> String: \"b\"\nstruct S[T]:\n    v: T\n    def g[A, $, V: Pair](a: A, b: $, v: V) -> $: v.snd()\nprint S(1).g(1, \"s\", Q())\n", "b"},
		{"Comparable beside two struct parameters", "struct S[A, T]:\n    a: A\n    t: T\n    def k[$: Comparable](x: $) -> $: x\nprint S(true, \"c\").k(3)\n", "3"},
		{"Comparable of an operator", "struct S[A, T]:\n    a: A\n    t: T\n    def +[$: Comparable](x: $) -> $: x\nprint S(true, \"c\") + 3\n", "3"},
		{"Comparable with a comparison", "struct S[A, T]:\n    a: A\n    t: T\n    def less[$: Comparable](x: $, y: $) -> Bool: x < y\nprint S(true, \"c\").less(1, 2)\n", "true"},
		{"Equatable of a method", "struct S[T]:\n    t: T\n    def same[$: Equatable](a: $, b: $) -> Bool: a == b\nprint S(\"s\").same(3, 3)\n", "true"},
		{"Equatable of a function", "def f[T](x: T):\n    def same[$: Equatable](a: $, b: $) -> Bool: a == b\n    print same(3, 3)\nf(\"s\")\n", "true"},
		{"Comparable of a generic interface method", "interface I:\n    less[$: Comparable](a: $, b: $): Bool\nstruct S[T]:\n    t: T\n    def less[$: Comparable](a: $, b: $) -> Bool: a < b\ndef use(i: I) -> Bool: i.less(1, 2)\nprint use(S(\"s\"))\n", "true"},
		{"default that names an earlier parameter", "interface Get[A = Int, B = A]:\n    get(x: A): B\nstruct P:\n    def get(x: Int) -> Int: x\ndef f[A](a: A):\n    def g[B, V: Get](b: B, v: V) -> Int: v.get(2)\n    print g(a, P())\nf(\"s\")\n", "2"},
		{"partly defaulted interface split over two declarations", "interface Pr[T, A = Int]:\n    fst(): T\n    snd(): A\nstruct Q:\n    def fst() -> Int: 1\n    def snd() -> String: \"s\"\nstruct S[A, T]:\n    a: A\n    t: T\n    def g[V: Pr, A](v: V, x: A) -> T: v.fst()\nprint S(\"s\", 1).g(Q(), \"s\")\n", "1"},
		{"built-in constraint in a function value passed on", "def mk[$](x: $):\n    def g[U: Comparable](a: U, b: U) -> Bool: a < b\n    return g\ndef ap[A, R](h: (A) -> R, x: A) -> R: h(x)\ndef f[T](x: T):\n    def q[W](w: W):\n        k = ap(mk, true)\n        print k(1, 2)\n    q(1)\nf(\"s\")\n", "true"},
		{"inferred return", "def f[T](x: T) -> T:\n    def g[$](y: $): x\n    g(1)\ns: String = f(\"s\")\nprint s\n", "s"},
		{"function of the enclosing one", "def f[T](x: T) -> T:\n    def g[$](y: $) -> $: y\n    g(1)\n    g(x)\nprint f(\"s\"), f(2) + 1\n", "s3"},
		{"method of a generic struct", box + "    def with[$](y: $) -> S[$]: S(y)\nprint S(1).with(\"w\").v\n", "w"},
		{"operator and index methods", box + "    def +[$](y: $) -> $: y\n    def [][$](y: $) -> $: y\nprint S(1) + \"a\", S(1)[\"b\"], S(\"s\")[2] + 1\n", "ab3"},
		{"comparison methods", box + "    def <[$](y: $) -> Bool: true\n    def ==[$](y: $) -> Bool: false\na = S(\"s\")\nprint a < 1, a <= S(2), a > S(2), a >= S(2), a == 1, a != 1\n", "truetruetruetruefalsetrue"},
		{"unary and binary minus", box + "    def -() -> Int: 0\n    def -[$](y: $) -> $: y\ndef use(h: (Int) -> Int) -> Int: h(3)\na = S(\"s\")\nb = a - 1\nn: Int = b\nprint n, a - \"x\", -a, use(a.-)\n", "1x03"},
		{"method value", box + "    def w[$](x: $) -> $: x\ndef use(h: (String) -> String) -> String: h(\"x\")\nprint use(S(1).w)\n", "x"},
		{"interface method of a generic struct", "interface I:\n    m[T](x: T): T\n" + box + "    def m[$](x: $) -> $: x\ni: I = S(1)\nprint i.m(\"s\")\n", "s"},
		{"interface parameter and method parameter", "interface I[A]:\n    get(): A\n" + impl + "def use[E](x: I[E]) -> E: x.get()\ndef f[T](x: T):\n    def g[$](h: (I[$]) -> $, y: I[$]) -> $: h(y)\n    n: Int = g(use, P(1))\n    print n\nf(\"s\")\n", "1"},
		{"embedded interface declared again", "def f[T](a: T):\n    interface I:\n        m[$](x: $): $\n    interface J:\n        I\n        m[$](x: $): $\n    print 1\nf(1)\n", "1"},
		{"local struct", "def f[T](x: T) -> T:\n    struct L[$]:\n        v: $\n        def get() -> $: self.v\n    L(x).get()\nprint f(\"s\")\n", "s"},
		{"method value of a local struct", "def f[T](x: T):\n    struct L[$]:\n        v: $\n        def pick[A](a: A) -> $: self.v\n        def both[A](a: A) -> (A, $): (a, self.v)\n    s = L(1)\n    print s.pick is ((String) -> Int), s.pick is ((String) -> String), s.both is ((String) -> (String, Int))\nf(\"s\")\n", "truefalsetrue"},
		{"interface methods in blocks of code", "def f[T](x: T):\n    def g[$](y: $):\n        interface I:\n            m(a: $): $\n        struct P:\n            v: Int\n            def m(a: $) -> $: a\n        def use(i: I) -> $: i.m(y)\n        if true:\n            print use(P(1)) is Int\n    g(1)\nf(\"s\")\n", "true"},
		{"lambda", "def f[T](x: T) -> T:\n    def g[$](y: $) -> $:\n        h = |z: $|: z\n        h(y)\n    g(1)\n    g(x)\nprint f(\"s\")\n", "s"},
		{"block argument", "def each[A](x: A, &b: (A) -> Int) -> Int: b(x)\ndef f[T](x: T):\n    def g[$](y: $):\n        n = each((x, y)) do |p|:\n            1\n        print n\n    g(\"a\")\nf(1)\n", "1"},
		{"generic function given to a block", "def each[A](x: A, &b: (A) -> Int) -> Int: b(x)\ndef mk[T](x: T):\n    def id[$](y: $) -> $: y\n    return id\nn = each(mk(1)) do |h|:\n    h(2)\nprint n\n", "2"},
		{"function returned with its parameter", "def mk[T](x: T):\n    def g[$](y: $) -> $: y\n    (g,)\n(k,) = mk(\"s\")\nn: Int = k(3)\nprint n\n", "3"},
		{"generic function value", "def ap[A](h: (A) -> A, x: A) -> A: h(x)\ndef two[E: Int](x: E) -> E: x\ndef str[E: String](x: E) -> E: x\ndef f[T](x: T):\n    def g[$](y: $):\n        print ap(two, 1), ap(str, \"a\")\n    g(1)\nf(\"s\")\n", "1a"},
		{"generic function value for a value parameter", id + "def take(h: (Int) -> Int, n: Int) -> Int: h(n)\ndef f[T](x: T):\n    def g[$](y: $):\n        def loc[T](z: T) -> T: z\n        print take(id, 1), take(loc, 2)\n    g(1)\nf(\"s\")\n", "12"},
		{"generic function value in a variable", id + "def f[T](x: T):\n    def g[$](y: $):\n        h: ($) -> $ = id\n        z = h(y)\n        print z is Int\n    g(1)\nf(\"s\")\n", "true"},
		{"two parameters of a generic function value", "def snd[A, B](a: A, b: B) -> B: b\ndef ap[A, B](h: (A, B) -> B, a: A, b: B) -> B: h(a, b)\ndef f[T](x: T):\n    def g[$](y: $):\n        n: $ = ap(snd, x, y)\n        print n is Int\n    g(1)\nf(\"s\")\n", "true"},
		{"generic init", "struct B[T]:\n    v: Int\n    def init[$](k: $):\n        self.v = 2\nprint B[String](1).v\n", "2"},
		{"constrained method against interfaces", "struct Box[T]:\n    v: T\ninterface I1:\n    m[X: Int](b: Box[X]): X\ninterface I2:\n    m[X: String](b: Box[X]): X\nstruct S1[T]:\n    v: T\n    def m[$: Int](b: Box[$]) -> $: b.v\nstruct S2[T]:\n    v: T\n    def m[$: String](b: Box[$]) -> $: b.v\na: I1 = S1(1)\nc: I2 = S2(1)\nprint a.m(Box(1)), c.m(Box(\"a\"))\n", "1a"},
		{"is on values of both parameters", "def f[T](x: T):\n    def g[$](y: $):\n        print y is $, y is Int, y is String, x is String\n    g(1)\nf(\"s\")\n", "truetruefalsetrue"},
		{"match on both parameters", "def f[T](x: T):\n    def g[$](y: $):\n        a = match y:\n            case $: \"inner\"\n            case _: \"none\"\n        b = match y:\n            case String: \"string\"\n            case _: \"other\"\n        print a, b\n    g(1)\nf(\"s\")\n", "innerother"},
		{"type argument of the inner parameter", "def wrap[E](x: E) -> (E, ...): (x,)\ndef f[T](x: T):\n    def g[$](y: $):\n        b = wrap(y)\n        h = wrap[$]\n        print b is (Int, ...), b is (String, ...), h is ((Int) -> (Int, ...))\n    g(1)\nf(\"s\")\n", "truefalsetrue"},
		{"two constrained parameters", "def two[A](a: A, b: A) -> Int: 2\ndef f[T: Int](x: T) -> Int:\n    def g[T: Int](y: T) -> Int: two(x, y)\n    g(2)\nprint f(1)\n", "2"},
		{"two comparable parameters", "def two[A](a: A, b: A) -> Int: 2\ndef f[T: Comparable](x: T) -> Int:\n    def g[T: Comparable](y: T) -> Int: two(x, y)\n    g(2)\nprint f(1)\n", "2"},
		{"two parameters constrained to a union", "def two[A](a: A, b: A) -> Int: 2\ndef f[T: Int | String](x: T) -> Int:\n    def g[T: Int | String](y: T) -> Int: two(x, y)\n    g(\"s\")\nprint f(1)\n", "2"},
		{"constrained parameters in one tuple", "def two[A](xs: (A, ...)) -> Int: 2\ndef f[T: Int](x: T) -> Int:\n    def g[$: Int](y: $) -> Int: two((x, y))\n    g(2)\nprint f(1)\n", "2"},
		{"constrained parameter as a member of a union", "def f[T](x: T):\n    def maybe[$: Int](y: $) -> $ | Nil: y\n    print maybe(1)\nf(\"s\")\n", "1"},
		{"bare interface as a constraint", "interface Cmp[T]:\n    lt(o: T): Bool\nstruct P:\n    def lt(o: P) -> Bool: true\nstruct S[T]:\n    v: T\n    def m[T: Cmp](a: T) -> Bool: a.lt(a)\n    def k[T: Cmp | Int](a: T) -> Int: 1\nprint S(\"s\").m(P()), S(\"s\").k(P())\n", "true1"},
		{"bare interface with two parameters", "interface Two[T, U]:\n    lt(o: T): Bool\n    get(): U\nstruct P:\n    def lt(o: P) -> Bool: true\n    def get() -> Int: 1\nstruct S[T]:\n    v: T\n    def m[T: Two, U](a: T, u: U) -> Bool: a.lt(a)\nprint S(1).m(P(), 1)\n", "true"},
		{"interface that refers to itself", "interface J:\n    m(a: Self): String\nstruct S[T]:\n    f: T\n    def m[$: J](a: $) -> String: \"s\"\n    def use[$: J](a: $) -> String: \"u\"\nx: J = S(1)\nprint x.m(S(1)), S(1).use(S(1))\n", "su"},
		{"local struct against an interface that refers to itself", "interface J:\n    m(a: Self): String\ndef f[T](v: T):\n    struct P:\n        def m[$: J](a: $) -> String: \"s\"\n    x: J = P()\n    print x.m(P())\nf(1)\n", "s"},
		{"method constrained by its interface", "interface J:\n    m[B: J](a: B): String\nstruct P:\n    def m[B: J](a: B) -> String: \"s\"\nstruct S[T]:\n    f: T\n    def +[B: J](a: B) -> String: \"s\"\nx: J = P()\nprint S(P()) + P()\n", "s"},
		{"run-time name of a type argument of a method", "struct B[T]:\n    v: T\n    def with[$](y: $) -> B[$]: B(y)\nprint B(1).with(B(2)).Type()\n", "B[B[Int]]"},
		{"run-time type argument of a local struct", "struct B[T]:\n    v: T\ndef f[T](x: T):\n    struct S[$]:\n        v: $\n        def wrap() -> B[B[$]]: B(B(self.v))\n    print S(1).wrap().Type()\nf(\"s\")\n", "B[B[Int]]"},
		{"generic function value before its argument", "struct S[T]:\n    v: T\n    def id[$](y: $) -> $: y\ndef ap[A, B](h: (A) -> B, x: A) -> B: h(x)\nn: Int = ap(S(\"s\").id, 1)\nprint n\n", "1"},
		{"generic index method as Indexable", "struct S[T]:\n    v: T\n    def Len() -> Int: 1\n    def [][$](i: $) -> $: i\ndef f(x: Indexable[Int, Int]) -> Int: x[2]\nprint f(S(\"s\"))\n", "2"},
		{"comparable parameter as a type argument", "interface I:\n    mk[V: Comparable](a: V): V\nstruct S[T]:\n    v: T\n    def mk[T: Comparable](a: T) -> T: a\nx: I = S(3)\nprint x.mk(\"k\")\n", "k"},
		{"comparison with a value of an interface", "struct S[T]:\n    v: T\n    def <[$](o: $) -> Bool: true\ninterface I:\n    m(): Int\ndef f(x: I): S(1) > x\nprint \"ok\"\n", "ok"},
		{"is against an interface with a type argument", "interface I[T]:\n    m[$](a: $): $\nstruct S:\n    def m(a: Int) -> Int: a\nprint S() is I[String]\n", "true"},
	}
	for _, tt := range tests {
		for _, name := range []string{"T", "U"} {
			src := strings.ReplaceAll(tt.src, "$", name)
			out, typeErr, runErr := runNested(t, src)
			if typeErr != nil || runErr != nil || out != tt.want {
				t.Errorf("%s with %s: got %q, type error %v, run error %v; want %q", tt.name, name, out, typeErr, runErr, tt.want)
			}
		}
	}
}

// These ran when parameters were told apart by name only, and still do.
func TestEvalTypeParamNamesStillRun(t *testing.T) {
	const self = "interface I[X = Self]:\n    m(o: X): Bool\nstruct A:\n    v: Int\n    def m[U: I](o: U) -> Bool: true\n"
	tests := []struct {
		name, src, want string
	}{
		{"is on a method with the struct's parameter name", "interface G:\n    get(x: Int): Int\nstruct S[T]:\n    v: T\n    def get[T](x: T) -> T: x\ndef k(a: Int | G) -> Int:\n    if a is G: return a.get(1)\n    0\nprint k(S(1))\n", "1"},
		{"union of the two parameters", "def f[T](x: T):\n    def g[T](y: T):\n        v = match true:\n            case Bool: x\n            case _: y\n        v = x\n        print \"ran\"\n    g(x)\nf(1)\n", "ran"},
		{"generic minus beside a unary one", "struct S[T]:\n    v: T\n    def -[T](y: T) -> T: y\n    def -() -> Int: 0\nprint S(1).-(2), S(1).-()\n", "20"},
		{"value of the constraint's own type", "def first[U: Comparable](a: U, b: U) -> U: a\nprint first(1, \"a\")\n", "1"},
		{"interface default", self + "print A(1) is I, A(1) is I[Int]\n", "falsefalse"},
		{"recursion with another type", "def f[T](x: T, n: Int) -> T:\n    if n == 0: return x\n    f((x, x), n - 1)\n    x\nprint f(\"s\", 2)\n", "s"},
		{"mutual recursion", "def a[T](x: T, n: Int) -> T:\n    if n == 0: return x\n    b(x, n - 1)\ndef b[T](x: T, n: Int) -> T:\n    y = a((x, 1), n)\n    a(x, n)\nprint a(\"s\", 3)\n", "s"},
		{"bare interface with parameters from two scopes", "interface Pair[A, B]:\n    fst(): A\n    snd(): B\nstruct S[A]:\n    a: A\n    def m[B](b: B):\n        x = a\n        struct Q:\n            def fst() -> A: x\n            def snd() -> B: b\n        def g[V: Pair](v: V) -> B: v.snd()\n        g(Q())\nprint S(1).m(\"q\")\n", "q"},
		{"bare generic type", "struct Box[T]:\n    v: T\ndef get[T](b: Box, d: T) -> T: b.v\nprint get(Box(1), 2)\n", "1"},
	}
	for _, tt := range tests {
		out, typeErr, runErr := runNested(t, tt.src)
		if typeErr != nil || runErr != nil || out != tt.want {
			t.Errorf("%s: got %q, type error %v, run error %v; want %q", tt.name, out, typeErr, runErr, tt.want)
		}
	}
}

// is and match bind a parameter of a method by name, as they bind the struct's:
// w[U] is still generic there, and w[T] takes the type argument of the struct.
func TestEvalIsOnGenericMethods(t *testing.T) {
	const (
		get = "interface G:\n    get(x: Int): Int\nstruct S[T]:\n    v: T\n    def get[$](x: $) -> $: x\n"
		w   = "struct S[T]:\n    v: T\n    def w[$](x: $) -> $: x\nprint S(\"s\").w is ((Int) -> Int)\n"
	)
	tests := []struct {
		name, src, param, want string
	}{
		{"the struct's name", get + "print S(1) is G, S(\"s\") is G\n", "T", "truefalse"},
		{"another name", get + "print S(1) is G\n", "U", "false"},
		{"value with the struct's name", w, "T", "false"},
		{"value with another name", w, "U", "true"},
		{"generic interface method", "interface G:\n    m[T: Comparable](x: T): String\nstruct P[T]:\n    a: T\n    def m[$: String](x: $) -> $: x\nprint P(1) is G\n", "T", "false"},
	}
	for _, tt := range tests {
		out, typeErr, runErr := runNested(t, strings.ReplaceAll(tt.src, "$", tt.param))
		if typeErr != nil || runErr != nil || out != tt.want {
			t.Errorf("%s: got %q, type error %v, run error %v; want %q", tt.name, out, typeErr, runErr, tt.want)
		}
	}
}
