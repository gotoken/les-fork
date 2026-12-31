package eval

import (
	"bytes"
	"testing"

	"les/pkg/ast"
)

// The names an interface embeds belong to the file that declares it, not to the
// file that tests a value against it.
func TestEmbeddedInterfaceScope(t *testing.T) {
	const foo = "struct S:\n    P: Int\n    def Foo(self) -> Int: 1\n    def Bar(self) -> Int: 2\n"
	for _, tc := range []struct {
		name  string
		files map[string]string
		src   string
		want  string
	}{
		{
			name:  "private interface",
			files: map[string]string{"u.les": "interface base:\n    def Foo(self): Int\ninterface Sub:\n    base\n"},
			src:   "import u\n" + foo + "print S(P: 1) is u::Sub\n",
			want:  "true",
		},
		{
			name: "qualified name used differently by the caller",
			files: map[string]string{
				"b.les":   "interface Base:\n    def Foo(self): Int\n",
				"o/b.les": "interface Base:\n    def Zed(self): Int\n",
				"u.les":   "import b\ninterface Sub:\n    b::Base\n",
			},
			src:  "import u\nimport \"o/b\"\n" + foo + "def g(v): v is u::Sub\nprint g(S(P: 1))\n",
			want: "true",
		},
		{
			name: "generic interface embedding a private one",
			files: map[string]string{
				"u.les": "interface base[T]:\n    def Foo(self): T\ninterface Sub[T]:\n    base[T]\n",
			},
			src:  "import u\n" + foo + "print S(P: 1) is u::Sub[Int]\n",
			want: "true",
		},
		{
			name:  "built-in interface (preserved)",
			files: map[string]string{"r.les": "struct R:\n    P: Int\n    def Read(self, n: Int) -> Bytes: Bytes(\"\")\n    def Close(self) -> (): ()\n"},
			src:   "import r\nimport io\nprint r::R(P: 1) is io::ReadCloser\n",
			want:  "true",
		},
	} {
		for _, mode := range runModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				writeFiles(t, tc.files)
				out, err := runFiles(t, tc.src, "", mode.checked)
				if err != nil || out != tc.want {
					t.Fatalf("output %q, error %v; want %q", out, err, tc.want)
				}
			})
		}
	}
}

// An interface made in Go has no declaring file: its names are still found in
// the registered modules. This already held before and must stay.
func TestEmbeddedInterfaceOfRegisteredModule(t *testing.T) {
	foo := map[string]ast.MethodSig{"Foo": {Name: "Foo", ReturnType: "Int"}}
	ev := NewEvaluator()
	ev.builtinsEnv.RegisterModule(&ModuleValue{Name: "host", Exports: map[string]Value{
		"base": &InterfaceDefValue{Name: "base", Methods: foo},
		"Sub":  &InterfaceDefValue{Name: "Sub", Embedded: []string{"base"}, Methods: map[string]ast.MethodSig{}},
	}})
	var out bytes.Buffer
	ev.SetOutput(&out)
	_, err := ev.EvalProgram(parseMain(t, "struct S:\n    P: Int\n    def Foo(self) -> Int: 1\nprint S(P: 1) is host::Sub\n"))
	if err != nil || out.String() != "true" {
		t.Fatalf("output %q, error %v; want \"true\"", out.String(), err)
	}
}
