package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

const initDefaultModule = `def hidden(): 7

struct Box:
    v: Int
    def init(self, v: Int = hidden()):
        self.v = v

struct Div:
    v: Int
    def init(self, v: Int = 1 % 0):
        self.v = v

struct Missing:
    v: Int
    def init(self, v: Int = nothing):
        self.v = v

def Make():
    base = 30
    struct Local:
        v: Int
        def init(self, v: Int = base + hidden()):
            self.v = v
    Local().v

struct G[T]:
    v: T
    b: Bool
    def init(self, v: T, b: Bool = 1 is T):
        self.v = v
        self.b = b

struct Pair:
    x: Int
    y: Int
    def init(self, x: Int, y: Int = x + hidden()):
        self.x = x

struct Opt:
    x: Int
    y: Int
    def init(self, x: Int = 3, y: Int = x + hidden()):
        self.x = x
`

// runWithInitDefaultModule runs main beside m.les, with or without the type
// checker's information.
func runWithInitDefaultModule(t *testing.T, main string, checked bool) (string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte(initDefaultModule), 0644); err != nil {
		t.Fatal(err)
	}
	p := parser.NewParser(lexer.NewLexer(main))
	p.SetFilename(filepath.Join(dir, "main.les"))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse failed: %v", p.Errors())
	}
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	ev.SetFileModuleLoader(NewFileModuleLoader(dir))
	var err error
	if checked {
		inf := types.NewInferencer()
		inf.EnableTypeEvidence()
		inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
		if err := inf.InferProgram(prog); err != nil {
			t.Fatalf("type check failed: %v", err)
		}
		_, err = ev.EvalCheckedProgram(prog, inf)
	} else {
		_, err = ev.EvalProgram(prog)
	}
	return out.String(), err
}

func TestInitDefaultUsesScopeOfModule(t *testing.T) {
	tests := []struct{ name, main, want string }{
		{"caller has the same name", "import m\ndef hidden(): 100\nprint m::Box().v\n", "7"},
		{"caller lacks the name", "import m\nb = m::Box()\nprint b.v\n", "7"},
		{"caller local has the same name", "import m\ndef f():\n    def hidden(): 100\n    m::Box().v\nprint f()\n", "7"},
		{"struct local to a module function", "import m\ndef hidden(): 100\nprint m::Make()\n", "37"},
		{"embedding struct passes no argument", "import m\ndef hidden(): 100\nstruct Sub:\n    m::Box\nprint Sub().v\n", "7"},
	}
	for _, tt := range tests {
		for _, checked := range []bool{false, true} {
			got, err := runWithInitDefaultModule(t, tt.main, checked)
			if err != nil || got != tt.want {
				t.Errorf("%s (checked=%v): got %q, %v; want %q", tt.name, checked, got, err, tt.want)
			}
		}
	}
}

func TestInitDefaultErrorNamesDefiningFile(t *testing.T) {
	tests := []struct{ name, main, want string }{
		{"failing expression", "import m\nprint m::Div().v\n", "m.les:10: division by zero at col 31"},
		{"name only the caller has", "import m\nnothing = 3\nprint m::Missing().v\n", "m.les:15: undefined identifier: nothing at col 29"},
	}
	for _, tt := range tests {
		for _, checked := range []bool{false, true} {
			_, err := runWithInitDefaultModule(t, tt.main, checked)
			if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "main.les") {
				t.Errorf("%s (checked=%v): got %v; want %q", tt.name, checked, err, tt.want)
			}
		}
	}
}

func TestInitDefaultUsesScopeOfDefinition(t *testing.T) {
	tests := []struct{ name, code, want string }{
		{"called from another function", `def hidden(): 7
struct S:
    v: Int
    def init(self, v: Int = hidden()):
        self.v = v
def g():
    def hidden(): 100
    S().v
print g()
`, "7"},
		{"local struct reads its own function, not the caller", `def g():
    base = 10
    struct S:
        v: Int
        def init(self, v: Int = base + 1):
            self.v = v
    def h():
        base = 500
        S().v
    h()
print g()
`, "11"},
		{"type parameter of the enclosing function", `def mk[T]():
    struct L:
        v: Bool
        def init(self, v: Bool = 1 is T):
            self.v = v
    L().v
def f[T](): mk[String]()
print mk[Int](), " ", f[Int]()
`, "true false"},
	}
	for _, tt := range tests {
		got, err := runLesCode(tt.code)
		if err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", tt.name, got, err, tt.want)
		}
	}
}

// Behaviour that does not depend on where the constructor is called.
func TestInitDefaultEvaluation(t *testing.T) {
	tests := []struct{ name, code, want string }{
		{"top-level call", `def hidden(): 7
struct S:
    v: Int
    def init(self, v: Int = hidden()):
        self.v = v
print S().v, " ", S(1).v
`, "7 1"},
		{"value bound at construction", `x = 1
struct S:
    k: Int = 0
    v: Int
    def init(self, v: Int = x):
        self.v = v
x = 2
s = S()
print s.k, " "
x = 3
print s.v, " ", S().v
`, "0 2 3"},
		{"name bound after the struct", `def g():
    struct S:
        v: Int
        def init(self, v: Int = later + 1):
            self.v = v
    later = 20
    S().v
print g()
`, "21"},
		{"evaluated only when demanded, and once", `def side():
    print "eval "
    3
struct Unused:
    n: Int = 0
    def init(self, a: Int = side()):
        self.n = 1
struct Used:
    x: Int
    y: Int
    def init(self, a: Int = side()):
        self.x = a
        self.y = a
print Unused().n, " "
u = Used()
print u.x + u.y
`, "1 eval 6"},
		{"later parameter omitted or named", `def d(): 4
struct S:
    n: Int
    m: Int
    def init(self, n: Int = d(), m: Int = d() + 1):
        self.n = n
        self.m = m
s = S(m: 9)
t = S(n: 9)
print s.n, " ", s.m, " ", t.n, " ", t.m
`, "4 9 9 5"},
	}
	for _, tt := range tests {
		got, err := runLesCode(tt.code)
		if err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", tt.name, got, err, tt.want)
		}
	}
}

func TestInitDefaultSeesStructTypeArgs(t *testing.T) {
	const decls = `def isT[T](): 1 is T
struct Bag[T]:
    n: Int
    def init(self, n: Int = 0):
        self.n = n
struct St[T]:
    v: T
    b: Bag[T]
    k: Bool
    j: Bool
    def init(self, v: T, b: Bag[T] = Bag[T](), k: Bool = 1 is T, j: Bool = isT[T]()):
        self.v = v
        self.b = b
        self.k = k
        self.j = j
    def fresh(self): St[T](self.v)
def show[U](s: St[U]): print s.k, " ", s.j, " ", s.b is Bag[Int], "; "
`
	tests := []struct{ name, code, want string }{
		{"direct, explicit type argument", decls + `show(St[Int](3))
show(St[String]("a"))
`, "true true true; false false false;"},
		{"direct, inferred type argument", decls + `show(St(3))
show(St("a"))
`, "true true true; false false false;"},
		{"own method", decls + `show(St[Int](3).fresh())
show(St[String]("a").fresh())
`, "true true true; false false false;"},
		{"generic function", decls + `def f[T](x: T): St[T](x)
show(f(3))
show(f("a"))
`, "true true true; false false false;"},
		{"local struct sees both its own and the outer type parameter", `def mk[T]():
    struct L[U]:
        a: Bool
        b: Bool
        def init(self, a: Bool = 1 is T, b: Bool = 1 is U):
            self.a = a
            self.b = b
    x = L[String]()
    y = L[Int]()
    print x.a, " ", x.b, " ", y.a, " ", y.b, "; "
mk[Int]()
mk[String]()
`, "true false true true; false false false true;"},
		{"struct of another module", `import m
def f[T](x: T): m::G(x).b
print m::G(1).b, " ", m::G("a").b, " ", f(1), " ", f("a")
`, "true false true false"},
	}
	for _, tt := range tests {
		for _, checked := range []bool{false, true} {
			got, err := runWithInitDefaultModule(t, tt.code, checked)
			if got = strings.TrimSpace(got); err != nil || got != tt.want {
				t.Errorf("%s (checked=%v): got %q, %v; want %q", tt.name, checked, got, err, tt.want)
			}
		}
	}
}

// Needs type information: without it, types of the same name are not told apart.
func TestInitDefaultTypeArgIsNotComparedByName(t *testing.T) {
	got, err := runWithInitDefaultModule(t, `struct P:
    x: Int
struct St[T]:
    v: T
    k: Bool
    def init(self, v: T, k: Bool = P(1) is T):
        self.v = v
        self.k = k
def g():
    struct P:
        x: Int
    St[P](P(2)).k
print St[P](P(2)).k, " ", g()
`, true)
	if err != nil || got != "true false" {
		t.Errorf("got %q, %v; want %q", got, err, "true false")
	}
}

// A method that constructs the struct has its own self, fields and parameters.
// A default may fail or use the struct's value, but never takes the caller's.
func TestInitDefaultDoesNotUseCallersReceiverOrParameters(t *testing.T) {
	tests := []struct{ name, param, own string }{
		{"receiver", "v: Int = self.k", "3"},
		{"field", "v: Int = k", "3"},
		{"earlier parameter", "a: Int = 1, v: Int = a", "1"},
	}
	for _, tt := range tests {
		code := `struct S:
    k: Int = 3
    v: Int
    def init(self, ` + tt.param + `):
        self.v = v
struct T:
    k: Int = 8
    a: Int = 8
    def make(self): S().v
print T().make()
`
		got, err := runLesCode(code)
		if err == nil && got != tt.own {
			t.Errorf("%s: got %q; want an error or %q", tt.name, got, tt.own)
		}
	}
}

func TestInitDefaultRecursionIsBounded(t *testing.T) {
	code := `def mk(): N().d
struct N:
    d: Int
    def init(self, d: Int = mk()):
        self.d = d
print N().d
`
	_, err := runLesCode(code)
	if err == nil || !strings.Contains(err.Error(), "maximum call depth exceeded") {
		t.Fatalf("got %v", err)
	}
}
