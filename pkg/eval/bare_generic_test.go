package eval

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// A generic type written without arguments takes the type parameters in scope
// that are written like its own, so those keep their names. These programs run
// as they did when all parameters were told apart by name.
func TestEvalBareGenericTypes(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"chain of instances that ends", `interface Seq[T]:
    first(): T
interface Tree[T]:
    edges(): Seq[(T, T)]
struct Node:
    n: Int
    def first() -> (Node, Node): (Node(1), Node(2))
    def edges() -> Node: self
struct S[A]:
    a: A
    def g[T: Tree](t: T) -> Int: 1
print S("s").g(Node(0)), "\n"
`, "1"},
		{"value of a chain that ends", `interface Seq[T]:
    first(): T
interface Tree[T]:
    root(): T
    edges(): Seq[(T, T)]
struct Node:
    n: Int
    def first() -> (Int, Int): (1, 2)
    def root() -> Int: 5
    def edges() -> Node: self
struct S[A]:
    a: A
    def g[T, V: Tree](x: T, v: V) -> T: v.root()
n: Int = S("s").g(0, Node(0))
print n, "\n"
`, "5"},
		{"chain through a generic struct", `interface Get[T]:
    get(): T
struct G[T]:
    v: T
    def get() -> T: self.v
interface Node[T]:
    kids(): Get[(T, T)]
struct N:
    n: Int
    def kids() -> G[(N, N)]: G((N(1), N(2)))
struct S[A]:
    a: A
    def m[T: Node](p: T) -> (T, T): p.kids().get()
(l, r) = S("s").m(N(0))
print l.n, r.n, "\n"
`, "12"},
		{"bare struct in an endless argument", `struct B[T]:
    v: T
interface F[T]:
    next(): F[B]
struct Q:
    n: Int
    def next() -> Q: Q(self.n + 1)
struct S[T]:
    a: T
    def g[T: F](v: T) -> Int: 7
print S(1).a, "\n"
`, "1"},
		{"struct as a parameter type", `struct Box[T]:
    v: T
struct S[A]:
    a: A
    def get[T](b: Box, d: T) -> T: b.v
print S(1).get(Box(1), 2), "\n"
`, "1"},
		{"struct as a constraint", `struct Box[T]:
    v: T
struct S[A]:
    a: A
    def get[T, B: Box](b: B, d: T) -> T: b.v
print S(1).get(Box(1), 2), "\n"
`, "1"},
		{"interface as a parameter type", `interface G[T]:
    get(): T
struct P:
    n: Int = 0
    def get() -> Int: 5
struct S[A]:
    a: A
    def m[T](b: G, d: T) -> T: b.get()
print S("s").m(P(), 2), "\n"
`, "5"},
		{"interface as a type argument", `interface G[T]:
    get(): T
interface H[T]:
    hh(): T
struct P:
    n: Int = 0
    def get() -> Int: 5
struct R:
    n: Int = 0
    def hh() -> P: P()
struct S[A]:
    a: A
    def m[T, V: H[G]](b: V, d: T) -> T: b.hh().get()
print S("s").m(R(), 2), "\n"
`, "5"},
		{"two of one text as type arguments", `struct B[V]:
    v: V
interface I[U]:
    mI0(): U
struct Q1:
    q: Int = 0
    def mI0() -> Int: 7
struct Q0:
    q: Int = 0
    def mI0() -> Q1: Q1()
struct S[Z, Z2]:
    o: Z
    p: Z2
    def m[T: I[I], U](a0: U, v: T) -> Int:
        1
r: Int = S("s", "s").m(7, Q0())
print r, " ", r is Int, "\n"
`, "1 true"},
		{"struct in an annotation", `struct Box[T]:
    v: T

def f[T](x: T) -> T:
    def g[T](y: T) -> T:
        b: Box = Box(y)
        b.v
    g(x)

print f("s"), "\n"
`, "s"},
		{"struct in an annotation of its own method", `struct N[T]:
    v: T
    def m[T](y: T) -> T:
        b: N = N(y)
        b.later()
        b.v
    def later() -> Int: 4
print N(1).m(5), "\n"
`, "5"},
		{"struct in the constraint of its own method", `struct S[T]:
    v: T
    def m[T: S[S]](x: Int) -> Int: 1
print S(1).v, "\n"
`, "1"},
		{"struct in the default of its own method", `struct S[T]:
    v: T
    def m[T = S[S]](x: Int) -> Int: 1
print S(1).v, "\n"
`, "1"},
		{"parameter of an enclosing local struct", `interface Conv[A]:
    conv(a: A): String

struct ToS:
    def conv(a: Int) -> String: "ok"

def f[T](t: T):
    struct Log[A]:
        x: A
        def write[C: Conv](c: C) -> String: c.conv(self.x)
    print Log(3).write(ToS()), "\n"

f("t")
`, "ok"},
		{"parameters of two declarations", `interface Pair[A, B]:
    fst(): A
    snd(): B

struct Q:
    def fst() -> Int: 1
    def snd() -> String: "s"

struct S[A, B]:
    a: A
    b: B
    def g[B, V: Pair](v: V, b: B) -> B: v.snd()

print S(1, "u").g(Q(), "t"), "\n"
`, "s"},
		{"endless interface with parameters of two declarations", `interface K[V, T]:
    m(): K[K[V, T], Int]
struct S[V, T]:
    o: V
    p: T
    def g[T: K](v: T) -> Int: 1
print S("s", 7).o, "\n"
`, "s"},
		{"struct applied in the constraint of its own method", `struct F[T, U]:
    n: Int = 0
    def M0[T: F[F, F[T, U]]](x: Int) -> Int: 1
def usef(x: F) -> Int: 1
print "ok\n"
`, "ok"},
		{"chain of instances of a method's constraint", `interface Seq[E]:
    first(): E
interface Tree[T]:
    edges(): Seq[(T, T)]
struct Node:
    n: Int
    def first() -> (Node, Node): (Node(1), Node(2))
    def edges() -> Node: self
struct S[A]:
    a: A
    def g[T: Tree](t: T) -> Int: 1
print S("s").g(Node(0)), "\n"
`, "1"},
		{"chain through a generic struct in a nested function", `interface Get[T]:
    get(): T
struct G[T]:
    v: T
    def get() -> T: self.v
interface Node[T]:
    kids(): Get[(T, T)]
struct N:
    n: Int
    def kids() -> G[(N, N)]: G((N(1), N(2)))
def f[A](a: A):
    def m[T: Node](p: T) -> Int: 1
    m(N(0))
print f("s"), "\n"
`, "1"},
		{"bare struct as an argument of a method", `struct B[T]:
    v: T
interface F[T]:
    M(x: B): F[(B, Int)]
struct S[T]:
    a: T
    def g[T: F](v: T) -> Int: 1
print S(1).a, "\n"
`, "1"},
		// In.get has the bare W, and In leaves the declaration of W as a value.
		{"own bare name taken out by a local struct", `struct W[T]:
    v: T
    def outer[K](k: K):
        struct In:
            w: W
            def get(): w
        In(W(k))
def f[A](a: A):
    def g[T](y: T, d: T) -> T: W(1).outer(y).get().v
    n: Int = g(1, 2)
    print n, "\n"
f("s")
`, "1"},
		// Both signatures of mI1 have renamed parameters, so the one that is
		// compared against needs others before an instance is made for it.
		{"generic method against a generic method of a bare interface", `def f[V](x: V):
    interface I[V]:
        mI1[U: I](x: (U, I)): (I[V], Int)
    struct Q:
        def mI1[U: I[Q]](x: (U, I[Q])) -> (Q, Int): (Q(), 7)
    def g[V: I](v: V) -> Int: 1
    print g(Q()), "\n"
f("s")
`, "1"},
		{"bare name in the constraints of two methods", `interface Source[A]:
    next(): A
struct Box[T]:
    v: T
struct Ints:
    n: Int = 5
    def next() -> Box[Int]: Box(n)
struct W[K]:
    k: K
    def a[T, S: Source[Box]](y: T, s: S) -> T: s.next().v
    def b[T, S: Source[Box]](y: T, s: S) -> T: s.next().v
n: Int = W("s").b(1, Ints()) + W("s").a(1, Ints())
print n, "\n"
`, "10"},
		{"bare name of a struct with an embedded one", `struct Base[T]:
    v: T
    def get() -> T: v
struct Mid[T]:
    Base[T]
    n: Int = 0
def f[T](x: T, d: T) -> T:
    def g[T](y: T, m: Mid) -> T: m.get()
    n: Int = g(1, Mid(Base: Base(2)))
    print n, "\n"
    d
f("s", "t")
`, "2"},
		{"two parameters, one that a bare name elsewhere takes", `struct Box[T]:
    v: T
def other(b: Box) -> Int: 1
def dyn(x): x
interface I[A]:
    m[T: Comparable, W: A](x: (A, W), y: T): Self
struct S[A]:
    a: A
    def m[T: Comparable, W: A](x: (A, W), y: T) -> Self: dyn(0)
s: I[Int] = S(1)
print S(1) is I[Int], "\n"
`, "true"},
	}
	for _, tt := range tests {
		out, typeErr, runErr := runNested(t, tt.src)
		if typeErr != nil || runErr != nil || strings.TrimSpace(out) != tt.want {
			t.Errorf("%s: got %q, type error %v, run error %v; want %q", tt.name, out, typeErr, runErr, tt.want)
		}
	}
}

// The parameter of an outer declaration is not the one of the same name that a
// constraint takes.
func TestEvalBareGenericTypesRejected(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"outer parameter in a constraint", `interface F[E]:
    get(): E
struct P:
    n: Int = 0
    def get() -> Int: 5
struct S[X]:
    v: X
    def m[T: F[X]](y: T) -> X: y.get()
def mk[T](a: T): S(a).m
s: String = mk("s")(P())
print s, " ", s is String, "\n"
`, "does not satisfy constraint F[String]"},
		{"chain of instances", `def dyn(x): x
interface Seq[T]:
    first(): T
interface Tree[T]:
    edges(): Seq[(T, T)]
struct Node:
    n: Int
    def first() -> (Int, Int): (1, 2)
    def edges() -> Node: self
def f[T](a: T) -> T:
    def g[T, V: Tree](x: T, v: V):
        (l, r) = v.edges().first()
        l
    g(0, dyn(Node(0)))
s: String = f("s")
print s, " ", s is String, "\n"
`, "return type mismatch in function 'f': expected T, got Int"},
		{"interface without its later methods", `interface I[T, U]:
    mk[T](y: T, z: I): Int
    later(): Int

struct S:
    a: Int
    def mk[T](y: T, z: I) -> Int: z.later()
    def later() -> Int: a
struct Q:
    a: Int
    def mk[T](y: T, z: I) -> Int: 1

def g(x: I) -> Int: x.mk(1, Q(1))
print g(S(3)), "\n"
`, "expected I, got Q"},
		{"interface constrained by itself before its later methods", `struct Q:
    a: Int
    def mk[V](z: V) -> Int: 1
interface I[T]:
    mk[V: I](z: V): Int
    later(): Int
struct S:
    a: Int
    def mk[V: I](z: V) -> Int: z.later()
    def later() -> Int: 2
def g(i: I) -> Int: i.mk(Q(1))
print g(S(3)), "\n"
`, "does not satisfy constraint I"},
	}
	for _, tt := range tests {
		out, typeErr, _ := runNested(t, tt.src)
		if typeErr == nil || !strings.Contains(typeErr.Error(), tt.want) {
			t.Errorf("%s: got %q, type error %v; want %q", tt.name, out, typeErr, tt.want)
		}
	}
}

// The generic types of a module take the parameters in scope in the same way.
func TestEvalBareGenericTypesOfModule(t *testing.T) {
	const lib = `interface G[T]:
    get(): T
struct Box[T]:
    v: T
    def get() -> T: self.v
`
	const src = `import lib
struct S[A]:
    a: A
    def m[T, V: lib::G](x: T, v: V) -> T: v.get()
    def k[T](b: lib::Box, d: T) -> T: b.v
    def l[T](y: T) -> T:
        b: lib::Box = lib::Box(y)
        b.v
n: Int = S("s").m(1, lib::Box(4))
print n, S("s").k(lib::Box(2), 3), S("s").l(5), "\n"
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lib.les"), []byte(lib), 0o600); err != nil {
		t.Fatal(err)
	}
	prog := parser.NewParser(lexer.NewLexer(src)).ParseProgram()
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ev := NewEvaluator()
	ev.SetOutput(&out)
	ev.SetFileModuleLoader(NewFileModuleLoader(dir))
	if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "425" {
		t.Errorf("got %q, want 425", got)
	}
}

// Where a generic type written without arguments could take an inner parameter,
// the parameter is still told from an outer one by its name only. These results
// are not right, but none of them is new.
func TestEvalBareGenericTypesLimits(t *testing.T) {
	tests := []struct {
		name, src, out, typeErr string
	}{
		{"sibling of a bare interface, in a method", `interface Conv[T]:
    conv(a: T): String
struct P:
    def conv(a: Int) -> String: "ok"
struct Log[T]:
    tag: T
    def write[T, C: Conv](x: T, c: C) -> String: c.conv(x)
print Log("t").write(3, P())
`, "", "type P does not satisfy constraint Conv[String] for type parameter C"},
		{"sibling of a bare interface, declared after it", `interface Conv[T]:
    conv(a: T): String
struct P:
    def conv(a: Int) -> String: "ok"
struct Log[T]:
    tag: T
    def write[C: Conv, T](c: C, x: T) -> String: c.conv(x)
print Log("t").write(P(), 3)
`, "", "type P does not satisfy constraint Conv[String] for type parameter C"},
		{"two siblings of a bare interface", `interface Pair[A, T]:
    fst(): A
    snd(): T
struct Q:
    def fst() -> Int: 1
    def snd() -> String: "b"
struct S[T]:
    v: T
    def g[A, T, V: Pair](a: A, b: T, v: V) -> T: v.snd()
print S(1).g(1, "s", Q())
`, "", "type mismatch in argument 2: expected Int, got String"},
		{"parameter of a sibling through an embedded interface", `interface Get2[T]:
    snd(): T
interface Pair[A, T]:
    Get2[T]
    fst(): A
struct Q:
    def fst() -> Int: 1
    def snd() -> String: "b"
struct S[T]:
    v: T
    def g[A, T, V: Pair](a: A, b: T, v: V) -> T: v.snd()
print S(1).g(1, "s", Q())
`, "", "type mismatch in argument 2: expected Int, got String"},
		{"bare interface as a constraint", `interface Cmp[T]:
    lt(o: T): Bool
struct P:
    def lt(o: P) -> Bool: true
struct S[T]:
    v: T
    def m[T: Cmp](a: T) -> Bool: a.lt(a)
    def k[T: Cmp | Int](a: T) -> Int: 1
print S("s").m(P()), S("s").k(P())
`, "", "type mismatch in argument 1: expected String, got P"},
		{"bare interface with two parameters", `interface Two[T, U]:
    lt(o: T): Bool
    get(): U
struct P:
    def lt(o: P) -> Bool: true
    def get() -> Int: 1
struct S[T]:
    v: T
    def m[T: Two, U](a: T, u: U) -> Bool: a.lt(a)
print S(1).m(P(), 1)
`, "", "type mismatch in argument 1: expected Int, got P"},
		{"inner value as the outer type", `struct Box[T]:
    v: T
def appl[A, B](x: A, &blk: (A) -> B) -> B: blk(x)
def f[T](x: T, bx: Box):
    def g[T](y: T) -> T:
        appl(bx) do |b|:
            b.v
    n: Int = g(1)
    print n, " ", n is Int, "\n"
f("s", Box("s"))
`, "s false", ""},
		{"own bare name as the result type", `struct N[T]:
    v: T
    def m[T](y: T) -> N: N(y)
print N(1).m(5).v, "\n"
`, "5", ""},
		{"Comparable in a union", `struct S2[T]:
    v: T
    def m[U: Comparable | Nil](a: U) -> Int: 1
print S2(1).m(3), S2("s").m(3), "\n"
`, "", "type Int does not satisfy constraint Comparable[String] | Nil for type parameter U"},
		{"bare name elsewhere", `struct Box[T]:
    v: T
def other(b: Box) -> Int: 1
def f[T](x: T):
    def g[T](y: T) -> T: x
    g(1)
n: Int = f("s")
print n, " ", n is Int, "\n"
`, "s false", ""},
	}
	for _, tt := range tests {
		out, typeErr, runErr := runNested(t, tt.src)
		msg := ""
		if typeErr != nil {
			msg = typeErr.Error()
		}
		if runErr != nil || strings.TrimSpace(out) != tt.out || !strings.Contains(msg, tt.typeErr) || (tt.typeErr == "") != (typeErr == nil) {
			t.Errorf("%s: got %q, type error %v, run error %v; want %q, type error %q", tt.name, out, typeErr, runErr, tt.out, tt.typeErr)
		}
	}
}

// A module imported inside a block is seen after the enclosing parameters have
// got their names, so a program that does so renames none.
func TestEvalSharedParamsOfNestedImport(t *testing.T) {
	const lib = "struct Box[T]:\n    v: T\ndef Get[T](b: Box, d: T) -> T: b.v\n"
	const src = `struct S[A]:
    a: A
    def m[T](x: T) -> T:
        import lib
        def h(b: lib::Box, d: T) -> T: b.v
        h(lib::Box(x), x)
n: Int = S("s").m(1)
print n, "\n"
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lib.les"), []byte(lib), 0o600); err != nil {
		t.Fatal(err)
	}
	prog := parser.NewParser(lexer.NewLexer(src)).ParseProgram()
	inf := types.NewInferencer()
	inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
}

// A generic type without arguments inside a module counts for its importers.
func TestEvalSharedParamsOfModule(t *testing.T) {
	const box = "struct Box[T]:\n    v: T\n"
	const src = "import lib\ndef f[T](x: T):\n    def g[T](y: T) -> T: x\n    g(1)\nn: Int = f(\"s\")\n"
	tests := []struct {
		name, lib, extra string
		rejected         bool
	}{
		{"none", box, "", true},
		{"in the module", box + "def Get[T](b: Box, d: T) -> T: b.v\n", "", false},
		{"in the program", box, "def h(b: lib::Box): 1\n", false},
	}
	for _, tt := range tests {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "lib.les"), []byte(tt.lib), 0o600); err != nil {
			t.Fatal(err)
		}
		inf := types.NewInferencer()
		inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
		err := inf.InferProgram(parser.NewParser(lexer.NewLexer(src + tt.extra)).ParseProgram())
		if (err != nil) != tt.rejected {
			t.Errorf("%s: type error %v", tt.name, err)
		}
	}
}
