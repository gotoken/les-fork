package types

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func TestStructConstructorRequiredArgs(t *testing.T) {
	const (
		fields  = "struct S:\n    x: Int\n    y: String\n    z: Int = 9\n"
		init    = "struct S:\n    x: Int\n    y: String\n    z: Int\n    def init(self, x: Int, y: String, z: Int = 9):\n        ()\n"
		iface   = "interface I:\n    Name(): String\nstruct S:\n    m: I | Int\n    n: Int\n    k: Int = 0\n    def Name(self) -> String:\n        \"a\"\n"
		two     = "struct S:\n    x: Int\n    y: String\n    def init(x: Int, y: String):\n        ()\n"
		generic = "struct S[T]:\n    n: Int\n    v: T\n    def init(n: Int, v: T):\n        ()\n"
		embed   = "struct C:\n    v: Int\nstruct S:\n    C\n    x: Int\n    k: Int = 1\n"
	)
	tests := []struct {
		name, decl, call, want string
	}{
		{"default only", fields, `S(z: 1)`, "struct 'S' constructor is missing required arguments 'x', 'y'"},
		{"one of two", fields, `S(1, z: 1)`, "missing required argument 'y'"},
		{"no arguments", fields, `S()`, "expects at least 2 arguments, got 0"},
		{"default before a required field", "struct S:\n    x: Int = 1\n    y: Int\n", `S(5)`, "missing required argument 'y'"},
		{"unknown name does not count", fields, `S(1, q: 1)`, "missing required argument 'y'"},
		{"all named", fields, `S(y: "a", x: 1)`, ""},
		{"fields: position ignores names", fields, `S(x: 1, 2)`, "missing required argument 'y'"},
		{"init: position skips names", init, `S(x: 1, "a")`, ""},
		{"init: type of the skipped-to parameter", init, `S(x: 1, 2)`, "type mismatch in argument 1 of struct 'S' constructor: expected String, got Int"},
		{"init: default only", init, `S(z: 1)`, "missing required arguments 'x', 'y'"},
		{"copy-update", fields, "S(S(1, \"a\"), z: 2)", ""},
		{"copy-update with init", init, "S(S(1, \"a\"), z: 2)", ""},
		{"base known at run time only", fields + "def f(v):\n    S(v, z: 2)\n", `f(S(1, "a"))`, ""},
		{"first argument is no base", fields, `S(1, z: 2)`, "missing required argument 'y'"},
		{"embedded struct is not required", embed, `S(x: 1)`, ""},
		{"field beside an embedded struct", embed, `S(C: C(1))`, "missing required argument 'x'"},
		{"promoted field is another field", embed, `S(v: 1)`, "missing required argument 'x'"},
		{"variadic", "struct S:\n    x: Int\n    def init(x: Int, *r: String):\n        ()\n", `S(r: 1)`, "missing required argument 'x'"},
		{"variadic after a name", "struct S:\n    x: Int\n    def init(x: Int, *r: String):\n        ()\n", `S("a", "b", x: 1)`, ""},
		{"generic", "struct S[T]:\n    x: T\n    y: Int = 1\n", `S[Int](y: 2)`, "missing required argument 'x'"},
		{"generic init", "struct S[T]:\n    n: Int\n    x: T\n    def init(n: Int, x: T):\n        ()\n", "S(n: 1, \"a\")\ns: String = p.x", ""},
		{"generic variadic binds from its first argument", "struct S[T]:\n    n: Int\n    def init(*r: T):\n        self.n = 1\n", `S(1, "a")`, "type mismatch in argument 2"},
		{"dropped positional is still checked", "struct S:\n    x: Int\n    def init(x: Int):\n        ()\n", `S("a", x: 2)`, "type mismatch in argument 1 of struct 'S' constructor: expected Int, got String"},
		{"surplus positionals are checked by position", two, `S("a", "b", x: 0)`, "type mismatch in argument 1 of struct 'S' constructor: expected Int, got String"},
		{"surplus positionals keep their positions", two, `S(1, "b", x: 0)`, ""},
		{"single argument of unknown type is no base", fields + "def f(v):\n    S(v)\n", `1`, "expects at least 2 arguments, got 1"},
		{"another struct is no base", "struct O:\n    v: Int\nstruct S:\n    x: O\n    y: Int\n    z: Int = 9\ndef f(o: O):\n    S(o, z: 2)\n", `1`, "missing required argument 'y'"},
		{"union that may be a base", "struct S:\n    x: Self | Int\n    y: Int\n    z: Int = 9\ndef f(v: S | Int):\n    S(v, z: 2)\n", `1`, ""},
		{"base of a type parameter", iface + "def h[U: I](v: U):\n    S(v, k: 5)\n", `h(S(1, 2))`, ""},
		{"base of an interface type", iface + "def h(v: I):\n    S(v, k: 5)\n", `h(S(1, 2))`, ""},
		{"base with other type arguments", "struct S[T]:\n    m: T\n    n: Int\n    k: Int = 0\ndef g(a: S[Int]):\n    S[S[Int]](a, k: 3)\n", `g(S(1, 2))`, ""},
		{"inferred from the parameter skipped to", generic, "S(n: 1, \"b\")\ns: Int = p.v", "expected Int, got String"},
		{"inferred from the parameter left free", generic, "S(\"b\", n: 1)\ns: Int = p.v", "expected Int, got String"},
		{"tuple first argument is no base", "struct S:\n    n: (Int, Int)\n    m: Int\n    k: Int = 0\n", `S((1, 2), k: 3)`, "missing required argument 'm'"},
		{"init behind a default", "struct S:\n    x: Int = 1\n    def init(x: Int):\n        ()\n", `S()`, "expects at least 1 arguments, got 0"},
		{"init without parameters", "struct S:\n    x: Int\n    def init():\n        ()\n", `S()`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := inferErr(tt.decl + "p = " + tt.call)
			checkErr(t, err, tt.want)
		})
	}
}

func inferErr(src string) (*Inferencer, error) {
	inf := NewInferencer()
	return inf, inf.InferProgram(parser.NewParser(lexer.NewLexer(src)).ParseProgram())
}

func checkErr(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" && err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
		t.Fatalf("expected an error containing %q, got %v", want, err)
	}
}

func TestModuleStructConstructorRequiredArgs(t *testing.T) {
	files := map[string]string{
		"m1": "module m1\nstruct S:\n    x: Int\n    y: String\nstruct B[T]:\n    v: T\n    n: Int\n",
	}
	wantIdentityErr(t, files, "import m1\np = m1::S(y: \"a\")\n", "missing required argument 'x'")
	wantIdentityErr(t, files, "import m1\np = m1::B(n: 1)\n", "missing required argument 'v'")
	wantIdentityErr(t, files, "import m1\np = m1::B[Int](v: 1)\n", "missing required argument 'n'")
	wantIdentityOK(t, files, "import m1\np = m1::S(y: \"a\", x: 1)\nq = m1::S(p, x: 2)\n")
}
