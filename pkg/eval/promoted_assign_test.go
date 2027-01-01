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

// An assignment to a promoted field in init replaces the field in the embedded
// value that owns it, as a copy-update of that value does.

const promotedAssignDefs = `struct Base:
    x: Int = 0
    z: Int = 5
    def Get() -> Int: x
def show(v): (v, 0).Inspect()
def t(k: Int) -> Int:
    print "<", k, ">"
    k
`

func TestPromotedAssign(t *testing.T) {
	promotedRunBoth(t, []promotedCase{
		{"one level", promotedAssignDefs + `struct N:
    Base
    y: Int
    def init(self, y: Int):
        self.x = 1
        self.y = y
n = N(2)
print n.x, n.Base.x, n.Get(), n.y, n.z`, "11125"},
		{"short form, repeated, reading the field", promotedAssignDefs + `struct N:
    Base
    def init(self):
        @x = t(1)
        @x = t(@x + 1)
        print self.x, self.Base.x
n = N()
print show(n)`, "<1><2>22(N(Base: Base(x: 2, z: 5)), 0)"},
		{"two levels", promotedAssignDefs + `struct Mid:
    Base
    w: Int = 3
struct N:
    Mid
    def init(self):
        m = Mid(Base: Base(8), w: 7)
        self.Mid = m
        self.x = 1
        print show(m)
print show(N())`, "(Mid(Base: Base(x: 8, z: 5), w: 7), 0)(N(Mid: Mid(Base: Base(x: 1, z: 5), w: 7)), 0)"},
		{"embedded struct of the embedded struct", promotedAssignDefs + `struct Mid:
    Base
struct N:
    Mid
    def init(self): self.Base = Base(8)
print show(N())`, "(N(Mid: Mid(Base: Base(x: 8, z: 5))), 0)"},
		{"shadowed by an own field", promotedAssignDefs + `struct N:
    Base
    x: Int = 4
    def init(self): self.x = 1
print show(N())`, "(N(Base: Base(x: 0, z: 5), x: 1), 0)"},
		{"the whole value assigned later", promotedAssignDefs + `struct N:
    Base
    def init(self):
        self.x = 1
        self.Base = Base(8)
print show(N())`, "(N(Base: Base(x: 8, z: 5)), 0)"},
		{"embedded value passed to init", promotedAssignDefs + `struct N:
    Base
    def init(self, Base: Base, k: Int = 1): self.x = self.x + k
b = Base(8, 6)
print show(N(b)), show(N(b, z: 3, x: 20)), show(b)`,
			"(N(Base: Base(x: 9, z: 6)), 0)(N(Base: Base(x: 21, z: 3)), 0)(Base(x: 8, z: 6), 0)"},
		{"passed value assigned again", promotedAssignDefs + `struct N:
    Base
    def init(self, Base: Base):
        self.x = 5
        print show(self.Base)
        self.Base = Base
        self.x = self.x + 1
        self.Base = Base
print show(N(Base(8, 6), z: 3))`, "(Base(x: 5, z: 3), 0)(N(Base: Base(x: 8, z: 3)), 0)"},
		{"passed value assigned again by the value", promotedAssignDefs + `struct N:
    Base
    def init(self, Base: Base):
        f = ||:
            self.Base = Base
            4
        self.x = f()
print show(N(Base(8, 6), z: 3))`, "(N(Base: Base(x: 4, z: 3)), 0)"},
		{"passed value assigned again by a method in the value", promotedAssignDefs + `struct N:
    Base
    def Reset(b: Base) -> Int:
        self.Base = b
        4
    def init(self, Base: Base):
        self.x = 1
        self.x = self.Reset(Base)
print show(N(Base(8, 6), z: 3))`, "(N(Base: Base(x: 4, z: 3)), 0)"},
		{"passed value two levels up", promotedAssignDefs + `struct Mid:
    Base
struct N:
    Mid
    def init(self, Mid: Mid):
        self.x = 2
        self.Mid = Mid
        self.z = self.z + 1
print show(N(Mid(), x: 7, z: 3))`, "(N(Mid: Mid(Base: Base(x: 7, z: 4))), 0)"},
		{"from a method that init calls", promotedAssignDefs + `struct N:
    Base
    def Set(): self.x = 5
    def init(self, Base: Base):
        self.Set()
print show(N(Base(8, 6), z: 3))`, "(N(Base: Base(x: 5, z: 3)), 0)"},
		{"in a loop and a block", promotedAssignDefs + `def each(&f):
    f(1)
    f(2)
struct N:
    Base
    def init(self):
        i = 0
        for i < 3:
            self.x = self.x + 1
            i = i + 1
        each() do |k|:
            self.x = self.x * 10 + k
print show(N())`, "(N(Base: Base(x: 312, z: 5)), 0)"},
		{"equality and dictionary key", promotedAssignDefs + `struct N:
    Base
    def init(self, k: Int): self.x = k
    def ==(o: N) -> Bool: self.x == o.x
d = {N(1): "one"}
print N(1) == N(1), N(1) == N(2), N(1).Base.x, d[N(1)], d.Get(N(2), "none")`, "truefalse1onenone"},
		{"inits of the same struct nested", promotedAssignDefs + `struct N:
    Base
    def init(self, k: Int):
        self.x = k
        if k > 0:
            print N(k - 1).x
        self.z = self.x
        print self.x, self.z
print N(2).x`, "00011122" + "2"},
		{"init of the embedded struct runs once, before", `struct Base:
    x: Int
    def init(self, x: Int): print "[B]"
struct N:
    Base
    def init(self):
        print "[N]"
        self.x = 1
print N().x`, "[B][N]1"},
		{"generic", `struct Box[T]:
    v: T
struct N[T]:
    Box[T]
    def init(self, v: T): self.v = v
n = N("s")
print n.v, n.Box.v, n.Type(), n.Box.Type(), n.Box is Box[String], n.Box is Box[Int]`, "ssN[String]Box[String]truefalse"},
	})
}

func TestPromotedAssignErrors(t *testing.T) {
	const noValue = `struct Base:
    x: Int
    def init(self, x: Int):
        self.x = x + 1
        print self.x
struct N:
    Base
    def init(self): self.x = 1
N()
print N().x`
	const noValueBelow = `struct Base:
    x: Int
    def init(self, x: Int):
        self.x = x + 1
        print self.x
struct Mid:
    Base
struct N:
    Mid
    def init(self): self.x = 1
print N().Type()`
	const method = promotedAssignDefs + `struct Mid:
    Base
    def x() -> Int: 7
struct N:
    Mid
    def init(self): self.x = 1
print N().Type()`
	const twoPaths = `struct Box[T]:
    v: T
struct L:
    Box[Int]
struct R:
    Box[Int]
struct N:
    L
    R
    def init(self): self.v = 3
print N().Type()`
	const ambiguous = `struct A:
    x: Int = 1
struct B:
    x: Int = 2
struct N:
    A
    B
    def init(self): self.x = 5
print N().Type()`
	const outside = promotedAssignDefs + `struct N:
    Base
n = N()
n.x = 1`
	// checked is false for the programs that the type checker rejects
	for _, tt := range []struct {
		name, code, want string
		checked          bool
	}{
		{"embedded struct that cannot be created", noValue, "the embedded 'Base' has no value", true},
		{"the same two levels down", noValueBelow, "the embedded 'Base' has no value", true},
		{"after init", outside, "cannot mutate field 'x' of immutable struct 'N'", true},
		{"same generic struct on two paths", twoPaths, "ambiguous selector 'v' on type N (candidates in Box, Box)", true},
		{"method in a middle level", method, "struct 'N' has no field 'x'", false},
		{"ambiguous", ambiguous, "ambiguous selector 'x' on type N (candidates in A, B)", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			run := runLesCode
			if tt.checked {
				run = runCheckedLesCode
			}
			if _, err := run(tt.code); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
			if !tt.checked {
				if _, err := runCheckedLesCode(tt.code); err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("checked: expected %q, got %v", tt.want, err)
				}
			}
		})
	}
}

func TestPromotedAssignAcrossModules(t *testing.T) {
	dir := t.TempDir()
	const lib = `module lib
struct Base:
    x: Int = 0
    def Get() -> Int: x
def Mk() -> Base: Base(7)
struct Mid:
    Base
`
	if err := os.WriteFile(filepath.Join(dir, "lib.les"), []byte(lib), 0600); err != nil {
		t.Fatal(err)
	}
	const code = `import lib
struct N:
    lib::Base
    def init(self):
        self.x = 1
        print self.x, self.Base.x
        self.Base = lib::Mk()
        self.x = self.x + 1
struct M:
    lib::Mid
    def init(self): self.x = 3
struct P:
    lib::Base
    def init(self, Base: lib::Base): self.x = self.x + 1
n = N()
m = M()
p = P(lib::Base(8))
print n.x, n.Base.x, n.Get(), m.x, m.Mid.Base.x, p.x, p.Base.x`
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
		if got, want := strings.TrimSpace(out.String()), "118883399"; got != want {
			t.Errorf("checked=%v: expected %q, got %q", checked, want, got)
		}
	}
}
