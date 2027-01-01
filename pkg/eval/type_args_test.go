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
			name:      "type declared in a branch",
			src:       "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\nstruct T:\n    P: Int = 1\ndef F(r, c: Bool, n):\n    if c:\n        struct T:\n            Q: Int = 1\n        print r is I[T], r is R[T], T().Q\n    match n:\n        case Int:\n            struct T:\n                Q: Int = 1\n            print r is I[T]\n        case _: nil\n    print r is I[T], r is R[T], r.w is T, T().P\nF(R(T()), true, 1)\nF(R(T()), false, \"a\")\n",
			want:      "false false 1 false true true true 1 true true true 1",
			unchecked: "true true 1 true true true true 1 true true true 1",
		},
		{
			name: "type parameter hidden in a branch",
			src:  "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\ndef F[A](x, a: A, c: Bool):\n    if c:\n        struct A:\n            Q: Int = 1\n        print x is I[A]\n    print x is I[A], x is R[A]\nF(R(1), 1, true)\nF(R(1), 1, false)\n",
			want: "false true true true true",
		},
		{
			name:      "type declared in a loop",
			src:       "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\nstruct T:\n    P: Int = 1\ndef F[A](r, a: A):\n    i = 0\n    for i < 2:\n        print r is I[T], r is I[A], T().P\n        struct T:\n            Q: Int = 1\n        struct A:\n            Q: Int = 1\n        print r is I[T], r is I[A], T().Q\n        i = (i + 1)!\n    print r is I[T], r is I[A], T().Q\nF(R(T()), T())\n",
			want:      "true true 1 false false 1 true true 1 false false 1 false false 1",
			unchecked: "true true 1 true false 1 true true 1 true false 1 true false 1",
		},
		{
			name:      "test made before the declaration",
			src:       "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\nstruct T:\n    P: Int = 1\ndef F(r):\n    n = 1\n    early = (r is I[T], 0)\n    def g(x): x is I[T]\n    h = |x|: x is R[T]\n    def make(): T()\n    struct T:\n        Q: Int = 1\n    late = |x|: x is I[T]\n    n = (n + 1)!\n    print early[0], g(r), h(r), make().P, late(r), late(R(T())), g(R(T())), n\n    (late, 0)\nprint F(R(T()))[0](R(T()))\n",
			want:      "true true true 1 false true false 2 false",
			unchecked: "true true true 1 true true true 2 true",
		},
		{
			name: "types of one name in sibling blocks",
			src:  "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\ndef F(c: Bool):\n    if c:\n        struct T:\n            P: Int = 1\n        r = R(T())\n        print r is I[T], T().P\n        |x|: x is I[T]\n    else:\n        struct T:\n            Q: Int = 1\n        r = R(T())\n        print r is I[T], T().Q\n        |x|: x is I[T]\nF(true)\nF(false)\n",
			want: "true 1 true 1",
		},
		{
			name: "variables set after a hiding declaration",
			src:  "struct T:\n    P: Int = 1\ndef F(c: Bool):\n    n = 1\n    if c:\n        struct T:\n            Q: Int = 1\n        n = (n + T().Q)!\n        def add(k: Int) -> Int: k + n\n        print add(1)\n    struct T:\n        R: Int = 5\n    m = n + T().R\n    (p, q) = (m, n)\n    print n, m, p, q\nF(true)\nF(false)\n",
			want: "3 2 7 7 2 1 6 6 1",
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

// The scope of a type declaration that hides another type holds only types:
// what else is declared after it in the block is still there after the block.
func TestDeclarationsAfterHidingType(t *testing.T) {
	const (
		fileT = "struct T:\n    P: Int = 1\n"
		hide  = fileT + "def F():\n    if true:\n        struct T:\n            Q: Int = 2\n"
	)
	for _, tc := range []struct {
		name          string
		src           string
		want          string
		uncheckedOnly bool // type inference rejects it
	}{
		{name: "import", src: hide + "        import \"lib/n\"\n        print T().Q, n::Hi()\n    print T().P, n::Hi()\nF()\n", want: "2515"},
		{name: "import with alias", src: hide + "        import \"lib/n\" as k\n        print T().Q, k::Hi()\n    print T().P, k::Hi()\nF()\n", want: "2515"},
		{name: "import at top level", src: fileT + "if true:\n    struct T:\n        Q: Int = 2\n    import \"lib/n\"\n    print T().Q\nprint T().P, n::Hi()\n", want: "215"},
		{name: "import in a loop", src: fileT + "def F():\n    i = 0\n    for i < 2:\n        struct T:\n            Q: Int = 2\n        import \"lib/n\"\n        i = (i + 1)!\n    print T().Q, n::Hi()\nF()\n", want: "25"},
		{name: "value of the type under its name", src: hide + "        T = T()\n        print T.Q\nF()\n", want: "2"},
		{name: "value made by a function under the name of its type", src: hide + "        def mk(): T()\n        T = mk()\n        print T.Q\nF()\n", want: "2"},
		{name: "function made before a loop that declares the type", src: fileT + "def F():\n    def old(): T().P\n    for true:\n        struct T:\n            Q: Int = 2\n        break\n    print old(), T().Q\nF()\n", want: "12"},
		{name: "type around the block and a value under its name", src: "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\n" + fileT + "def F():\n    struct T:\n        Q: Int = 2\n    r = R(T())\n    if true:\n        struct T:\n            S: Int = 3\n        T = T()\n        print T.S\n    print r is I[T], r is R[T], r.w is T, R(r.w) is I[T]\nF()\n", want: "3truetruetruetrue"},
		{name: "type of a loop and a value under its name", src: "interface I[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\n" + fileT + "def F():\n    for true:\n        struct T:\n            Q: Int = 2\n        r = R(T())\n        T = T()\n        break\n    print r is I[T], r is R[T], R(1) is I[T]\nF()\n", want: "truetruefalse"},
		{name: "variable around the block", src: "def F():\n    T = 6\n    if true:\n        struct T:\n            Q: Int = 2\n        print T().Q\n    print T\nF()\n", want: "26"},
		{name: "variable", src: hide + "        T = 5\n        print T\n    print T\nF()\n", want: "55", uncheckedOnly: true},
		{name: "variable using the type", src: hide + "        T = (T(), T().Q)\n        print T[1]\n    print T[1]\nF()\n", want: "22", uncheckedOnly: true},
		{name: "unpacked variable", src: hide + "        (T, x) = (5, 6)\n        print T\n    print T, x\nF()\n", want: "556", uncheckedOnly: true},
		{name: "function", src: hide + "        def T(): 5\n        print T()\n    print T()\nF()\n", want: "55", uncheckedOnly: true},
		{name: "variable over two hidden types", src: fileT + "def F():\n    struct T:\n        Q: Int = 2\n    if true:\n        struct T:\n            S: Int = 3\n        T = 5\n    print T\nF()\n", want: "5", uncheckedOnly: true},
		{name: "type that hides nothing", src: "struct G:\n    def G(self) -> Int: 1\n" + hide + "        struct V:\n            R: Int = 3\n        interface W:\n            def G(self): Int\n    print V().R, 1 is W, G() is W, T().P\nF()\n", want: "3falsetrue1", uncheckedOnly: true},
	} {
		for _, mode := range runModes {
			if mode.checked && tc.uncheckedOnly {
				continue
			}
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				writeFiles(t, map[string]string{"lib/n.les": "def Hi() -> Int: 5\n"})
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
