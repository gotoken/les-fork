package eval

import (
	"strings"
	"testing"
)

// Checking a type against an interface that refers to itself used to recurse
// until the Go stack overflowed, which ends the process. Each program runs in
// its own process, by way of inDictKeyChild.
func TestRecursiveInterface(t *testing.T) {
	const shape = `interface Shape:
    Next(): Shape | Nil
struct Sq:
    def Next() -> Shape | Nil: nil
`
	const self = `interface Eq:
    Same(o: Self): Bool
interface H:
    Get(): Eq
`
	const holder = self + "def f"
	const wrapped = `interface Show2:
    Show(): String
interface Holder:
    Get(): Show2
struct Box[T]:
    v: T
    def Show() -> String: "b"
struct S:
`
	nested := strings.Repeat("Box[", 17) + "Int" + strings.Repeat("]", 17)
	tuple := func(depth int) string {
		return strings.Repeat("(", depth) + "Int" + strings.Repeat(",)", depth)
	}
	const text = `interface Text:
    Inspect(): String
interface Holder:
    Get(): Text
`
	// long returns a struct whose Get returns a tuple of n elements.
	long := func(n int) string {
		elems := func(elem string) string { return "(" + strings.Repeat(elem+", ", n) + ")" }
		return "struct S:\n    def Get() -> " + elems("Int") + ": " + elems("1") + "\n"
	}
	// union returns a union of n different tuple types.
	union := func(n int) string {
		members := make([]string, n)
		for i := range members {
			members[i] = tuple(i + 1)
		}
		return strings.Join(members, " | ")
	}
	const generic = `interface L[T]:
    Next(): L[T] | Nil
    Val(): T
struct N[T]:
    v: T
    def Next() -> L[T] | Nil: nil
    def Val() -> T: v
`
	tests := []struct {
		name, code string
		out        string
		err        string // substring of the error, if the program is rejected
		repeat     int    // runs, for a result that could depend on map order
	}{
		{name: "declaration only", code: shape + `print "ok"`, out: "ok"},
		{name: "assignment", code: shape + "s: Shape = Sq()\nprint \"ok\"", out: "ok"},
		{name: "constructor only", code: shape + "s = Sq()\nprint \"ok\"", out: "ok"},
		{name: "argument", code: shape + "def f(x: Shape): \"ok\"\nprint f(Sq())", out: "ok"},
		{name: "is", code: shape + `print Sq() is Shape, 1 is Shape`, out: "truefalse"},
		{name: "match", code: shape + `def f(x: Shape | Int):
    match x:
        case Shape:
            "shape"
        case _:
            "int"
print f(Sq()), f(1)`, out: "shapeint"},
		{name: "plain return", code: `interface Shape:
    Next(): Shape
struct Sq:
    def Next() -> Shape: self
s: Shape = Sq()
print "ok"`, out: "ok"},
		{name: "in tuple", code: `interface Shape:
    Next(): (Shape, ...)
struct Sq:
    def Next() -> (Shape, ...): ()
s: Shape = Sq()
print "ok"`, out: "ok"},
		{name: "type argument", code: `struct Node[T]:
    v: T
interface Shape:
    Next(): Node[Shape] | Nil
struct Sq:
    def Next() -> Node[Shape] | Nil: nil
s: Shape = Sq()
print "ok"`, out: "ok"},
		{name: "dict and function types", code: `interface F:
    Apply(f: (F) -> F): {String: F}
struct S:
    def Apply(f: (S) -> F) -> {String: S}: {"a": self}
s: F = S()
print S() is F`, out: "true"},
		{name: "block parameter", code: `interface It:
    Each(&f: (It) -> Int): Int
    Kind(): String
struct S:
    def Each(&f: (It) -> Int) -> Int: f(self)
print S() is It`, err: "expected It, got S"},
		{name: "struct returns itself", code: `interface Shape:
    Next(): Shape | Nil
struct Sq:
    def Next() -> Sq | Nil: nil
s: Shape = Sq()
print Sq() is Shape`, out: "true"},
		{name: "wrong return type", code: `interface Shape:
    Next(): Shape | Nil
struct Sq:
    def Next() -> Int: 1
s: Shape = Sq()`, err: "expected Shape, got Sq"},
		{name: "mismatch one level down", code: `interface Shape:
    Next(): Shape | Nil
struct Bad:
    def Next() -> Int: 1
struct Sq:
    def Next() -> Bad: Bad()
s: Shape = Sq()`, err: "expected Shape, got Sq"},
		{name: "mismatch one level down at run time", code: `interface Shape:
    Next(): Shape | Nil
struct Bad:
    def Next() -> Int: 1
struct Sq:
    def Next() -> Bad: Bad()
print Sq() is Shape`, out: "false"},
		{name: "interface to interface", code: `interface A:
    Next(): A | Nil
interface C:
    Next(): C | Nil
    More(): Int
def ca(x: C) -> A: x
print "ok"`, out: "ok"},
		{name: "interface to interface mismatch", code: `interface A:
    Next(): A | Nil
interface C:
    Next(): C | Nil
    More(): Int
def ac(x: A) -> C: x`, err: "expected C, got A"},
		{name: "constraint", code: `interface L:
    Next(): L | Nil
struct S:
    def Next() -> S | Nil: nil
def f[T: L](x: T) -> L: x
print f(S()) is L`, out: "true"},
		{name: "constraint mismatch", code: `interface L:
    Next(): L | Nil
struct Bad:
    def Next() -> Int: 1
struct Box[T: L]:
    v: T
b = Box(Bad())`, err: "type Bad does not satisfy constraint L"},
		{name: "generic", code: generic + `s: L[Int] = N(1)
print N(1) is L[Int], N(1) is L[String]`, out: "truefalse"},
		{name: "mutual through generics", code: `interface A[T]:
    Get(): T | Nil
interface B:
    A(): A[B] | Nil
struct Y:
    def Get() -> B | Nil: nil
struct X:
    def A() -> Y | Nil: nil
b: B = X()
print "ok"`, out: "ok"},
		{name: "embedded with Self", code: `interface Base:
    Same(o: Self): Bool
interface Shape:
    Base
    Next(): Shape | Nil
struct Sq:
    def Next() -> Sq | Nil: nil
    def Same(o: Sq) -> Bool: true
def f(x: Shape) -> Base: x
s: Shape = Sq()
print Sq() is Shape`, out: "true"},
		{name: "local interfaces with one name", code: `def f():
    interface I:
        Next(): I | Nil
        A(): Int
    struct S:
        def Next() -> S | Nil: nil
        def A() -> Int: 1
    x: I = S()
    x.A()
def g():
    interface I:
        Next(): I | Nil
        B(): Int
    struct S:
        def Next() -> S | Nil: nil
        def B() -> Int: 2
    x: I = S()
    x.B()
print f(), g()`, out: "12"},
		{name: "Self argument asks the same question", code: `interface Eq:
    Same(o: Self): Bool
struct S:
    def Same(o: Eq) -> Bool: true
def f(x: Eq): "ok"
print f(S())`, out: "ok"},

		// Types that would grow forever.
		{name: "growing type arguments", code: `interface J[T, U]:
    F(x: U): Int
interface I:
    F(x: J[Self, I]): Int
struct S:
    def F(x: I) -> Int: 1
s: I = S()`, err: "expected I, got S"},
		{name: "growing tuple by Append", code: `interface A:
    Append(x: Int): A
x: A = (1, 2)`, err: "expected A, got (Int, Int)"},
		{name: "growing tuple by Prepend", code: `interface A:
    Prepend(x: Int): A
def f(a: (Int, ...)) -> A: a`, err: "expected A, got (Int, ...)"},
		{name: "tuple that does not grow", code: `interface A:
    Append(x: Int): A
def f(a: (Int, ...)) -> A: a
print "ok"`, out: "ok"},

		{name: "growing several type arguments", code: `interface J[T0, T1, T2, U]:
    F(x: U): Int
interface I:
    F(x: J[Self, Self, Self, I]): Int
struct S:
    def F(x: I) -> Int: 1
s: I = S()`, err: "expected I, got S"},
		{name: "growing dict types", code: `interface I:
    Has(k: {I: Self}): Bool
struct S:
    def Has(k: I) -> Bool: true
s: I = S()`, err: "expected I, got S"},
		{name: "growing dict types at run time", code: `interface I:
    Has(k: {I: Self}): Bool
struct S:
    def Has(k: I) -> Bool: true
print S() is I`, out: "false"},

		// Large types that are written in the program do not grow.
		{name: "deeply nested type arguments", code: wrapped +
			"    def Get() -> " + nested + ": self.Get()\nh: Holder = S()\nprint \"ok\"", out: "ok"},
		{name: "nested tuples in either method order", code: `interface A:
    Filter(f: (Nil) -> Bool): (A | Int, ...)
interface A2:
    Reverse(): (A2 | Int, ...)
interface B:
    Len(): Int
interface R:
    Long(): A2 | B
    Short(): A2
struct S:
    def Long() -> ` + tuple(22) + `: self.Long()
    def Short() -> ` + tuple(14) + `: self.Short()
def f(s: S) -> R: s
print "ok"`, out: "ok", repeat: 40},
		{name: "long tuple", code: text + long(33) + "h: Holder = S()\nprint \"ok\"", out: "ok"},
		{name: "very long tuple", code: text + long(200) + "h: Holder = S()\nprint \"ok\"", out: "ok"},
		{name: "long tuple of a built-in method", code: text + `interface Op:
    Append(x: Int): Text
interface H:
    Get(): Op
` + long(40) + "h: H = S()\nprint \"ok\"", out: "ok"},
		{name: "long tuple in a generic struct", code: text + `struct Row[T]:
    v: T
    def Get() -> (` + strings.Repeat("T, ", 40) + `): (` + strings.Repeat("v, ", 40) + `)
h: Holder = Row(1)
print "ok"`, out: "ok"},
		{name: "wide union", code: text + "struct S:\n    def Get() -> " + union(20) + ": (1,)\n" +
			"h: Holder = S()\nprint \"ok\"", out: "ok"},
		{name: "long tuple with Self in a parameter", code: text + `interface H:
    Put(x: (Self, ` + strings.Repeat("Int, ", 40) + `)): Int
struct S:
    def Put(x: Text) -> Int: 1
h: H = S()
print "ok"`, out: "ok"},
		{name: "long tuple of a default type argument", code: text + `interface P[T = Self]:
    Put(x: (` + strings.Repeat("T, ", 40) + `)): Int
struct S:
    def Put(x: Text) -> Int: 1
h: P = S()
print "ok"`, out: "ok"},
		{name: "long tuple through two built-in methods", code: text + `interface Op:
    Append(x: Int): Text
interface Op2:
    Append(x: Int): Op
interface H:
    Get(): Op2
` + long(40) + "h: H = S()\nprint \"ok\"", out: "ok"},
		{name: "growing types beside a long tuple", code: `interface J[T, U]:
    F(x: U): Int
    G(x: U): Int
interface I:
    F(x: J[Self, I]): Int
struct S:
    def F(x: I) -> Int: 1
    def W(x: (` + strings.Repeat("Int, ", 300) + `)) -> Int: 1
s: I = S()`, err: "expected I, got S"},

		// Self in a mentioned interface is that interface's own receiver.
		{name: "Self in another interface", code: `interface A:
    M(x: Self | Nil): Self
interface B:
    M(x: A): A | Nil
interface C:
    M(x: B): A
def f(x: B) -> C: x`, err: "expected C, got B"},
		{name: "mentioned Self is not the outer receiver", code: self + `struct T:
    def Same(o: T) -> Bool: true
struct S:
    def Get() -> T: T()
h: H = S()
print S() is H`, out: "true"},
		{name: "mentioned Self does not accept the outer receiver", code: self + `struct T[X]:
    def Same(o: X) -> Bool: true
struct S:
    def Get() -> T[S]: T[S]()
h: H = S()`, err: "expected H, got S"},
		{name: "mentioned Self does not accept the outer receiver at run time", code: self + `struct T[X]:
    def Same(o: X) -> Bool: true
struct S:
    def Get() -> T[S]: T[S]()
print S() is H`, out: "false"},

		// The receiver of a method called on a returned interface is what
		// was returned, not what returned it.
		{name: "call with the returned value", code: holder +
			"(h: H) -> Bool: h.Get().Same(h.Get())\nprint \"ok\"", out: "ok"},
		{name: "call with another value of the returned type", code: holder +
			"(h: H, e: Eq) -> Bool: h.Get().Same(e)\nprint \"ok\"", out: "ok"},
		{name: "call with the outer receiver", code: holder +
			"(h: H) -> Bool: h.Get().Same(h)", err: "expected Eq, got H"},
		{name: "constrained call with the returned value", code: holder +
			"[T: H](h: T) -> Bool: h.Get().Same(h.Get())\nprint \"ok\"", out: "ok"},
		{name: "constrained call with the outer receiver", code: holder +
			"[T: H](h: T) -> Bool: h.Get().Same(h)", err: "expected Eq, got T"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !inDictKeyChild(t) {
				return
			}
			out, err := runLesChecked(tt.code)
			for i := 1; i < tt.repeat && err == nil && out == tt.out; i++ {
				out, err = runLesChecked(tt.code)
			}
			switch {
			case tt.err != "":
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("got output %q, error %.300v; want error %q", out, err, tt.err)
				}
			case err != nil:
				t.Fatalf("run failed: %.300v", err)
			case out != tt.out:
				t.Fatalf("got %q, want %q", out, tt.out)
			}
		})
	}
}
