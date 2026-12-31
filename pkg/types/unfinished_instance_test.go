package types

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstanceMadeInsideItsDeclaration(t *testing.T) {
	const box = "struct Box[T]:\n    v: T\n"
	tests := []struct{ name, src, want string }{
		{"field of the same type", `struct Node[T]:
    v: T
    next: Node[T]
    def init(v: T, n: Node[T]):
        self.next = n
        self.next = self
        self.v = v
def f(n: Node[Int]) -> Int: n.next.next.v
`, ""},
		{"wrong type", `struct Node[T]:
    v: T
    next: Node[T]
    def init(v: T):
        self.next = v
`, "cannot assign type T to field 'next' of type Node[T]"},
		{"nested in other types", box + `struct N[T]:
    a: Box[(N[Int], {String: (Int) -> N[String]})]
    v: T
    def f() -> Int: self.a.v[0].v
    def g() -> String: self.a.v[1]["k"](1).v
`, ""},
		{"swapped parameters", `struct P[A, B]:
    s: P[B, A]
    a: A
    def f() -> A: self.s.s.a
    def g() -> B: self.s.a
`, ""},
		{"later method", `struct N[T]:
    n: N[Int]
    v: T
    def f() -> Int: self.n.g()
    def g() -> T: self.v
`, ""},
		{"inferred return type", `struct N[T]:
    n: N[Int]
    v: T
    def g(): self.v
    def f() -> String: self.n.g()
`, "expected String, got Int"},
		{"inferred return type of an operator", `struct N[T]:
    n: N[Int]
    v: T
    def -(): self.v
    def -(o: Int): self.v
    def f() -> String: self.n - 1
`, "expected String, got Int"},
		{"constructor", `struct N[T]:
    n: N[Int] | Nil
    v: T
    def f(): N[Int](nil, "s")
`, "expected Int, got String"},
		{"local declaration", `def f() -> Int:
    struct N[T]:
        n: N[Int]
        v: T
        def g() -> Int: self.n.v
    1
`, ""},
		{"interface", box + `interface L[T]:
    Next(): Box[L[Int]] | Nil
    Val(): T
struct S:
    def Next() -> Box[L[Int]] | Nil: nil
    def Val() -> Int: 1
def f(b: Box[L[Int]]) -> Int: b.v.Val()
f(Box[L[Int]](S()))
`, ""},
		{"interface with a missing method", box + `interface L[T]:
    Next(): Box[L[Int]] | Nil
    Val(): T
struct S:
    def Next() -> Box[L[Int]] | Nil: nil
Box[L[Int]](S())
`, "expected L[Int], got S"},
		{"without type arguments", `struct Node:
    next: Node | Nil = nil
    def init():
        self.next = self
`, ""},
		{"other arguments", box + `struct N[T]:
    a: N[String] | Nil
    b: N[Box[T]] | Nil
    v: T
    def f():
        match self.a:
            case Nil: ""
            case _:
                s: String = "x"
                s
`, ""},
		{"references through each other", box + `struct N[T]:
    b: Box[N[T]] | Nil
    v: T
    def f() -> T:
        match self.b:
            case Nil: self.v
            case _: self.v
    def g(x: Box[N[T]]) -> T: x.v.f()
    def h(x: Box[N[T]]) -> T: x.v.v
`, ""},
		{"embedded struct", `struct Base[T]:
    other: T | Nil = nil
struct N[T]:
    Base[N[T]]
    v: T
    def g() -> Bool: self.other is Nil
    def h() -> Bool: self.Base.other is Nil
`, ""},
		{"type parameter in a union", `struct N[T]:
    v: T
    def g() -> N[T | Nil]: N[T | Nil](self.v)
`, ""},
		{"inferred return type that never ends", `struct N[T]:
    n: N[Int] | Nil
    v: T
    def wrap(): N(nil, self)
    def f() -> Int: 1
`, ""},
		{"operator with an inferred return type", `struct N[T]:
    n: N[Int]
    v: T
    def -() -> String: "s"
    def -(o: Int): self.v
interface M:
    -(o: Int): String
def use(m: M): 1
def f(x: N): use(x.n)
`, "expected M, got N[Int]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkSource(NewInferencer(), tt.src)
			if tt.want == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}

// A declaration whose instances never end stays accepted if unused.
func TestDeclarationThatExpandsForever(t *testing.T) {
	for _, src := range []string{
		`struct N[T]:
    v: T
    n: N[N[T]]
    def f() -> T: self.v
`, `struct N[A, B]:
    v: A
    n: N[B, (A, A)]
    def f() -> A: self.v
`, `struct N[T]:
    v: T
    def wrap(): N(self)
    def f() -> T: self.v
`, `struct A[T]:
    v: T
    def f():
        struct B[U]:
            u: U
            a: A[B[U]] | Nil
        B(self.v, nil)
`, `interface L[T]:
    Next(): L[L[T]] | Nil
`, `struct N[T]:
    n: N[N[T]]
    v: T
    def init(v: T):
        self
`, `struct Ph[X]:
    a: Int
struct N[T]:
    p: Ph[N[N[T]]]
    v: T
    def init(a: T):
        self
`, `struct N[T]:
    v: T
    q: N[Int] | Nil
    def -():
        N(self, nil)
    def -(k: Int): 1
`,
	} {
		if err := checkSource(NewInferencer(), src); err != nil {
			t.Errorf("%v in\n%s", err, src)
		}
	}
}

func TestExpansion(t *testing.T) {
	for args, want := range map[string]bool{
		"A, B":           false,
		"B, A":           false,
		"(Int, Int), B":  false,
		"Int, (A, A)":    false,
		"A | Nil, B":     false,
		"(A, Int), B":    true,
		"B, (A, Int)":    true,
		"N[A, B], B":     true,
		"A | (A, A), B":  true,
		"(B, B), String": false,
	} {
		inf := NewInferencer()
		if err := checkSource(inf, "struct N[A, B]:\n    n: N["+args+"]\n"); err != nil {
			t.Fatal(err)
		}
		n, _ := inf.Scope().Lookup("N")
		if got := newExpansion(n, n.(*StructType).TypeParams).endless(); got != want {
			t.Errorf("N[%s]: got %v, want %v", args, got, want)
		}
	}
}

func TestInstanceMadeInsideItsDeclarationInModule(t *testing.T) {
	dir := t.TempDir()
	src := `struct Node[T]:
    v: T
    next: Node[T]
    def init(v: T):
        self.v = v
        self.next = self
`
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	inf := NewInferencer()
	inf.SetModuleLoader(NewFileModuleLoader(dir).Load)
	if err := checkSource(inf, "import m\nx: Int = m::Node(1).next.next.v\n"); err != nil {
		t.Error(err)
	}
}
