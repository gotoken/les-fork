package eval

import (
	"strings"
	"testing"
)

// Each program is run with "$" as the name of the outer type parameter T and as
// another name.
func TestEvalNestedTypeParamNames(t *testing.T) {
	const (
		id  = "def id[$](x: $) -> $: x\n"
		box = "struct S[T]:\n    v: T\n"
	)
	tests := []struct {
		name, src, want string
	}{
		{
			"nested function",
			"def f[T](x: T) -> T:\n    def g[$](y: $): x\n    g(1)\ns: String = f(\"s\")\nprint(s)\n",
			"s",
		},
		{
			"interface method",
			"interface I:\n    m[T](x: T): T\nstruct S:\n    a: Int\n    def m[$](x: $) -> $: x\ni: I = S(1)\nprint(i.m(\"s\"))\n",
			"s",
		},
		{
			"function value",
			id + "def use[T](h: (T) -> T, x: T) -> T: h(x)\nprint(use(id, 1) + 1)\n",
			"2",
		},
		{
			"block in a generic function",
			"def each[A](xs: (A, ...), &b: (A) -> A) -> (A, ...): xs.Map(b)\ndef f[T](xs: (T, ...)) -> (T, ...):\n    def g[$](z: $):\n        each(xs) do |y|:\n            y\n    g(\"s\")\nprint(f((1, 2))[1])\n",
			"2",
		},
		{
			"block over local structs",
			"def points():\n    struct P:\n        v: Int\n    (P(3),)\ndef each[A](xs: (A, ...), &b: (A) -> Int) -> (Int, ...): xs.Map(b)\nns = each(points()) do |p|:\n    p.v\nprint(ns[0])\n",
			"3",
		},
		{
			// A generic function is a value of the types it can be instantiated to.
			"function value pattern",
			id + "def two[$: Int](x: $) -> $: x\nprint(id is ((Int) -> Int), \" \", two is ((String) -> String))\n",
			"true false",
		},
		// The struct has a parameter T too.
		{
			"operators and index",
			box + "    def +[$](y: $) -> $: y\n    def [][$](y: $) -> $: y\n    def <[$](y: $) -> Bool: true\n    def ==[$](y: $) -> Bool: true\nprint(S(1) + \"a\", S(1)[\"b\"], S(1) < \"c\", S(1) == 2.5, S(1) != \"d\")\n",
			"abtruetruefalse",
		},
		{
			"operator in a generic function",
			box + "    def +[$](y: $) -> $: y\ndef f[T](s: S[Int], x: T) -> T: s + x\nprint(f(S(1), \"z\"))\n",
			"z",
		},
		{
			"method value",
			box + "    def w[$](x: $) -> $: x\ndef use(h: (String) -> String) -> String: h(\"x\")\ns = S(1)\nprint(use(s.w), s.w is ((Int) -> Int), s.w is ((String) -> String))\n",
			"xtruetrue",
		},
		{
			"method of a value tested against an interface",
			"interface G:\n    get(x: Int): Int\n" + box + "    def get[$](x: $) -> $: x\ndef k(a: Int | G) -> Int:\n    if a is G: return a.get(1)\n    a + 1\nprint(k(S(1)))\n",
			"1",
		},
		{
			"index method for a built-in interface",
			box + "    def Len() -> Int: 1\n    def [][$](i: $) -> $: i\ndef f(c: Indexable[Int, Int]) -> Int: c[3]\nprint(f(S(1)))\n",
			"3",
		},
		{
			"unary and binary minus",
			"struct S[T]:\n    v: T\n    def -[$](y: $) -> $: y\n    def -() -> Int: 0\nprint(S(1) - \"a\", -S(1))\n",
			"a0",
		},
		{
			"overloaded method against an interface",
			"interface G:\n    -(x: String): String\nstruct S[T]:\n    v: T\n    def -[$](y: $) -> $: y\n    def -() -> Int: 0\nprint(S(1) is G)\n",
			"true",
		},
		{
			"greater through a generic less",
			"struct S[T]:\n    v: T\n    def <[$](y: $) -> Bool: false\nprint(S(1) > S(\"a\"))\n",
			"false",
		},
		{
			"signature parameter that the method does not fit",
			"interface G:\n    m[T](x: T): Int\nstruct P:\n    a: Int\n    def m[$](x: $) -> $: x\ndef f(v: Int | P) -> Int:\n    if v is G: return v.m(\"s\")\n    0\nprint(P(1) is G, f(P(1)))\n",
			"false0",
		},
		{
			"signature block parameter",
			"interface G:\n    m(x: Int, &b: (Int) -> Int): Int\nstruct P:\n    a: Int\n    def m[$](x: $, &b: ($) -> $) -> $: b(x)\nprint(P(1) is G)\n",
			"true",
		},
		{
			"signature block parameter that does not fit",
			"interface G:\n    m(x: Int, &b: (String) -> String): Int\nstruct P:\n    a: Int\n    def m[$](x: $, &b: ($) -> $) -> $: b(x)\nprint(P(1) is G)\n",
			"false",
		},
		{
			"interface parameter that is not given",
			"interface G[A]:\n    m[T](x: T): A\nstruct P:\n    a: Int\n    def m[$](x: $) -> $: x\nprint(P(1) is G)\n",
			"true",
		},
		{
			"parameter that only the return type fixes",
			"interface G:\n    z(): String\nstruct P:\n    a: Int\n    def z[$]() -> $: self.z()\nprint(P(1) is G)\n",
			"true",
		},
		{
			"method of a built-in value",
			"interface M:\n    Map(&b: (Int) -> String): (String, ...)\nprint((1, 2) is M)\n",
			"true",
		},
		{
			"signature constraint that satisfies the method",
			"interface G:\n    m[T: String](x: T, y: T): String\nstruct P:\n    a: Int\n    def m[$: Comparable](x: $, y: $) -> $: self.m(x, y)\nprint(P(1) is G)\n",
			"true",
		},
		{
			"result that is a parameter of the interface",
			"interface G[A]:\n    m(x: Int): A\nstruct P:\n    a: Int\n    def m[$](x: $) -> String: self.m(x)\nprint(P(1) is G)\n",
			"false",
		},
		{
			"block in the signature only",
			"interface G:\n    m(&b: (Int) -> Int): String\nstruct P:\n    a: Int\n    def m[$](x: String) -> $: self.m(x)\nprint(P(1) is G)\n",
			"false",
		},
		{
			"overloaded operator called as a method",
			"struct S[T]:\n    v: T\n    def -[$](y: $) -> $: y\n    def -() -> Int: 0\nprint(S(1).-(2), S(1).-(), S(\"q\").-(\"a\") + \"b\")\n",
			"20ab",
		},
		{
			"overloaded operator as a value",
			"struct S[T]:\n    v: T\n    def -[$](y: $) -> $: y\n    def -() -> Int: 0\ndef use(h: (Int) -> Int): h(2)\nf = S(\"q\").-\nprint(f(3), f(), use(S(\"q\").-))\n",
			"302",
		},
		{
			"overloaded operator tested against a function type",
			"struct S[T]:\n    v: T\n    def -[$](y: $) -> $: y\n    def -() -> Int: 0\nprint(S(\"q\").- is ((Int) -> Int), S(\"q\").- is (() -> Int))\n",
			"truefalse",
		},
		{
			"explicit type argument of a function that shares the name",
			"def f[T](x: T) -> Bool:\n    def g[$](y: $): (x,)\n    h = g[Int]\n    h is ((Int) -> (Int, ...))\nprint(f(\"s\"))\n",
			"false",
		},
		{
			"generic function given to Map in a function with the same parameter",
			"struct Box[T]:\n    v: T\ndef id[$](z: $) -> $: z\ndef g[U](x: U) -> U:\n    y = (Box(x),).Map(id)\n    x\nprint(g(\"s\"))\n",
			"s",
		},
		{
			"operator methods, of which only the binary one is generic",
			"struct Box[T]:\n    v: T\nstruct S[T]:\n    t: T\n    def -() -> Box: Box(self.t)\n    def -[$](y: $) -> $: y\nn: Int = (-S(1)).v\nprint n, S(1) - 2, \"\\n\"\n",
			"12",
		},
		{
			"operator methods, of which only the binary one has a constraint",
			"struct Box[T]:\n    v: T\nstruct S[T]:\n    t: T\n    def +() -> Box: Box(self.t)\n    def +[$: Comparable](y: $) -> $: y\ndef f(s: S[Int]) -> Int: (+s).v\nprint f(S(1)), \"\\n\"\n",
			"1",
		},
		{
			"operator that does not determine its own parameter",
			"struct Box[T]:\n    v: T\nstruct S[T]:\n    t: T\n    def -[$](y: Box) -> Box: y\nn: Int = (S(1) - Box(3)).v\nprint n, \"\\n\"\n",
			"3",
		},
		{
			"index and comparison that do not determine their own parameter",
			"struct Box[T]:\n    v: T\nstruct S[T]:\n    t: T\n    def [][$](y: Box) -> Box: y\n    def <[$](y: Box) -> Bool: true\n    def ==[$](y: Box) -> Bool: true\nn: Int = S(1)[Box(3)].v\nprint n, S(1) < Box(2), S(1) == Box(2), S(1) != Box(2), \"\\n\"\n",
			"3truetruefalse",
		},
		{
			"method of a union of type parameters",
			"interface I:\n    w[T](x: T): T\ninterface J:\n    w[$](x: $): $\nstruct P:\n    a: Int\n    def w[T](x: T) -> T: x\ndef f[A: I, B: J](v: A | B) -> String: v.w(\"s\")\nprint(f(P(1)))\n",
			"s",
		},
	}
	for _, tt := range tests {
		for _, name := range []string{"T", "U"} {
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				got, err := runLesChecked(strings.ReplaceAll(tt.src, "$", name))
				if err != nil || got != tt.want {
					t.Fatalf("got %q, %v; want %q", got, err, tt.want)
				}
			})
		}
	}
}

// Checking these constraints leads back to the same check. Each program runs in
// its own process, by way of inDictKeyChild.
func TestRecursiveConstraint(t *testing.T) {
	const j = "interface J:\n    m(x: J): Self\ndef f[U: J](x: U) -> Int: 1\n"
	const sized = "interface Sized:\n    size[T: Sized](x: T): Int\nstruct S:\n    a: Int\n    def size[U: Sized](x: U) -> Int: self.a\n"
	tests := []struct {
		name, code, out, err string
	}{
		{"function value", j + "h: (Int) -> Int = f\n", "", "expected (Int) -> Int"},
		{"function value with a struct", j + "struct S:\n    a: Int\n    def m[U: J](x: U) -> S: self\nh: (Int) -> Int = f\n", "", "expected (Int) -> Int"},
		{"interface method", sized + "s: Sized = S(1)\nprint(s.size(S(2)))\n", "1", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !inDictKeyChild(t) {
				return
			}
			out, err := runLesChecked(tt.code)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("got %q, %.300v; want error %q", out, err, tt.err)
				}
			} else if err != nil || out != tt.out {
				t.Fatalf("got %q, %.300v; want %q", out, err, tt.out)
			}
		})
	}
}

// A generic type written without arguments in another declaration has its
// parameters by name only, so its verdict can depend on the names around it.
func TestEvalBareGenericType(t *testing.T) {
	// The result with each name, as the output or a part of the error.
	tests := []struct {
		name, src, wantT, wantU string
	}{
		{"parameter", "struct Box[T]:\n    v: T\ndef f[$](b: Box, d: $) -> $: b.v\nprint(f(Box(1), 2))\n", "1", "return type mismatch"},
		{"field", "struct Box[T]:\n    v: T\nstruct W[$]:\n    b: Box\n    d: $\n    def get() -> $: self.b.v\nprint(W(Box(1), 2).get())\n", "1", "return type mismatch"},
		{"list", "struct Box[T]:\n    v: T\ndef f[$](xs: (Box, ...), d: $) -> $: xs[0].v\nprint(f((Box(1),), 2))\n", "1", "return type mismatch"},
		{"dict", "struct Box[T]:\n    v: T\ndef f[$](m: {String: Box}, d: $) -> $: m[\"a\"].v\nprint(f({\"a\": Box(1)}, 2))\n", "1", "return type mismatch"},
		{"function type", "struct Box[T]:\n    v: T\ndef f[$](g: (Box) -> $, b: Box) -> $: g(b)\ndef h(b: Box) -> Int: 1\nprint(f(h, Box(1)))\n", "1", "1"},
		{"function type result", "struct Box[T]:\n    v: T\ndef f[$](g: () -> Box, d: $) -> $: g().v\nprint(f(|| Box(1), 2))\n", "1", "return type mismatch"},
		{"constraint", "struct Box[T]:\n    v: T\ndef f[$: Box](x: $) -> Int: 1\nprint(f(Box(1)))\n", "does not satisfy constraint", "1"},
		{"union and push", "struct L[T]:\n    head: T\n    tail: L | Nil\n    def push(x: T) -> L[T]: L(x, self)\ndef g[$](l: L | Nil, x: $) -> L[$]: L(x, l)\nprint(L(1, nil).push(2).head, g(nil, 3).head)\n", "23", "type mismatch"},
		{"embedded", "struct Base[T]:\n    v: T\nstruct Outer[$]:\n    Base\n    z: $\n    def init(a: $):\n        self.Base = Base(a)\n        self.z = a\n    def get() -> $: self.v\nprint(Outer(5).get())\n", "5", "return type mismatch"},
		{"method of another struct", "struct Box[T]:\n    v: T\nstruct M[$]:\n    d: $\n    def take(b: Box) -> $: b.v\nprint(M(1).take(Box(2)))\n", "2", "return type mismatch"},
		{"generic method", "struct Box[T]:\n    v: T\nstruct M:\n    a: Int\n    def take[$](b: Box, d: $) -> $: b.v\nprint(M(1).take(Box(2), 3))\n", "2", "return type mismatch"},
		{"nested function", "struct Box[T]:\n    v: T\ndef o[$](d: $) -> $:\n    def g(b: Box) -> $: b.v\n    g(Box(d))\nprint(o(1))\n", "1", "return type mismatch"},
		{"variable", "struct Box[T]:\n    v: T\ndef f[$](d: $) -> $:\n    b: Box = Box(d)\n    b.v\nprint(f(1))\n", "1", "return type mismatch"},
		{"return", "struct Box[T]:\n    v: T\ndef f[$](d: $) -> Box: Box(d)\ndef g[$](d: $) -> $: f(d).v\nprint(g(1))\n", "1", "return type mismatch"},
		{"interface method", "struct Box[T]:\n    v: T\ninterface H:\n    m(b: Box): Int\nstruct S:\n    a: Int\n    def m[$](b: Box[$]) -> Int: 1\nprint(S(1) is H)\ns: H = S(1)\nprint(s.m(Box(2)))\n", "true1", "type mismatch"},
		{"interface embeds", "interface P[T]:\n    get(): T\ninterface Q[$]:\n    P\n    put(x: $): Int\nstruct S:\n    a: Int\n    def get() -> Int: 1\n    def put(x: Int) -> Int: x\nq: Q[Int] = S(1)\nprint(q.put(q.get()))\n", "1", "type mismatch"},
		{"interface parameter", "interface P[T]:\n    get(): T\nstruct S:\n    a: Int\n    def get() -> Int: 1\ndef f[$](p: P, d: $) -> $: p.get()\nprint(f(S(1), 2))\n", "1", "return type mismatch"},
		{"interface constraint", "interface P[T]:\n    get(): T\nstruct S:\n    a: Int\n    def get() -> Int: 1\ndef f[$: P](p: $) -> Int: 1\nprint(f(S(1)))\n", "does not satisfy constraint", "does not satisfy constraint"},
		{"interface in method", "interface B[T]:\n    v(): T\ninterface H:\n    m(b: B): Int\nstruct S:\n    a: Int\n    def m[$](b: B[$]) -> Int: 1\nprint(S(1) is H)\n", "true", "false"},
		{"interface with default", "interface P[T, E = Int]:\n    get(): T\nstruct S:\n    a: Int\n    def get() -> Int: 1\ndef f[$](p: P, d: $) -> $: p.get()\nprint(f(S(1), 2))\n", "type mismatch", "return type mismatch"},
		{"struct with default", "struct D[T, E = Int]:\n    v: T\ndef f[$](b: D, d: $) -> $: b.v\nprint(f(D(1), 2))\n", "1", "return type mismatch"},
		{"match", "struct Box[T]:\n    v: T\ndef f[$](x: Box | Int, d: $) -> $:\n    match x:\n        case Box:\n            return x.v\n    d\nprint(f(Box(1), 2))\n", "1", "return type mismatch"},
		{"is", "struct Box[T]:\n    v: T\ndef f[$](x: Box | Int, d: $) -> $:\n    if x is Box:\n        return x.v\n    d\nprint(f(Box(1), 2))\n", "1", "return type mismatch"},
		{"type argument", "struct Box[T]:\n    v: T\ndef id[$](x: $) -> $: x\ndef g(b: Box): id(b).v\ndef k[$](b: Box, d: $) -> $: id(b).v\nprint(g(Box(1)), k(Box(2), 3), id[Box](Box(4)).v)\n", "type mismatch", "return type mismatch"},
		{"tuple pattern", "struct Box[T]:\n    v: T\ndef f[$](x: Show, d: $) -> $:\n    if x is (Box, ...):\n        return x[0].v\n    d\nprint(f((Box(1),), 2))\n", "1", "return type mismatch"},
		{"result of is", "struct Box[T]:\n    v: T\ndef f(d: Int) -> Box: Box(d)\nprint(f is ((Int) -> Box), f is ((Int) -> Box[Int]))\n", "truefalse", "truefalse"},
		{"bare parameter passed to a generic function", "struct Box[T]:\n    v: T\ndef get[$](b: Box[$]) -> $: b.v\ndef f(b: Box) -> Int: get(b)\nprint(f(Box(1)))\n", "1", "1"},
		{"bare field read through another struct", "struct Box[T]:\n    v: T\nstruct H:\n    b: Box\ndef f[$](h: H, d: $) -> $: h.b.v\nprint(f(H(Box(1)), 2))\n", "1", "return type mismatch"},
		{"bare interface as a pattern", "interface G[T]:\n    get(): T\nstruct B[T]:\n    v: T\n    def get() -> T: self.v\ndef f[$](b, d: $) -> $:\n    match b:\n        case G: b.get()\n        case _: d\nprint(f(B(1), 2))\n", "1", "return type mismatch"},
		{"bare interface embedded and declared", "interface G[T]:\n    get(): T\ninterface H:\n    G\nstruct B[T]:\n    v: T\n    def get() -> T: self.v\ndef f[$](d: $) -> $:\n    b: H = B(d)\n    b.get()\nprint(f(1))\n", "1", "type mismatch"},
		{"bare interface embedded and tested", "interface G[T]:\n    get(): T\ninterface H:\n    G\nstruct B[T]:\n    v: T\n    def get() -> T: self.v\ndef f[$](b, d: $) -> $:\n    if b is H: b.get()\n    else: d\nprint(f(B(1), 2))\n", "1", "return type mismatch"},
		{"bare type returned and read by the caller", "struct Box[T]:\n    v: T\nstruct H:\n    b: Box\ndef one[T](b: Box[T]) -> T: b.v\ndef f[$](h: H, d: $) -> $:\n    z = (h.b, h.b)[0].v\n    z\nprint(f(H(Box(1)), 2))\n", "1", "return type mismatch"},
		{"bare type in a signature matched with a concrete one", "struct Box[T]:\n    v: T\ndef get[$](b: Box, d: $) -> $: b.v\nprint(get(Box(\"s\"), 2))\n", "type mismatch", "return type mismatch"},
		{"one of two parameters bound", "struct Two[T, E]:\n    v: T\n    w: E\ndef f[$](d: $) -> Two: Two(d, \"e\")\ndef g[T](d: T) -> T: f(d).v\nprint(g(1))\n", "1", "1"},
		{"one of two parameters of an interface bound", "interface I[T, E]:\n    v(): T\n    w(): E\nstruct S:\n    a: Int\n    def v() -> Int: self.a\n    def w() -> Int: 2\ndef f[$](d: $, x: I) -> I: x\ndef g[T](d: T, x: I[T, Int]) -> T: f(d, x).v()\nprint(g(1, S(3)))\n", "3", "3"},
		{"field type", "struct B[T]:\n    v: T\ndef f[$]():\n    b: B = B(\"s\")\n    n: Int = b.v\n    n\nprint(1)\n", "type mismatch", "type mismatch"},
		{"field of a bare value", "struct B[T]:\n    v: T\ndef f(b: B) -> Int: b.v\nprint(f(B(\"s\")))\n", "return type mismatch", "return type mismatch"},
		{"bare result of a method with its own parameter", "struct Box[T]:\n    v: T\nstruct S[T]:\n    t: T\n    def r[$](y: $) -> Box: Box(y)\nn: String = S(\"s\").r(1).v\nprint(n, \" \", n is String)\n", "type mismatch", "1 false"},
		{"bare parameter of a method with its own parameter", "struct Box[T]:\n    v: T\nstruct S[T]:\n    t: T\n    def m[$](y: $, b: Box) -> $: b.v\nn: String = S(1).m(\"s\", Box(2))\nprint(n)\n", "type mismatch", "return type mismatch"},
	}
	for _, tt := range tests {
		for name, want := range map[string]string{"T": tt.wantT, "U": tt.wantU} {
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				out, err := runLesChecked(strings.ReplaceAll(tt.src, "$", name))
				if err != nil && !strings.Contains(err.Error(), want) || err == nil && out != want {
					t.Fatalf("got %q, %v; want %q", out, err, want)
				}
			})
		}
	}
}

// A generic init is instantiated like any other function.
func TestEvalGenericInit(t *testing.T) {
	tests := []struct {
		name, src, out, err string
	}{
		{"plain", "struct Bag[T]:\n    n: Int = 0\n    def init[$](k: $): self.n = 1\nprint(Bag(\"s\").n)\n", "1", ""},
		{"default of struct", "struct Bag[T = Int]:\n    n: Int = 0\n    def init[$](k: $): self.n = 1\nprint(Bag(\"s\").n)\n", "1", ""},
		{"variadic", "struct Bag[T]:\n    n: Int = 0\n    def init[$](*ks: $): self.n = 1\nprint(Bag(\"s\", \"t\").n, Bag(1).n)\n", "11", ""},
		{"explicit", "struct Bag[T]:\n    n: Int = 0\n    def init[$](k: $): self.n = 1\nprint(Bag[String](\"s\").n, Bag[String](1).n)\n", "11", ""},
		{"plain struct", "struct P:\n    n: Int = 0\n    def init[$](k: $): self.n = 1\nprint(P(\"s\").n, P(1).n)\n", "11", ""},
		{"two", "struct Bag[T]:\n    n: Int = 0\n    def init[$, V](k: $, w: V): self.n = 1\nprint(Bag(\"s\", 1).n)\n", "1", ""},
		{"constraint met", "struct Bag[T]:\n    n: Int = 0\n    def init[$: Int](k: $): self.n = k\nprint(Bag(3).n)\n", "3", ""},
		{"constraint broken", "struct Bag[T]:\n    n: Int = 0\n    def init[$: Int](k: $): self.n = 1\nprint(Bag(\"s\").n)\n", "", "does not satisfy constraint"},
		{"in generic function", "struct Bag[T]:\n    n: Int = 0\n    def init[$](k: $): self.n = 1\ndef f[$](x: $) -> Int: Bag(x).n + Bag(\"s\").n\nprint(f(1))\n", "2", ""},
		{"named", "struct Bag[T]:\n    n: Int = 0\n    def init[$](k: $): self.n = 1\nprint(Bag(\"s\", n: 5).n)\n", "1", ""},
		{"stored", "struct Bag[T]:\n    v: T\n    def init[$](k: $): self.v = k\nprint(Bag(\"s\").v)\n", "", "cannot assign type"},
		{"mismatch between arguments", "struct Bag[T]:\n    n: Int = 0\n    def init[$](a: $, b: $): self.n = 1\nprint(Bag(1, \"s\").n)\n", "1", ""},
		{"lambda", "struct Bag[T]:\n    n: Int = 0\n    def init[$](k: $, h: ($) -> Int): self.n = h(k)\nprint(Bag(\"ab\", |x: String|: x.Len()).n)\n", "2", ""},
		{"own default", "struct Bag[T]:\n    n: Int = 0\n    def init[$ = Int](k: $): self.n = 1\nprint(Bag(\"s\").n)\n", "1", ""},
	}
	for _, tt := range tests {
		for _, name := range []string{"T", "U"} {
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				out, err := runLesChecked(strings.ReplaceAll(tt.src, "$", name))
				if tt.err != "" {
					if err == nil || !strings.Contains(err.Error(), tt.err) {
						t.Fatalf("got %q, %v; want error %q", out, err, tt.err)
					}
				} else if err != nil || out != tt.out {
					t.Fatalf("got %q, %v; want %q", out, err, tt.out)
				}
			})
		}
	}
}
