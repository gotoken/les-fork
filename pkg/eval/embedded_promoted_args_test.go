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

// A named argument for a promoted field is passed to the embedded struct that
// owns the field, so the outer and the embedded value always agree.

type promotedCase struct {
	name string
	code string
	want string
}

func promotedRun(t *testing.T, run func(string) (string, error), tests []promotedCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := run(tt.code)
			if err != nil {
				t.Fatalf("run failed: %v", err)
			}
			if out != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, out)
			}
		})
	}
}

func promotedRunBoth(t *testing.T, tests []promotedCase) {
	t.Helper()
	t.Run("unchecked", func(t *testing.T) { promotedRun(t, runLesCode, tests) })
	t.Run("checked", func(t *testing.T) { promotedRun(t, runCheckedLesCode, tests) })
}

const promotedDefs = `struct C:
    v: String = "c"
    w: String = "w"
    def Get() -> String: v
struct D:
    C
    def Bare() -> String: v
    def Self() -> String: self.v
struct E:
    D
`

func TestPromotedArgReachesEmbedded(t *testing.T) {
	promotedRunBoth(t, []promotedCase{
		{"one level", promotedDefs + `d = D(v: "s")
print d.v, d.C.v, d.Get(), d.Bare(), d.Self(), d.w`, "sssssw"},
		{"two levels", promotedDefs + `e = E(v: "s")
print e.v, e.D.v, e.D.C.v, e.C.v, e.Get(), e.Bare()`, "ssssss"},
		{"embedded struct of the embedded struct", promotedDefs + `e = E(C: C(v: "s"), w: "t")
print e.v, e.D.C.v, e.Get(), e.w`, "ssst"},
		{"as the same value passed to the embedded struct", promotedDefs + `def show(x): (x, 0).Inspect()
print show(D(v: "s")), show(D(C: C(v: "s")))`, `(D(C: C(v: "s", w: "w")), 0)(D(C: C(v: "s", w: "w")), 0)`},
		{"interface", promotedDefs + `interface Getter:
    Get(): String
def get(g: Getter) -> String: g.Get()
print get(D(v: "s"))`, "s"},
		{"shadowed by the outer struct", `struct C:
    v: String = "c"
    def Get() -> String: v
struct D:
    C
    v: String = "d"
d = D(v: "s")
print d.v, d.C.v, d.Get()`, "scc"},
		{"shallower embedding wins", `struct E:
    v: String = "deep"
struct A:
    E
struct B:
    v: String = "shallow"
struct D:
    A
    B
d = D(v: "s")
print d.v, d.B.v, d.A.v`, "ssdeep"},
		{"first path to a shared struct", `struct C:
    v: String = "c"
struct A:
    C
struct B:
    C
struct D:
    A
    B
d = D(v: "s")
print d.v, d.A.v, d.B.v`, "ssc"},
		{"generic", `struct C[T]:
    v: T
    def Get() -> T: v
struct D:
    C[Int]
d = D(v: 1)
print d.v, d.C.v, d.Get()`, "111"},
		{"name that is also a method", `struct C:
    v: String = "c"
    def M() -> String: v
struct D:
    C
d = D(v: "s", zz: 1)
print d.v, d.M()`, "ss"},
	})
}

func TestPromotedArgWithPassedValue(t *testing.T) {
	promotedRunBoth(t, []promotedCase{
		{"value is copied", promotedDefs + `c = C(v: "x", w: "y")
d = D(C: c, v: "s")
print d.v, d.C.v, d.Get(), d.w, c.v`, "sssyx"},
		{"values on the path are copied", promotedDefs + `d = D(v: "x")
e = E(D: d, v: "s")
print e.v, e.D.v, e.C.v, d.v, d.C.v`, "sssxx"},
		{"copy-update with an embedded value", promotedDefs + `d = D(v: "x")
c = C(v: "s")
d2 = D(d, C: c)
print d2.v, d2.C.v, d2.Get(), d.v`, "sssx"},
	})
	// The type checker rejects a promoted name in a copy-update.
	promotedRun(t, runLesCode, []promotedCase{
		{"copy-update", promotedDefs + `e = E(v: "x", w: "y")
e2 = E(e, v: "s")
print e2.v, e2.D.C.v, e2.Get(), e2.w, e.v, e.D.C.v`, "sssyxx"},
		{"copy-update with an embedded value and a field", promotedDefs + `d = D()
c = C(v: "x")
d2 = D(d, C: c, v: "s")
print d2.v, d2.C.v, c.v, d.v`, "ssxc"},
	})
}

const promotedInitDefs = `struct C:
    v: String = "c"
    def init(self, v: String = "dflt"):
        self.v = v + "!"
    def Get() -> String: v
struct D:
    C
`

func TestPromotedArgAndInit(t *testing.T) {
	promotedRunBoth(t, []promotedCase{
		{"embedded init decides the value", promotedInitDefs + `d = D(v: "s")
print d.v, d.C.v, d.Get()`, "s!s!s!"},
		{"embedded init that ignores the argument", `struct C:
    v: String = "c"
    def init(self, v: String = "dflt"):
        self.v = "set"
struct D:
    C
struct E:
    D
e = E(v: "s")
print e.v, e.C.v`, "setset"},
		{"outer init", promotedInitDefs + `struct N:
    C
    seen: String
    def init(self, y: Int):
        self.seen = self.v + self.C.v
n = N(1, v: "s")
print n.v, n.C.v, n.Get(), n.seen`, "s!s!s!s!s!"},
		{"outer init parameter with the promoted name", promotedInitDefs + `struct N:
    C
    seen: String
    def init(self, v: String):
        self.seen = v
n = N(v: "s")
print n.v, n.C.v, n.seen`, "dflt!dflt!s"},
		{"outer init that replaces the embedded value", promotedInitDefs + `struct N:
    C
    y: Int
    def init(self, y: Int):
        self.C = C("r")
n = N(1, v: "s")
print n.v, n.C.v, n.Get()`, "r!r!r!"},
		{"embedded value passed to outer init", `struct C:
    v: String = "c"
    def Get() -> String: v
struct N:
    C
    seen: String
    def init(self, C: C):
        self.seen = self.v
c = C(v: "x")
n = N(c, v: "s")
print n.v, n.C.v, n.Get(), n.seen, c.v`, "sssc" + "x"},
		{"embedded value from an init default", `struct C:
    v: String = "c"
struct N:
    C
    y: Int
    def init(self, y: Int, other: C = C(v: "x")):
        self.C = other
n = N(1, v: "s")
print n.v, n.C.v`, "xx"},
	})
}

// A parameter that has the name of the embedded struct supplies the embedded
// value, by default too. The type checker rejects such a default.
func TestPromotedArgWithDefaultEmbeddedValue(t *testing.T) {
	promotedRun(t, runLesCode, []promotedCase{{"default", `struct C:
    v: String = "c"
    w: String = "w"
struct N:
    C
    seen: String
    def init(self, C: C = C(w: "x")):
        self.seen = self.v
n = N(v: "s")
print n.v, n.C.v, n.w, n.C.w, n.seen`, "ssxxc"}})
}

// An argument is evaluated at most once, and only when it is used.
func TestPromotedArgEvaluatedOnce(t *testing.T) {
	const defs = `def t(x: String) -> String:
    print "<", x, ">"
    x
`
	promotedRunBoth(t, []promotedCase{
		{"embedded", defs + promotedDefs + `e = E(v: t("s"), w: t("unused"))
print "made "
print e.v, e.D.C.v, e.Get(), e.Bare()`, "made <s>ssss"},
		{"with a passed value", defs + promotedDefs + `c = C()
e = E(C: c, v: t("s"))
print e.v, e.C.v, e.Get()`, "<s>sss"},
		{"with outer init", defs + promotedDefs + `struct N:
    C
    y: Int
    def init(self, y: Int):
        self.y = y
n = N(1, v: t("s"))
print "made "
print n.v, n.C.v, n.Get()`, "made <s>sss"},
		{"with a value passed to outer init", defs + promotedDefs + `struct N:
    C
    y: Int
    def init(self, y: Int):
        self.y = y
n = N(1, C: C(), v: t("s"))
print n.v, n.C.v, n.Get()`, "<s>sss"},
	})
}

// If the embedded struct cannot be constructed, the argument stays on the
// outer value until there is an embedded value.
func TestPromotedArgWithoutEmbeddedValue(t *testing.T) {
	const code = `struct C:
    v: Int
    def init(self, v: Int):
        self.v = 100 / v
struct D:
    C
d = D(v: 0)
d2 = D(d, C: C(5))
print d.v, " ", d2.v, " ", d2.C.v`
	promotedRun(t, runLesCode, []promotedCase{{"failing init", code, "0 20 20"}})
}

func TestPromotedArgAcrossModules(t *testing.T) {
	dir := t.TempDir()
	const lib = `module lib
struct C:
    v: String = "c"
    def Get() -> String: v
struct D:
    C
`
	if err := os.WriteFile(filepath.Join(dir, "lib.les"), []byte(lib), 0600); err != nil {
		t.Fatal(err)
	}
	const code = `import lib
struct Outer:
    lib::D
d = lib::D(v: "s")
o = Outer(v: "t")
p = Outer(D: d, v: "u")
print d.v, d.C.v, o.v, o.D.C.v, o.Get(), p.v, p.Get(), d.Get()`
	for _, checked := range []bool{false, true} {
		pr := parser.NewParser(lexer.NewLexer(code))
		prog := pr.ParseProgram()
		if len(pr.Errors()) > 0 {
			t.Fatalf("parse errors: %v", pr.Errors())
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
				t.Fatal(err)
			}
			_, err = ev.EvalCheckedProgram(prog, inf)
		} else {
			_, err = ev.EvalProgram(prog)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got, want := strings.TrimSpace(out.String()), "sstttuus"; got != want {
			t.Errorf("checked=%v: expected %q, got %q", checked, want, got)
		}
	}
}

// Arguments are evaluated in an order that does not depend on the run.
func TestPromotedArgEvaluationOrder(t *testing.T) {
	const defs = `def t(x: String) -> String:
    print "<", x, ">"
    x
struct C1:
    v: String = "v"
struct C2:
    w: String = "w"
struct A:
    C1
struct B:
    C2
struct D:
    A
    B
`
	const values = defs + `def c1() -> C1:
    print "<1>"
    C1()
def c2() -> C2:
    print "<2>"
    C2()
a = A()
b = B()
`
	const forced = `def t(x: String) -> String:
    print "<", x, ">"
    x
struct C:
    v: String = "c"
struct D:
    C
    y: String = ""
    z: String = ""
    def init(self, y: String, z: String = ""):
        self.y = y
        self.z = z
`
	tests := []promotedCase{
		{"embeddings in their order", defs + `a = A()
b = B()
d = D(A: a, B: b, C2: C2(w: t("2")), C1: C1(v: t("1")))
print "made "
print d.v, d.w`, "made <1><2>12"},
		{"embedded values passed with their fields", defs + `a = A()
b = B()
d = D(A: a, B: b, w: t("2"), v: t("1"))
print "made "
print d.v, d.w`, "made <1><2>12"},
		{"copies with embedded values", values + `d = D(A: a, B: b, C2: c2(), C1: c1())
print "made "
print d.v, d.w`, "made <1><2>vw"},
		{"copies made after outer init", values + `struct N:
    A
    B
    def init(self):
        print "[init]"
n = N(A: a, B: b, C2: c2(), C1: c1())
print "made "
print n.v, n.w`, "made [init]<1><2>vw"},
		{"forced in source order with outer init", forced + `d = D(y: t("y")!, v: t("v")!, z: t("z")!)
print " ", d.v, d.y, d.z`, "<y><v><z> vyz"},
	}
	for i := 0; i < 50; i++ {
		promotedRun(t, runLesCode, tests)
		if t.Failed() {
			return
		}
	}
	promotedRun(t, runCheckedLesCode, tests)

	// A forced positional argument comes before the promoted one. How often
	// a positional argument is evaluated is not checked here.
	out, err := runLesCode(forced + `d = D("y", t("z")!, v: t("v")!)
print " ", d.v, d.y, d.z`)
	if err != nil || !strings.HasSuffix(out, "<z><v> vyz") {
		t.Fatalf("unexpected result %q, %v", out, err)
	}
}

// A promoted name stays on the outer value where a member lookup would not find
// the field through the embeddings.
func TestPromotedArgKeptOnOuterValue(t *testing.T) {
	promotedRunBoth(t, []promotedCase{
		{"outer method", `struct C:
    M: Int = 1
struct D:
    C
    def M() -> Int: 2
d = D(M: 5)
print d.C.M`, "1"},
		{"two fields at one depth", `struct A:
    v: Int = 1
struct B:
    v: Int = 2
struct D:
    A
    B
d = D(v: 5)
print d.A.v, d.B.v`, "12"},
		{"method and field at one depth", `struct A:
    def v() -> Int: 1
struct B:
    v: Int = 2
struct D:
    A
    B
d = D(v: 5)
print d.B.v`, "2"},
		{"generic struct reached by two paths", `struct C[T]:
    v: Int = 1
struct A:
    C[Int]
struct B:
    C[Int]
struct D:
    A
    B
d = D(v: 5)
print d.A.v, d.B.v`, "11"},
	})
}

// The fields of the embedded struct that are not parameters of its init, and an
// embedded value that an outer constructor passes to init.
func TestPromotedArgThroughInit(t *testing.T) {
	promotedRunBoth(t, []promotedCase{
		{"field that is not a parameter", `struct C:
    v: Int = 1
    w: Int = 1
    def init(self, w: Int = 2):
        self.w = w
struct D:
    C
d = D(v: 5)
print d.v, d.C.v`, "55"},
		{"value from an outer constructor", `struct C:
    v: Int = 1
struct D:
    C
    y: Int = 0
    def init(self, y: Int = 3):
        self.y = y
struct E:
    D
e = E(C: C(v: 2), v: 5)
print e.v, e.D.C.v, e.y`, "553"},
		{"passed value replaced by outer init", `struct C:
    v: Int = 1
struct N:
    C
    y: Int = 0
    def init(self):
        self.C = C(v: 7)
n = N(C: C(v: 2), v: 5)
print n.v, n.C.v`, "77"},
		{"evaluated value replaced by outer init", `struct C:
    v: Int = 1
struct N:
    C
    y: Int = 0
    def init(self):
        if self.C.v > 0:
            self.C = C(v: 7)
n = N(C: C(v: 2), v: 5)
print n.v, " ", n.C.v`, "7 7"},
		{"parameter of an init, from an outer constructor", `struct C:
    v: String = "c"
struct D:
    C
    seen: String = ""
    def init(self, v: String = ""):
        self.seen = v
struct E:
    D
e = E(v: "s")
print e.v, e.D.C.v, e.seen`, "ccs"},
		{"bare name of a struct reached by two paths", `struct C:
    v: Int = 1
struct A:
    C
struct B:
    C
struct D:
    A
    B
    def Bare(): v
d = D(A: A(C: C(v: 5)))
print d.v, d.Bare()`, "55"},
	})
}

func TestPromotedArgWithFailingEmbeddedInit(t *testing.T) {
	const defs = `struct C:
    v: Int = 1
    def init(self, v: Int = 1):
        self.v = 100 / v
struct D:
    C
    y: Int = 0
    def init(self, y: Int = 3):
        self.y = self.v + y
`
	promotedRunBoth(t, []promotedCase{
		{"kept for an outer init", defs + `d = D(v: 0)
print d.v, " ", d.y`, "0 3"},
	})
	promotedRun(t, runLesCode, []promotedCase{
		{"dropped when outer init supplies the value", `struct C:
    v: Int
    def init(self, v: Int):
        self.v = 100 / v
struct D:
    C
    def init(self):
        self.C = C(5)
d = D(v: 0)
print d.v`, "20"},
	})
}

// A generic struct that embeds itself cannot be constructed, but looking for a
// field in its definition ends.
func TestPromotedFromRecursiveEmbedding(t *testing.T) {
	ev := NewEvaluator()
	prog := parser.NewParser(lexer.NewLexer(`struct A:
    B[Int]
struct B[T]:
    B[T]
    v: Int = 1`)).ParseProgram()
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatal(err)
	}
	v, ok := ev.globalEnv.Get("A")
	if !ok {
		t.Fatal("missing A")
	}
	def := Force(v).(*StructDefValue)
	if got := ev.globalEnv.promotedFrom(def, "zz"); got != "" {
		t.Fatalf("expected no embedding, got %q", got)
	}
}

// The type checker matches positional arguments by position, whatever the named
// ones are, so this is not checked.
func TestPromotedArgAfterNamedParameter(t *testing.T) {
	promotedRun(t, runLesCode, []promotedCase{
		{"passed value counted among positional arguments", `struct C:
    v: Int = 1
struct N:
    C
    y: Int = 0
    def init(self, a: Int, y: Int, C: C):
        self.y = y
n = N(0, C(v: 2), y: 3, v: 5)
print n.v, n.C.v, n.y`, "553"},
	})
}

// A copy of an embedded value keeps the observed type arguments.
func TestPromotedArgKeepsTypeEvidence(t *testing.T) {
	prog := parser.NewParser(lexer.NewLexer(`struct C[T]:
    v: T
struct D:
    C[Int]
c = C(v: 1)
d = D(C: c, v: 2)
print d.v`)).ParseProgram()
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
		t.Fatal(err)
	}
	get := func(name string) *StructInstance {
		v, ok := ev.globalEnv.Get(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		return Force(v).(*StructInstance)
	}
	want, got := get("c"), get("d").Embedded["C"]
	if got == want || len(want.typeArgsRep) == 0 || got.typeRep() != want.typeRep() {
		t.Errorf("type evidence of the copy: %v, of the original: %v", got.typeRep(), want.typeRep())
	}
}
