package eval

import (
	"strings"
	"testing"
)

// Each type name in an interface means what it means where it was written: in
// the file or function that declares the interface, or where the type argument
// is given. The names visible to the code that tests a value do not matter.
func TestInterfaceSignatureScope(t *testing.T) {
	const (
		mod = "struct T:\n    A: Int = 1\nstruct S:\n    P: Int = 1\n    def Get(self) -> T: T()\n    def Put(self, v: T) -> Int: 1\nstruct N:\n    P: Int = 1\n    def Get(self) -> Int: 1\n    def Put(self, v: Int) -> Int: 1\n"
		own = "struct T:\n    Z: String\n"
	)
	for _, tc := range []struct {
		name      string
		files     map[string]string
		src       string
		want      string
		unchecked string // if types of the same name are not told apart
	}{
		{
			name:  "return type",
			files: map[string]string{"m.les": mod + "interface I:\n    def Get(self): T\n"},
			src:   "import m\n" + own + "print m::S() is m::I, m::N() is m::I\n",
			want:  "true false",
		},
		{
			name:  "parameter type",
			files: map[string]string{"m.les": mod + "interface I:\n    def Put(self, v: T): Int\n"},
			src:   "import m\n" + own + "print m::S() is m::I, m::N() is m::I\n",
			want:  "true false",
		},
		{
			name:  "match",
			files: map[string]string{"m.les": mod + "interface I:\n    def Get(self): T\n"},
			src:   "import m\n" + own + "def f(v):\n    match v:\n        case m::I: 1\n        case _: 2\nprint f(m::S()), f(m::N())\n",
			want:  "1 2",
		},
		{
			name:  "name the caller does not have",
			files: map[string]string{"m.les": mod + "interface I:\n    def Get(self): T\n"},
			src:   "import m\nprint m::S() is m::I, m::N() is m::I\n",
			want:  "true false",
		},
		{
			name: "qualified name the caller binds differently",
			files: map[string]string{
				"x.les":   "struct T:\n    A: Int = 1\n",
				"o/x.les": "struct T:\n    B: Int = 1\n",
				"m.les":   "import x\ninterface I:\n    def Get(self): x::T\nstruct S:\n    P: Int = 1\n    def Get(self) -> x::T: x::T()\n",
			},
			src:  "import m\nimport \"o/x\"\nstruct R:\n    P: Int = 1\n    def Get(self) -> x::T: x::T()\nprint m::S() is m::I, R() is m::I\n",
			want: "true false",
		},
		{
			name: "module the caller imports by another name",
			files: map[string]string{
				"x.les": "struct T:\n    A: Int = 1\n",
				"m.les": "import x\ninterface I:\n    def Get(self): x::T\n",
			},
			src:  "import m\nimport x as k\nstruct R:\n    P: Int = 1\n    def Get(self) -> k::T: k::T()\nstruct N:\n    P: Int = 1\n    def Get(self) -> Int: 1\nprint R() is m::I, N() is m::I\n",
			want: "true false",
		},
		{
			name:      "type argument of the caller",
			files:     map[string]string{"m.les": mod + "interface I[A]:\n    def Get(self): A\n    def Put(self, v: T): Int\n"},
			src:       "import m\n" + own + "struct R:\n    P: Int = 1\n    def Get(self) -> T: T(\"\")\n    def Put(self, v: m::T) -> Int: 1\nprint R() is m::I[T], R() is m::I[m::T], m::S() is m::I[m::T], m::S() is m::I[T], m::S() is m::I[Int]\n",
			want:      "true false true false false",
			unchecked: "true true true true false",
		},
		{
			name:  "default type argument",
			files: map[string]string{"m.les": mod + "interface I[A = T]:\n    def Get(self): A\n"},
			src:   "import m\n" + own + "print m::S() is m::I, m::N() is m::I\n",
			want:  "true false",
		},
		{
			name:  "constraint",
			files: map[string]string{"m.les": "interface C:\n    def Foo(self): Int\ninterface I[A: C]:\n    def Get(self): A\nstruct F:\n    P: Int = 1\n    def Foo(self) -> Int: 1\nstruct S:\n    P: Int = 1\n    def Get(self) -> F: F()\n"},
			src:   "import m\ninterface C:\n    def Bar(self): Int\nprint m::S() is m::I[m::F]\n",
			want:  "true",
		},
		{
			name:  "embedded interface",
			files: map[string]string{"m.les": mod + "interface b[A]:\n    def Get(self): A\ninterface I:\n    b[T]\n"},
			src:   "import m\n" + own + "print m::S() is m::I, m::N() is m::I\n",
			want:  "true false",
		},
		{
			name:  "Self",
			files: map[string]string{"m.les": "struct T:\n    A: Int = 1\n    def ==(self, o: T) -> Bool: true\n    def <(self, o: T) -> Bool: true\n    def Me(self) -> T: self\n"},
			src:   "import m\n" + own + "interface I:\n    def Me(self): Self\nprint m::T() is I, m::T() is Comparable\n",
			want:  "true true",
		},
		{
			name:      "local declarations",
			src:       "struct T:\n    A: Int = 1\nstruct R:\n    P: Int = 1\n    def Get(self) -> T: T()\ndef f(v):\n    struct T:\n        B: Int = 1\n    struct S:\n        P: Int = 1\n        def Get(self) -> T: T()\n    interface I:\n        def Get(self): T\n    interface G[A]:\n        def Get(self): A\n    print S() is I, S() is G[T], S() is G[Int], v is I\nf(R())\n",
			want:      "true true false false",
			unchecked: "true true false true",
		},
		{
			name:  "type argument of a struct value",
			files: map[string]string{"m.les": mod},
			src:   "import m\n" + own + "struct Box[A]:\n    V: A\n    def Get(self) -> A: self.V\ninterface I[A]:\n    def Get(self): A\ndef f(v): v is I[m::T]\nprint f(Box(m::T())), f(Box(1))\n",
			want:  "true false",
		},
		{
			name:  "interfaces of the same name as type arguments",
			files: map[string]string{"a.les": "interface I:\n    def Foo(self): Int\n", "b.les": "interface I:\n    def Bar(self): Int\n"},
			src:   "import a\nimport b\ninterface J[A]:\n    def Get(self): A\nstruct F:\n    P: Int = 1\n    def Foo(self) -> Int: 1\nstruct S:\n    P: Int = 1\n    def Get(self) -> F: F()\nprint S() is J[a::I], S() is J[b::I]\n",
			want:  "true false",
		},
		{
			name:  "interface that mentions itself",
			files: map[string]string{"m.les": "interface I:\n    def Next(self): I | Nil\nstruct S:\n    P: Int = 1\n    def Next(self) -> S | Nil: nil\nstruct N:\n    P: Int = 1\n    def Next(self) -> Int: 1\n"},
			src:   "import m\nprint m::S() is m::I, m::N() is m::I\n",
			want:  "true false",
		},
		{
			name: "local type argument that hides one of the file",
			src:  "interface I:\n    def A(self): Int\ndef f():\n    interface I:\n        def B(self): Int\n    struct S:\n        P: Int = 1\n        def B(self) -> Int: 2\n    x = (S(), S())\n    print x is Indexable[Int, I], x is Indexable[Int, Indexable[Int, I]]\nf()\n",
			want: "true false",
		},
		{
			name: "type argument of a function with a local type of that name",
			src:  "struct T:\n    A: Int = 1\nstruct R:\n    P: Int = 1\n    def Get(self) -> T: T()\ninterface G[V]:\n    def Get(self): V\ndef f[A](v, a: A):\n    struct T:\n        Z: String = \"\"\n    v is G[A]\nprint f[T](R(), T())\n",
			want: "true",
		},
		{
			name: "type argument naming a local type of the caller",
			src:  "interface G[V]:\n    def Get(self): V\nstruct GS[V]:\n    w: V\n    def Get(self) -> V: self.w\nstruct T:\n    A: Int = 1\ndef f[A](x, a: A): x is G[A]\ndef g():\n    struct T:\n        B: Int = 1\n    print f[T](GS(T()), T()), f(GS(T()), T())\ng()\n",
			want: "true true",
		},
		{
			name:  "Self of a tuple or dictionary of types with a hidden name",
			files: map[string]string{"m.les": "struct T:\n    A: Int = 1\ndef Pair() -> (T, T): (T(), T())\ndef Map() -> {String: T}: {\"a\": T()}\n"},
			src:   "import m\nstruct T:\n    B: String = \"\"\ndef f(v):\n    match v:\n        case Equatable: true\n        case _: false\nprint f(m::Pair()), f(m::Map()), (T(), T()) is Equatable\n",
			want:  "true true true",
		},
		{
			name: "Self of a tuple tested where the element name is hidden",
			src:  "struct T:\n    A: Int = 1\ninterface D:\n    def ==(self, o: (T, T)): Bool\ndef mk(): (T(), T())\ndef f(v):\n    struct T:\n        B: String = \"\"\n    print v is Equatable, v is D\nf(mk())\n",
			want: "true true",
		},
		{
			name: "Self of a tuple of evaluated structs",
			src:  "struct T:\n    A: Int = 1\nstruct U:\n    B: Int = 1\ninterface M[X: Indexable[Int, T] = Self]:\n    def Len(self): Int\ndef dyn(v): v\nx = (dyn(U()), dyn(U()))\ny = (dyn(T()), dyn(T()))\nz = {\"a\": dyn(U())}\nn = x[0].B + x[1].B + y[0].A + y[1].A + z[\"a\"].B\nprint n, \"\\n\"\nprint x is M, y is M, z is M\n",
			want: "5\nfalse true false",
		},
		{
			name: "Self of a function or constructor with a hidden name",
			src:  "struct T:\n    A: Int = 1\n    def init(self, a: Int = 1):\n        @A = a\ninterface K[X: (T) -> Int = Self]:\n    def Inspect(self): String\ninterface N[X: (Int) -> T = Self]:\n    def Inspect(self): String\ndef h(x: T) -> Int: 1\ndef f(v, w):\n    struct T:\n        B: Int = 1\n    print v is K, w is N\nf(h, T)\n",
			want: "true true",
		},
		{
			name: "Self of a generic struct",
			src:  "struct T:\n    P: Int = 1\nstruct Box[V]:\n    v: V\n    def Me(self) -> Self: self\n    def Ot(self, o: V) -> Self: self\ninterface I:\n    def Me(self): Self\ninterface J[X]:\n    def Ot(self, o: X): Self\ndef f(x):\n    print x is I, x is J[T], x is J[Int]\nf(Box(T()))\n",
			want: "true true false",
		},
		{
			name:      "type parameter as argument next to a hidden name",
			src:       "struct T:\n    def A(self) -> Int: 1\ndef F[A](x, a: A):\n    print x is Indexable[Int, T]\ndef f():\n    struct T:\n        def B(self) -> Int: 1\n    F((T(), T()), T())\nf()\n",
			want:      "false",
			unchecked: "true",
		},
		{
			name: "Self as a type argument next to a hidden name",
			src:  "struct T:\n    A: Int = 1\ninterface G[X]:\n    def Get(self): X\nstruct R[V]:\n    w: V\n    def Get(self) -> V: self.w\nstruct Box[V]:\n    v: V\n    def Is(self, x): x is G[Self]\ndef f():\n    struct T:\n        B: Int = 1\n    b = Box(T())\n    print b.Is(R(b)), b.Is(R[Box[T]](b))\nf()\n",
			want: "true true",
		},
		{
			name: "Self that is a generic function or constructor",
			src:  "interface C:\n    def Foo(self): Int\ninterface K[X: C = Self]:\n    def Inspect(self): String\nstruct G[A]:\n    a: A\ndef t(v): v is K\ndef id[A](x: A) -> A: x\nprint t(G), t(id), t((G, 1))\n",
			want: "false false false",
		},
		{
			name: "unresolved type parameter (preserved)",
			src:  "interface J[A]:\n    def Get(self): A\nstruct S:\n    P: Int = 1\n    def Get(self) -> Int: 1\ndef f(v): v is J\nprint f(S())\n",
			want: "true",
		},
	} {
		for _, mode := range runModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				writeFiles(t, tc.files)
				want := tc.want
				if !mode.checked && tc.unchecked != "" {
					want = tc.unchecked
				}
				want = strings.ReplaceAll(want, " ", "") // print adds none
				out, err := runFiles(t, tc.src, "", mode.checked)
				if err != nil || out != want {
					t.Fatalf("output %q, error %v; want %q", out, err, want)
				}
			})
		}
	}
}

// Without type inference for an input, the names are looked up when a value is
// tested, and one that is not found is not checked. This is kept.
func TestInterfaceOfLaterInput(t *testing.T) {
	ev := NewEvaluator()
	for _, src := range []string{"n = 1\n", "interface I:\n    def Get(self): T\nstruct T:\n    A: Int = 1\nstruct S:\n    P: Int = 1\n    def Get(self) -> T: T()\n"} {
		if _, err := ev.EvalProgram(parseMain(t, src)); err != nil {
			t.Fatal(err)
		}
	}
	v, err := ev.EvalProgram(parseMain(t, "S() is I\n"))
	if err != nil || Force(v) != BoolValue(true) {
		t.Fatalf("S() is I = %v, error %v; want true", v, err)
	}
}
