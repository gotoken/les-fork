package eval

import (
	"strings"
	"testing"
)

// A type argument keeps the type that it meant where it was written, however
// it reaches a test and whatever its name means there.
func TestTypeArgumentsKeepTheirMeaning(t *testing.T) {
	const hide = "def f():\n    struct T:\n        def B() -> Int: 1\n"
	for _, tc := range []struct {
		name      string
		files     map[string]string
		src       string
		want      string
		unchecked string // if types of the same name are not told apart
	}{
		{
			name:      "parameter next to a name of the file",
			src:       "struct T:\n    def A() -> Int: 1\ndef F[A](x, a: A):\n    print x is Indexable[Int, (A, T)], x is Indexable[Int, (A, A)]\n" + hide + "    t = (T(), T())\n    F((t, t), T())\nf()\n",
			want:      "false true",
			unchecked: "true true",
		},
		{
			name:      "Self next to a name of the file",
			src:       "struct T:\n    def A() -> Int: 1\nstruct Box[V]:\n    v: V\n    def F(x):\n        print x is Indexable[Int, (Self, T)], x is Indexable[Int, (Self, V)]\n" + hide + "    b = Box(T())\n    t = (b, T())\n    b.F((t, t))\nf()\n",
			want:      "false true",
			unchecked: "true true",
		},
		{
			name:  "type that the testing code cannot see",
			files: map[string]string{"m.les": "struct T:\n    a: Int\nstruct U:\n    def G(a: T) -> Int: 1\ninterface I[A]:\n    def G(a: T): A\n"},
			src:   "import m\nstruct T:\n    z: Int\ndef f[A](v, a: A):\n    print v is m::I[A]\ndef c():\n    struct L:\n        a: Int\n    f(m::U(), L(1))\n    f(m::U(), 1)\nc()\n",
			want:  "false true",
		},
		{
			name:      "name that the function's module also has",
			files:     map[string]string{"m.les": "struct T:\n    a: Int = 1\nstruct S:\n    def Get() -> T: T()\ninterface I[A]:\n    def Get(): A\ndef F[A](v, a: A): v is I[A]\n"},
			src:       "import m\nstruct T:\n    b: Int = 1\nstruct R:\n    def Get() -> T: T()\nprint m::F(R(), T()), m::F(m::S(), T()), m::F(m::S(), m::T()), m::F[T](R(), T()), m::F[T](m::S(), T()), m::F[m::T](m::S(), m::T())\n",
			want:      "true false true true false true",
			unchecked: "true true true true true true",
		},
		{
			name:      "passed on to another function",
			src:       "struct T:\n    def A() -> Int: 1\ninterface G[X]:\n    def Get(): X\nstruct R[V]:\n    w: V\n    def Get() -> V: w\ndef inner[X](v, x: X): v is G[X]\ndef outer[A](v, a: A):\n    struct T:\n        def C() -> Int: 1\n    print inner[A](v, a), inner(v, a), inner[(A, A)](v, (a, a)), inner[T](v, T())\n" + hide + "    outer(R(T()), T())\nf()\n",
			want:      "true true false false",
			unchecked: "true true false true",
		},
		{
			name:      "default",
			src:       "struct T:\n    def A() -> Int: 1\nstruct U:\n    P: Int = 1\ndef F[A, B = (A, T)](x, a: A):\n    struct T:\n        def C() -> Int: 1\n    print x is Indexable[Int, B]\ndef g(u):\n    struct T:\n        def B() -> Int: 1\n    F[U]((u, u), U())\n    F[U](((U(), T()), (U(), T())), U())\ng((U(), T()))\n",
			want:      "true false",
			unchecked: "true true",
		},
		{
			name:      "default of an interface and of a struct",
			src:       "struct T:\n    P: Int = 1\nstruct U:\n    P: Int = 1\nstruct P[A, B = T]:\n    a: A\n    b: B\ndef f():\n    struct T:\n        Q: Int = 1\n    dyn = |v|: v is P[U]\n    dyn(P(U(), T()))\nprint f(), P(U(), T()) is P[U]\n",
			want:      "false true",
			unchecked: "true true",
		},
		{
			name:      "declared for an embedded struct",
			src:       "struct T:\n    def A() -> Int: 1\nstruct Base[X]:\n    x: X | Nil = nil\n    def Is(v): v is Indexable[Int, X]\nstruct D[V]:\n    Base[(V, T)]\n    v: V\n" + hide + "    t = (T(), T())\n    print D(v: T()).Is((t, t))\nf()\nprint D(v: T()).Is(((T(), T()), (T(), T())))\n",
			want:      "false true",
			unchecked: "true true",
		},
		{
			name:      "copied with changes",
			src:       "struct T:\n    def A() -> Int: 1\nstruct Box[V]:\n    v: V\n    n: Int = 1\n    def Is(x): x is Indexable[Int, V]\ndef g(b, x): Box(b, n: 2).Is(x)\n" + hide + "    print g(Box[T](T()), (T(), T()))\n    Box(T())\nb = f()\nprint g(b, (T(), T())), g(Box(T()), (T(), T()))\n",
			want:      "true false true",
			unchecked: "true true true",
		},
		{
			name:      "found from a field value",
			src:       "struct T:\n    def A() -> Int: 1\nstruct Box[V]:\n    v: V\n    def Is(x): x is Indexable[Int, V]\ndef dyn(v): v\ndef mk(x): Box(x!)\n" + hide + "    b = mk(dyn(T()))\n    print b.Is((T(), T()))\n    b\nx = f()\nprint mk(dyn(T())).Is((T(), T())), x.Is((T(), T())), mk({\"a\": (T(), 1)}).Is(({\"a\": (T(), 1)}, {\"b\": (T(), 2)}))\n",
			want:      "true true false true",
			unchecked: "true true true true",
		},
		{
			name: "parameter hidden by a local struct",
			src:  "struct U:\n    P: Int = 1\ndef F[A](x, a: A):\n    struct A:\n        Q: Int = 1\n    print x is Indexable[Int, A], (A(), A()) is Indexable[Int, A]\nF((U(), U()), U())\n",
			want: "false true",
		},
		{
			name: "partly unknown argument matches only itself",
			src:  "struct R[V]:\n    w: V\n    def IsSelf(self, x): x is Self\ndef mk(r): R((r.w, r.w))\ndef F[A, B](v, a: A, b: B): v is R[(A, B)]\nv = mk(R(1))\nprint v is R[(Int, String)], v is R[(Int, Int)], F(v, 1, \"a\"), R((1, \"a\")).IsSelf(v), v.IsSelf(R((1, \"a\"))), v.IsSelf(mk(R(2))), R(1).IsSelf(R(1))\n",
			want: "false false false false false true true",
		},
		{
			name: "embedded struct with an unknown argument",
			src:  "struct R[V]:\n    w: V\n    def IsSelf(self, x): x is Self\nstruct E[V]:\n    R[V]\n    k: Int = 1\ndef dyn(v): v\nprint E(w: 1).IsSelf(R(\"a\")), R(1).IsSelf(R(dyn(\"a\"))), R(dyn(1)).IsSelf(R(\"a\"))\n",
			want: "false false true",
		},
		{
			name: "function types with unknown parts",
			src:  "def dyn(v): v\ndef F[A](v, a: A): v is A\nf = |x: Int|: x\ng = |x|: dyn(x)\nprint F(f, g), F(g, f), F(f, f)\n",
			want: "false true true",
		},
		{
			name: "default that is Self",
			src:  "struct Q[X = Self]:\n    k: Int = 1\n    def Is(self, x): x is Q[X]\nstruct P[X = (Self, Int)]:\n    k: Int = 1\ninterface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\nprint Q().Is(Q()), Q() is Q[Q], Q() is Q, Q[Q]() is Q, Q[Q[Int]]() is Q[Q], Q[Int]().Is(Q()), P() is P[(P, Int)], P() is P[(Int, Int)], R(Q()) is R[Q[Q]], R(Q()) is I[Q[Q]], R(Q()) is I[Q[Int]]\n",
			want: "true true true true false false true false true true false",
		},
		{
			name: "value built lazily next to a struct with the name of a parameter",
			src:  "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\nstruct A:\n    z: Int = 1\ndef F[A](x, a: A):\n    t = (A().z, R(x) is I[A])\n    print t[0], t[1]\nF(1, 1)\n",
			want: "1 true",
		},
		{
			name: "struct with the name of a parameter of another declaration",
			src:  "struct S:\n    P: Int = 1\n    def H(self) -> S: self.H()\nstruct T:\n    P: Int = 1\ninterface I[A]:\n    def H(self): A\nstruct B[T]:\n    v: T\n    def H(self, a: I[T]) -> Int: 1\nprint S() is I[T], S() is I[S]\n",
			want: "false true",
		},
	} {
		for _, mode := range runModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				writeFiles(t, tc.files)
				want := tc.want
				if !mode.checked && tc.unchecked != "" {
					want = tc.unchecked
				}
				want = strings.NewReplacer(" ", "", "\n", "").Replace(want) // print adds none
				out, err := runFiles(t, tc.src, "", mode.checked)
				if out = strings.NewReplacer(" ", "", "\n", "").Replace(out); err != nil || out != want {
					t.Errorf("output %q, error %v; want %q", out, err, want)
				}
			})
		}
	}
}

// A variable with the name of a type takes its place, except in type
// annotations: there the name still means the type.
func TestVariableWithNameOfType(t *testing.T) {
	const (
		decls = "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\nstruct T:\n    P: Int = 1\n"
		local = decls + "def F():\n    struct T:\n        Q: Int = 2\n    r = R(T())\n"
		after = "r is I[T], r is R[T], r.w is T"
	)
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{name: "in a function", src: local + "    T = T()\n    print T.Q, " + after + "\nF()\n", want: "2truetruetrue"},
		{name: "at top level", src: decls + "r = R(T())\nT = T()\nprint T.P, " + after + "\n", want: "1truetruetrue"},
		{name: "type that no other declaration names", src: decls + "def F():\n    struct V:\n        Q: Int = 2\n    r = R(V())\n    V = V()\n    print V.Q, r is I[V], r is R[V], R(1) is I[V]\nF()\n", want: "2truetruefalse"},
		{name: "type with the name of a parameter", src: decls + "def F[A](x, a: A):\n    struct A:\n        Q: Int = 2\n    r = R(A())\n    A = A()\n    print r is I[A], x is A, R(x) is I[A]\nF(1, 1)\n", want: "truefalsefalse"},
	} {
		for _, mode := range runModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				out, err := runFiles(t, tc.src, "", mode.checked)
				if out = strings.NewReplacer(" ", "", "\n", "").Replace(out); err != nil || out != tc.want {
					t.Errorf("output %q, error %v; want %q", out, err, tc.want)
				}
			})
		}
	}
}

// A type argument that doubles with every call of a recursive function must be
// read only once for each call. Reading it again for each part that names the
// parameter takes hours at this depth.
func TestTypeArgumentGrowingWithRecursion(t *testing.T) {
	src := "struct R[V]:\n    w: V\ndef rec[A](a: A, n: Int) -> Int:\n    if n == 0:\n        return 1\n    rec((a, a), n - 1)\nprint rec(1, 18)\n"
	for _, mode := range runModes {
		t.Run(mode.name, func(t *testing.T) {
			if out, err := runFiles(t, src, "", mode.checked); err != nil || strings.TrimSpace(out) != "1" {
				t.Errorf("output %q, error %v; want 1", out, err)
			}
		})
	}
}
