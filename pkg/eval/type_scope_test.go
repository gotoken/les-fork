package eval

import (
	"strings"
	"testing"
)

// A type name in a test inside a function means the local declaration of that
// name, not one of the file that it hides.
func TestLocalTypeHidesFileType(t *testing.T) {
	const (
		structs = "struct T:\n    A: Int = 1\ndef f():\n    struct T:\n        B: Int = 1\n"
		ifaces  = "struct Box[V]:\n    v: V\ninterface I:\n    def A(self): Int\ndef f():\n    interface I:\n        def B(self): Int\n    struct S:\n        P: Int = 1\n        def B(self) -> Int: 2\n"
	)
	for _, tc := range []struct{ name, src, want string }{
		{
			name: "function type",
			src:  structs + "    def g(x: T) -> Int: 1\n    def h(x: Int) -> T: T()\n    print g is (T) -> Int, h is (Int) -> T\nf()\n",
			want: "true true",
		},
		{
			name: "function type of a type argument, with a local type of that name",
			src:  "struct T:\n    A: Int = 1\ndef h(x: T) -> Int: 1\ndef f[A](g, a: A):\n    struct T:\n        B: Int = 1\n    g is (A) -> Int\nprint f[T](h, T())\n",
			want: "true",
		},
		{
			name: "type argument of a value made where the name is not hidden",
			src:  "struct Box[V]:\n    v: V\nstruct T:\n    def A(self): 1\ninterface I:\n    def A(self): Int\ndef f(x):\n    struct T:\n        def B(self): 1\n    x is Box[I]\nprint f(Box[T](T())), f(Box(T()))\n",
			want: "true true",
		},
		{
			name: "type argument of a specialised struct with a local type of that name",
			src:  "struct T:\n    A: Int = 1\nstruct Box[V]:\n    v: V\ninterface I:\n    def B(self): Int\ndef f():\n    struct T:\n        P: Int = 1\n        def B(self) -> Int: 1\n    print Box(T()) is Box[I], Box[T](T()) is Box[I]\nf()\n",
			want: "true true",
		},
		{
			name: "type argument of a value made without one, where the name is hidden",
			src:  "struct T:\n    def A(self) -> Int: 1\nstruct Box[V]:\n    v: V\ninterface I:\n    def A(self): Int\ndef dyn(v): v\nb = Box(dyn(T()))\nc = Box(dyn(T())!)\ndef f(x):\n    struct T:\n        B: Int = 1\n    x is Box[I]\nprint f(b), f(c)\n",
			want: "false true",
		},
		{
			name: "lazy elements",
			src:  ifaces + "    def mk() -> S: S()\n    x = (mk(), mk())\n    print x is (I, I)\nf()\n",
			want: "true",
		},
		{
			name: "type argument of a generic struct",
			src:  ifaces + "    print Box(S()) is Box[I], Box((S(), S())) is Box[Indexable[Int, I]]\nf()\n",
			want: "true true",
		},
	} {
		for _, mode := range runModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				writeFiles(t, nil)
				want := strings.ReplaceAll(tc.want, " ", "") // print adds none
				out, err := runFiles(t, tc.src, "", mode.checked)
				if err != nil || out != want {
					t.Fatalf("output %q, error %v; want %q", out, err, want)
				}
			})
		}
	}
}
