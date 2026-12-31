package eval

import (
	"bytes"
	"strings"
	"testing"

	"les/pkg/ast"
)

// runInputs gives the inputs to one evaluator and returns what they print.
// Only the first input goes through type inference, so the names of an
// interface declared later are looked up when a value is tested.
func runInputs(t *testing.T, files map[string]string, inputs ...string) string {
	t.Helper()
	writeFiles(t, files)
	var out bytes.Buffer
	ev := NewEvaluator()
	ev.SetOutput(&out)
	ev.SetFileModuleLoader(NewFileModuleLoader("."))
	for _, src := range inputs {
		if _, err := ev.EvalProgram(parseMain(t, src)); err != nil {
			t.Fatal(err)
		}
	}
	return out.String()
}

func TestInterfaceWithoutInference(t *testing.T) {
	const (
		structT = "struct T:\n    A: Int = 1\n"
		getT    = structT + "struct S:\n    P: Int = 1\n    def Get(self) -> T: T()\n"
		foo     = "interface C:\n    def Foo(self): Int\n"
		sf      = "struct S:\n    P: Int = 1\n    def Get(self) -> Int: 1\nstruct F:\n    P: Int = 1\n    def Foo(self) -> Int: 1\n    def Get(self) -> Int: 1\n"
		bounded = "interface K[A: C = Self]:\n    def Get(self): Int\n"
	)
	for _, tc := range []struct {
		name   string
		files  map[string]string
		inputs []string
		want   string
	}{
		{
			name:   "names of the declaring scope",
			inputs: []string{getT, "interface I:\n    def Get(self): T\n", "def f():\n    struct T:\n        B: Int = 1\n    S() is I\nprint f()\n"},
			want:   "true",
		},
		{
			name:   "embedded interface of the declaring scope",
			inputs: []string{getT, "interface J:\n    def Get(self): T\ninterface I:\n    J\n", "def f():\n    interface J:\n        def Other(self): Int\n    S() is I\nprint f()\n"},
			want:   "true",
		},
		{
			name:   "embedded interface of a module",
			files:  map[string]string{"m.les": "interface J:\n    def Get(self): Int\n"},
			inputs: []string{"import m\n" + sf + "struct N:\n    P: Int = 1\n", "interface I:\n    m::J\n", "print S() is I, N() is I\n"},
			want:   "true false",
		},
		{
			name:   "constraint naming an interface",
			inputs: []string{sf, foo + bounded, "print S() is K, F() is K\n"},
			want:   "false true",
		},
		{
			name:   "constraint and receiver of unknown type",
			inputs: []string{"n = 1\n", sf + foo + bounded + "interface K2[A: C]:\n    def Get(self): Int\n", "print S() is K, F() is K, S() is K2[S], F() is K2[F]\n"},
			want:   "false true false true",
		},
		{
			name: "embedded interface declared again after a test",
			inputs: []string{
				"struct S:\n    P: Int = 1\n    def Get(self) -> Int: 1\n",
				"interface J:\n    def Get(self): Int\n",
				"interface I:\n    J\n",
				"print S() is I\n",
				"interface J:\n    def Other(self): Int\n",
				"print S() is I\n",
			},
			want: "true false",
		},
		{
			name: "constraint declared after the first test",
			inputs: []string{
				"struct S:\n    P: Int = 1\n    def Get(self) -> Int: 1\n",
				bounded,
				"print S() is K\n",
				foo,
				"print S() is K\n",
			},
			want: "true false",
		},
		{
			name:   "Self of a generic struct",
			inputs: []string{"struct Box[V]:\n    v: V\n    def Get(self, o: Box[Int]) -> Int: 1\n", "interface Q[X = Self]:\n    def Get(self, o: X): Int\n", "print Box(\"\") is Q, Box(1) is Q\n"},
			want:   "false true",
		},
		{
			name:   "method with its own type parameter",
			inputs: []string{"struct U:\n    A: Int = 1\nstruct S:\n    P: Int = 1\n    def H[V](self, a: V) -> V: a\n", "interface I:\n    def H[U](a: U): U\n", "print S() is I\n"},
			want:   "true",
		},
		{
			name:   "method with a block parameter",
			inputs: []string{"struct S:\n    P: Int = 1\n    def Each(self, &f: (Int) -> Int) -> Int: 1\n", "interface I:\n    def Each(&f: (Int) -> Int): Int\n", "print S() is I\n"},
			want:   "true",
		},
		{
			// The checker rejects these declarations.
			name:   "variable named like a file-level type",
			inputs: []string{structT + "struct U:\n    B: Int = 1\ninterface G[V]:\n    def Get(self): V\nstruct S:\n    P: Int = 1\n    def Get(self) -> T: T()\ndef h(x: T) -> Int: 1\n", "def f():\n    T = U\n    print S() is G[T], h is (T) -> Int\nf()\n"},
			want:   "true true",
		},
		{
			name:   "variable named like a file-level interface",
			inputs: []string{"interface I:\n    def A(self): Int\ninterface J:\n    def B(self): Int\nstruct S:\n    P: Int = 1\n    def A(self) -> Int: 1\ndef h(x: I) -> Int: 1\n", "def f():\n    I = J\n    print h is (I) -> Int\nf()\n"},
			want:   "true",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := strings.ReplaceAll(tc.want, " ", "") // print adds none
			if out := runInputs(t, tc.files, tc.inputs...); out != want {
				t.Fatalf("output %q; want %q", out, want)
			}
		})
	}
}

// An interface that embeds itself, which the checker rejects, is not
// implemented. Building its type must not recurse without end.
func TestSelfEmbeddingInterface(t *testing.T) {
	const s = "struct S:\n    P: Int = 1\n    def G(self) -> Int: 1\n"
	for _, tc := range []struct{ name, src string }{
		{"itself", "interface I:\n    I\n    def G(self): Int\n"},
		{"each other", "interface I:\n    J\n    def G(self): Int\ninterface J:\n    I\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !inDictKeyChild(t) {
				return
			}
			if out := runInputs(t, nil, tc.src+s+"print S() is I\n"); out != "false" {
				t.Fatalf("output %q; want false", out)
			}
		})
	}
}

// An interface that does not mention Self is tested without the type of the
// receiver, which for this struct never ends.
func TestReceiverTypeNotNeeded(t *testing.T) {
	if !inDictKeyChild(t) {
		return
	}
	// The bad call stops type inference before it gets to that type.
	const src = "struct B[V]:\n    v: V\n    def G(self) -> B[(Int, V)]: B((1, self.v))\n    def N(self) -> Int: 1\ninterface I:\n    def N(self): Int\ndef dyn(v): v\ninterface C:\n    def Q(self): Int\nstruct W[A: C]:\n    a: A\ndef bad(x: W[Int]): 1\nb = B(dyn(1)!)\nprint b is I\n"
	if out := runInputs(t, nil, src); out != "true" {
		t.Fatalf("output %q; want true", out)
	}
}

// An interface made in Go can embed others that are found by their module.
func TestInterfaceMadeInGo(t *testing.T) {
	const r = "struct R:\n    P: Int = 1\n    def Read(self, n: Int) -> Bytes: b\"\"\n    def Close(self) -> (): ()\n"
	for _, tc := range []struct{ name, src string }{
		{"own interface of an embedded name", "import io\ninterface Reader:\n    def Other(self): Int\n" + r + "print R() is io::ReadCloser\n"},
		{"module under another name", "import io as x\n" + r + "print R() is x::ReadCloser\n"},
	} {
		for _, mode := range runModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				writeFiles(t, nil)
				out, err := runFiles(t, tc.src, "", mode.checked)
				if err != nil || out != "true" {
					t.Fatalf("output %q, error %v; want true", out, err)
				}
			})
		}
	}
}

// The type of a built-in interface is built once.
func TestInterfaceMadeInGoKeepsItsType(t *testing.T) {
	ev := NewEvaluator()
	if _, err := ev.EvalProgram(parseMain(t, "x = 1 is Numeric\nx\n")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Numeric", "Comparable", "Equatable"} {
		v, _ := ev.builtinsEnv.Get(name)
		if v.(*InterfaceDefValue).InterfaceType == nil {
			t.Errorf("type of %s is not kept", name)
		}
	}
}

// A Go-made interface has no scope: the names in it are not those of the code
// that runs the test.
func TestInterfaceMadeInGoNames(t *testing.T) {
	const src = "import io\nstruct T:\n    A: Int = 1\nstruct R:\n    P: Int = 1\n    def Get(self) -> Int: 1\n    def Read(self, n: Int) -> Bytes: b\"\"\n    def Close(self) -> (): ()\n"
	for _, tc := range []struct {
		name  string
		iface *InterfaceDefValue
	}{
		{"type of the caller", &InterfaceDefValue{Name: "I", Methods: map[string]ast.MethodSig{"Get": {Name: "Get", ReturnType: "T"}}}},
		{"embedded interface of an imported module", &InterfaceDefValue{Name: "I", Embedded: []string{"ReadCloser"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFiles(t, nil)
			var out bytes.Buffer
			ev := NewEvaluator()
			ev.SetOutput(&out)
			ev.builtinsEnv.Set("I", tc.iface)
			for _, in := range []string{src, "print R() is I\n"} {
				if _, err := ev.EvalProgram(parseMain(t, in)); err != nil {
					t.Fatal(err)
				}
			}
			if out.String() != "true" {
				t.Fatalf("output %q; want true", out.String())
			}
		})
	}
}
