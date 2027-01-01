package eval

import (
	"strings"
	"testing"
)

func TestInitDefaultSeesEarlierParameters(t *testing.T) {
	const pair = `struct S:
    x: Int
    y: Int
    def init(self, x: Int, y: Int = x + 1):
        self.x = x
`
	tests := []struct{ name, code, want string }{
		{"omitted and given", pair + `print S(1).y, " ", S(1, 9).y, " ", S(y: 9, x: 1).y, " ", S(x: 4).y
`, "2 9 9 5"},
		{"hides a file-level name of another type", `x = "str"
struct S:
    x: Int
    y: Int
    def init(self, x: Int, y: Int = x):
        self.x = x
print S(1).y
`, "1"},
		{"caller locals of the same name", pair + `def mk(x: Int): S(x)
def other(z: Int):
    x = 500
    S(z)
print mk(3).y, " ", other(3).y
`, "4 4"},
		{"chained, with one in the middle given", `struct S:
    a: Int
    b: Int
    c: Int
    def init(self, a: Int, b: Int = a + 1, c: Int = a + b):
        self.a = a
s = S(1)
t = S(1, 10)
u = S(b: 4, a: 3)
v = S(1, c: 5)
print s.b, " ", s.c, " ", t.c, " ", u.c, " ", v.b, " ", v.c
`, "2 3 11 7 2 5"},
		{"argument and defaults evaluated on demand and once", `def side(s: String, n: Int):
    print s, ";"
    n
struct S:
    a: Int
    b: Int
    c: Int
    def init(self, a: Int, b: Int = side("b", a), c: Int = side("c", a + b)):
        self.a = a
s = S(side("a", 1))
print "made;"
print s.c, s.b, s.a, s.c
`, "made;c;a;b;2112"},
		{"unused default does not evaluate itself or the argument", `def side(s: String, n: Int):
    print s, ";"
    n
struct S:
    n: Int
    def init(self, a: Int, b: Int = side("b", a), c: Int = side("c", 1)):
        self.n = 3
print S(side("a", 1)).n
`, "3"},
		{"reassignment in the body is not seen", `struct S:
    x: Int
    y: Int
    def init(self, x: Int, y: Int = x + 1):
        self.x = 100
        x = 50
        self.y = y
print S(1).x, " ", S(1).y
`, "100 2"},
		{"before a variadic parameter", `struct S:
    n: Int
    def init(self, a: Int, n: Int = a * 2, *rest):
        self.n = n
print S(4).n, " ", S(4, 5, 6).n
`, "8 5"},
		{"closure", `struct S:
    f: (Int) -> Int
    def init(self, x: Int, f: (Int) -> Int = (|i| i + x)):
        self.f = f
print S(5).f(2)
`, "7"},
		{"generic struct", `struct G[T]:
    v: T
    w: (T, T)
    b: Bool
    def init(self, v: T, w: (T, T) = (v, v), b: Bool = v is Int):
        self.v = v
def g[U](u: U): G[U](u)
print G(1).w, " ", g(3).b, " ", g("q").b, " ", G("a") is G[String]
`, "(1, 1) true false true"},
		{"local struct", `def g(base: Int):
    struct L:
        x: Int
        y: Int
        def init(self, x: Int, y: Int = x + base):
            self.x = x
    def h():
        base = 500
        x = 600
        L(1)
    h().y
print g(10)
`, "11"},
		{"embedded struct built without arguments", `x = 10
struct B:
    x: Int
    y: Int
    def init(self, x: Int = 3, y: Int = x + 1):
        self.x = x
struct O:
    B
print O().y
`, "4"},
		{"default of the block parameter", `x = 100
struct S:
    n: Int
    def init(self, x: Int, y: Int = x + 1, &block = (|| x + y)):
        self.n = block()
print S(1).n
`, "3"},
		{"struct of another module", `import m
x = 100
def hidden(): 100
def f():
    x = 500
    m::Pair(1).y
print m::Pair(1).y, " ", f(), " ", m::Pair(x: 2).y
`, "8 8 9"},
		{"embedded struct of another module with defaults", `import m
x = 100
struct O:
    m::Opt
print O().y
`, "10"},
		{"file-level name keeps its value", `x = 100
struct S:
    x: Int
    y: Int
    def init(self, x: Int, y: Int = x + 1):
        self.x = x
print S(1).y, " "
print x
`, "2 100"},
		{"init without explicit self", `struct S:
    x: Int
    y: Int
    def init(x: Int, y: Int = x + 1):
        self.x = x
print S(1).y, " ", S(1, 9).y
`, "2 9"},
		{"mentioned deep inside the default", `def f(x: Int) -> Int | Error: Error("no")
def add(x: Int, y: Int): x + y
struct Box[T]:
    v: T
struct S:
    n: Int
    def init(self, a: Int, b: Int = (|i| (|j| j + a)(i))(1), c: Int = {1: a}[1],
            d: Int = f(a) else b + c, e: Int = Box[Int](a).v |> add(y: c),
            o: Box[Int] | Nil = Box(a), n: Int = d + e + (o?.v ?? 0)):
        self.n = n
print S(3).n
`, "16"},
		{"copy-update keeps the computed value", pair + `s = S(1)
print S(s, x: 10).y
`, "2"},
		{"recursion through a default", `def nx(d: Int):
    if d == 0:
        0
    else:
        S(d - 1).n + 1
struct S:
    d: Int
    n: Int
    def init(self, d: Int, n: Int = nx(d)):
        self.d = d
print S(3).n
`, "3"},
	}
	for _, tt := range tests {
		for _, checked := range []bool{false, true} {
			got, err := runWithInitDefaultModule(t, tt.code, checked)
			if err != nil || got != tt.want {
				t.Errorf("%s (checked=%v): got %q, %v; want %q", tt.name, checked, got, err, tt.want)
			}
		}
	}
}

// Only the parameters before it are visible to a default.
func TestInitDefaultDoesNotSeeOwnOrLaterParameter(t *testing.T) {
	tests := []struct{ name, params, missing string }{
		{"later", "a: Int = b, b: Int = 2", "b"},
		{"own", "a: Int = a", "a"},
		{"mutual", "a: Int = b, b: Int = a", "b"},
	}
	for _, tt := range tests {
		code := "struct S:\n    a: Int\n    def init(self, " + tt.params + "):\n        self.a = a\nprint S().a\n"
		for _, checked := range []bool{false, true} {
			_, err := runWithInitDefaultModule(t, code, checked)
			if err == nil || !strings.Contains(err.Error(), "undefined identifier: "+tt.missing) {
				t.Errorf("%s (checked=%v): got %v", tt.name, checked, err)
			}
		}
	}
}

// An embedded struct is built without arguments, so a required parameter is
// empty there. A default that uses it fails and takes no file-level value.
func TestInitDefaultEmbeddedMissingRequiredParameter(t *testing.T) {
	tests := []struct{ name, code string }{
		{"same file", `x = 10
struct B:
    x: Int
    y: Int
    def init(self, x: Int, y: Int = x + 1):
        self.x = x
struct O:
    B
print O().y
`},
		{"another module", "import m\nx = 10\nstruct O:\n    m::Pair\nprint O().y\n"},
	}
	for _, tt := range tests {
		for _, checked := range []bool{false, true} {
			got, err := runWithInitDefaultModule(t, tt.code, checked)
			if err == nil || !strings.Contains(err.Error(), "cannot concatenate tuple and Int") {
				t.Errorf("%s (checked=%v): got %q, %v", tt.name, checked, got, err)
			}
		}
	}
}

// A default's thunk can live as long as the instance, so it must not keep the
// arguments it does not mention alive.
func TestInitDefaultDoesNotKeepUnmentionedParameters(t *testing.T) {
	env, err := runAndGetGlobalEnv(`struct S:
    lit: Int
    sum: Int
    def init(self, prev: Int, a: Int, lit: Int = 0, sum: Int = a + 1):
        self.lit = lit
s = S(7, 8)
`)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := env.Get("s")
	if !ok {
		t.Fatal("s is not bound")
	}
	si, ok := Force(v).(*StructInstance)
	if !ok {
		t.Fatalf("s is %v", Force(v))
	}
	for field, kept := range map[string]map[string]bool{
		"lit": {"prev": false, "a": false},
		"sum": {"prev": false, "a": true},
	} {
		th, ok := si.Fields[field].(*Thunk)
		if !ok || th.Env == nil {
			t.Fatalf("field %s: no captured environment: %#v", field, si.Fields[field])
		}
		for name, want := range kept {
			if _, got := th.Env.Get(name); got != want {
				t.Errorf("field %s: parameter %s kept = %v, want %v", field, name, got, want)
			}
		}
	}
}
