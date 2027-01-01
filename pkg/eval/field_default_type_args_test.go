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

func TestFieldDefaultTypeArgs(t *testing.T) {
	const bag = `struct Bag[T]:
    n: Int = 0
    def ok(self, x): x is T
`
	const st = `struct St[T]:
    v: T
    k: Bool = 1 is T
    def m(self): 1 is T
`
	const dyn = "def dyn(x): x\n"
	tests := []struct{ name, code, want string }{
		{"explicit", bag + `struct St[T]:
    v: T
    b: Bag[T] = Bag[T]()
    k: Bool = 1 is T
a = St[Int](1)
b = St[String]("s")
print (a.b.ok(1), a.k, b.b.ok(1), b.k, a.b.Type(), a.b is Bag[Int])
`, "(true, true, false, false, Bag[Int], true)"},
		{"inferred", st + `def mk[U](x: U): St(x)
print (St(1).k, St("s").k, St(v: 1).k, mk(1).k, mk("s").k)
`, "(true, false, true, true, false)"},
		{"forms of expression", bag + `def is2[U](x) -> Bool: x is U
struct St[T]:
    v: T
    a: Bool = is2[T](1)
    b: (Int) -> Bool = |x|: x is T
    c: Bag[(T, Int)] = Bag[(T, Int)]()
    d: String = match 1:
        case T: "T"
        case _: "other"
def show(s): (s.a, s.b(1), s.c.Type(), s.d)
print (show(St(1)), show(St("s")))
`, "((true, true, Bag[(Int, Int)], T), (false, false, Bag[(String, Int)], other))"},
		{"init", `struct St[T]:
    v: T
    k: Bool = 1 is T
    r: Bool = false
    def init(self, v: T):
        self.r = self.k
print (St(1), St[Int](1), St("s"))
`, "(St(v: 1, k: true, r: true), St(v: 1, k: true, r: true), St(v: s, k: false, r: false))"},
		{"copy update keeps the default", dyn + st + `a = St[Int](1)
b = St(dyn("s"))
c = St(b, v: "t")
print (St(a, v: 2).k, b.v, b.k, c.k)
`, "(true, s, false, false)"},
		// While T is undetermined, a default does not see it; a method takes it for
		// Unknown.
		{"undetermined", dyn + st + `a = St(dyn("s"))
b = St(dyn("s"))
print (a.m(), a.k, b.v, b.m(), b.k)
`, "(true, false, s, false, false)"},
		{"only one parameter undetermined", `struct St[A, B]:
    a: A
    k: (Bool, Bool) = (1 is A, 1 is B)
print St("s").k
`, "(false, false)"},
		{"type argument depends on the default", `def g(x): x
struct St[T]:
    v: T = g(1 is T)
a = St()
print (a.Type(), a.v, a.Type())
`, "(St, false, St[Bool])"},
		{"embedded", `struct In[T]:
    k: Bool = 1 is T
struct Out[T, U]:
    In[U]
    w: T
    j: Bool = 1 is T
print (Out[Int, String](w: 1), Out[String, Int](w: "s"))
`, "(Out(In: In(k: false), w: 1, j: true), Out(In: In(k: true), w: s, j: false))"},
		{"embedded, inferred at run time", `struct In[T]:
    k: Bool = 1 is T
struct Out[T]:
    In[T]
    w: T
struct Init[T]:
    In[T]
    w: T
    def init(self, w: T): self.w = w
def mk(x): (Out(w: x).k, Init(x).k)
print (mk(1), mk("s"))
`, "((true, true), (false, false))"},
		{"embedded value passed", `struct In[T]:
    k: Bool = 1 is T
struct Out[T]:
    In[T]
    w: T
i = In()
o = Out(In: i, w: "s")
print (o.Type(), o.In.Type(), o.k, i.k)
`, "(Out[String], In[String], false, false)"},
		{"right without T", `def load(n): n
struct Cache[T]:
    v: T
    isText: Bool = "" is T
c = Cache(load(21))
print (c.v, c.isText)
`, "(21, false)"},
		{"partly known", `def load(n): n
struct St[A, B]:
    a: A
    b: B
    k: (Bool, Bool, Bool, Bool) = ("x" is A, 1 is A, "x" is B, 1 is B)
struct Pair[T]:
    v: T
    k: Bool = (1, 2) is T
def mk(x, y): (St(x, y).k, Pair((y, x)).k)
print mk("s", load(1))
`, "((true, false, false, false), false)"},
		// The words of a type, each alone in its default.
		{"name inside a tuple type", `struct St[T]:
    k: Bool = (1, 2) is (T, Int)
print (St[Int]().k, St[String]().k)
`, "(true, false)"},
		{"name inside a union type", `struct St[T]:
    k: Bool = 1 is T | Nil
print (St[Int]().k, St[String]().k)
`, "(true, false)"},
		{"embedded, known when looked at", `def load(n): n
struct In[T]:
    k: Bool = 1 is T
struct Out[T]:
    In[T]
    w: T
def mk(x): Out(w: x)
def show(o): (o.w, o.k)
print (show(mk(load("s"))), show(mk(load(1))))
`, "((s, false), (1, true))"},
		{"two levels, known when looked at", `def load(n): n
struct In[T]:
    k: Bool = 1 is T
struct Mid[T]:
    In[T]
struct Out[T]:
    Mid[T]
    w: T
def mk(x): Out(w: x)
def show(o): (o.w, o.k)
print (show(mk(load("s"))), show(mk(load(1))))
`, "((s, false), (1, true))"},
		{"embedded with init, known when looked at", `def load(n): n
struct In[T]:
    k: Bool = 1 is T
struct Mid[T]:
    In[T]
struct One[T]:
    In[T]
    w: T
    def init(self, w: T): self.w = w
struct Two[T]:
    Mid[T]
    w: T
    def init(self, w: T): self.w = w
def one(x): One(x)
def two(x): Two(x)
def show(o): (o.w, o.k)
print (show(one(load("s"))), show(one(load(1))))
print (show(two(load("s"))), show(two(load(1))))
`, "((s, false), (1, true))((s, false), (1, true))"},
		// A default that looks too early keeps that answer.
		{"looked at before T is known", `def load(n): n
struct In[T]:
    k: Bool = 1 is T
struct Out[T]:
    In[T]
    w: T
    r: Bool = false
    def init(self, w: T):
        self.r = self.k
        self.w = w
def mk(x): Out(x)
o = mk(load(1))
print (o.r, o.w, o.k)
`, "(false, 1, false)"},
		// T inferred at the end of init is older than the values.
		{"init parameter not named like the field", `def load(n): n
struct St[T]:
    v: T
    empty: Bool = () is T
    one: Bool = 1 is T
    def init(self, value: T): self.v = value
s = St(load(1))
print (s.v, s.empty, s.one)
`, "(1, false, true)"},
		{"local struct", `def f[T](x: T):
    struct Own[T]:
        k: Bool = 1 is T
    struct Outer[U]:
        k: (Bool, Bool) = (1 is T, 1 is U)
    (Own[Int]().k, Own[String]().k, Outer[Int]().k, Outer[String]().k)
struct W[T]:
    w: T
    def f(self):
        struct Own[T]:
            k: Bool = 1 is T
        Own[Int]().k
print (f(1), f("s"), W("s").f())
`, "((true, false, (true, true), (true, false)), (true, false, (false, true), (false, false)), true)"},
		{"module", `import m
print (m::Box[Int](1).k, m::Box("s").k, m::Box(1).h, m::Box(1).i.k)
`, "(true, false, 7, true)"},
		{"recursion", `struct St[T]:
    k: Bool = 1 is T
    n: St[T] = St[T]()
print (St[Int]().n.n.k, St[String]().n.n.k, St[Int]().n.n.Type())
`, "(true, false, St[Int])"},
		{"once and on demand", dyn + `def eff(x):
    print "E"
    x
struct St[T]:
    v: T
    k: Bool = eff(1) is T
    u: Bool = eff(2) is T
    n: Int = 0
a = St(1)
b = St(a, n: 1)
print "-"
print (a.k, b.k, a.k)
`, "-E(true, true, true)"},
		{"lambda called before and after T is known", `def g(x): x
struct St[T]:
    b: (Int | String) -> Bool = |x|: x is T
    a: Bool = false
    v: T = g("s")
    def init(self):
        self.a = self.b(1)
s = St()
print (s.a, s.b(1))
s.v == ""
print (s.a, s.b(1), s.b("s"))
`, "(false, false)(false, false, true)"},
		{"dictionary key", `struct Bag[T]:
    n: Int = 0
struct St[T]:
    b: Bag[T] = Bag[T]()
d = {St[Int]().b: "int", St[String]().b: "string"}
print (d[Bag[Int]()], d[Bag[String]()])
`, "(int, string)"},
		{"struct named like a parameter", `struct T:
    n: Int = 0
struct St[T]:
    k: Bool = T(1) is T
    m: Bool = match 1:
        case T: true
        case _: false
print (St[Int]().m, St[String]().m)
`, "(true, false)"},
		{"default type parameters", `struct St[T = Int, U = (T, T)]:
    k: (Bool, Bool) = (1 is T, (1, 2) is U)
def dyn(x): x
print (St().k, St[String]().k)
`, "((true, true), (false, false))"},
		{"parameter named in no default", `def f(x): x is Int
struct St[T]:
    v: T
    a: Bool = f(1)
    b: (Int) -> Int = |n|: n + 1
    s: String = "T"
s = St("q")
print (s.a, s.b(1), s.s)
`, "(true, 2, T)"},
		{"declaration in a default", `struct St[T]:
    k: Int = match 1:
        case _:
            zz = 5
            zz + (1 is T ? 0 : 1)
print St[Int]().k
print zz
`, "55"},
		{"import in a default, unchecked only", `struct St[T]:
    k: Int = match 1:
        case _:
            import m
            1 is T ? 0 : 1
print St[String]().k
print m::Box(2).v
`, "12"},
		{"other names are unchanged", `T = 5
v = "file"
struct St[T]:
    v: Int
    a: Int = T
    b: String = v
def f():
    v = "caller"
    s = St[Int](1)
    (s.a, s.b)
print f()
`, "(5, file)"},
	}
	dir := t.TempDir()
	mod := "struct In[T]:\n    k: Bool = 1 is T\nhidden = 7\nstruct Box[T]:\n    v: T\n    k: Bool = 1 is T\n    h: Int = hidden\n    i: In[T] = In[T]()\n"
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		for _, checked := range []bool{true, false} {
			name := tt.name + "/unchecked"
			if checked {
				name = tt.name + "/checked"
				if strings.HasSuffix(tt.name, "unchecked only") {
					continue // the type checker does not see the import
				}
			}
			t.Run(name, func(t *testing.T) {
				p := parser.NewParser(lexer.NewLexer(tt.code))
				prog := p.ParseProgram()
				if len(p.Errors()) > 0 {
					t.Fatal(p.Errors())
				}
				var out strings.Builder
				ev := NewEvaluator()
				ev.SetOutput(&out)
				ev.SetFileModuleLoader(NewFileModuleLoader(dir))
				var err error
				if checked {
					inf := types.NewInferencer()
					inf.EnableTypeEvidence()
					inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
					if err := inf.InferProgram(prog); err != nil {
						t.Fatal(err)
					}
					_, err = ev.EvalCheckedProgram(prog, inf)
				} else {
					_, err = ev.EvalProgram(prog)
				}
				if err != nil {
					t.Fatal(err)
				}
				if got := out.String(); got != tt.want {
					t.Errorf("got %s, want %s", got, tt.want)
				}
			})
		}
	}
}

// A default may make a value that names the type parameter itself. The type
// argument is the same in every run.
func TestFieldDefaultTypeArgsInDeclarationOrder(t *testing.T) {
	const decl = `def load(n): n
struct Bag[T]:
    n: Int = 0
struct St[T]:
`
	const use = `    k: String = match 1:
        case T: "int"
        case _: "other"
s = St(v: load(1))
print (s.b.Type(), s.v, s.k)
`
	const v, b = "    v: T\n", "    b: Bag[T] = Bag[T]()\n"
	// Without static information the type parameters are inferred from the
	// field annotations. This declaration makes the type checker give up.
	const unchecked = "def bad() -> Int: \"s\"\n"
	tests := []struct {
		name, code, want string
		checked          bool
	}{
		{"value first", decl + v + b + use, "(Bag[T], 1, int)", true},
		{"default first", decl + b + v + use, "(Bag[T], 1, other)", true},
		{"two values, no static information", unchecked + `struct P[T]:
    a: T
    b: T
    k: Bool = 1 is T
def dyn(x): x
p = P(b: dyn("s"), a: dyn(1))
print (p.b, p.a, p.k)
`, "(s, 1, true)", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for range 50 { // the order of map iteration must not matter
				var got string
				var err error
				if tt.checked {
					got, err = runCheckedLesCode(tt.code)
				} else {
					var out strings.Builder
					ev := NewEvaluator()
					ev.SetOutput(&out)
					_, err = ev.EvalProgram(parser.NewParser(lexer.NewLexer(tt.code)).ParseProgram())
					got = out.String()
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != tt.want {
					t.Fatalf("got %q, want %q", got, tt.want)
				}
			}
		})
	}
}
