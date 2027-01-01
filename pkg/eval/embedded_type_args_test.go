package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func TestEmbeddingKeepsTypeArgs(t *testing.T) {
	const decl = `struct Inner[T]:
    v: T
    def Is(x: Int | String) -> Bool:
        x is T
struct Outer[T]:
    Inner[T]
    w: T
`
	const dyn = "def dyn(x): x\n"
	const nested = `struct Box[T]:
    v: T
struct Inner[T]:
    b: Box[T]
    n: Int = 0
`
	tests := []struct{ name, code, want string }{
		{"construct", decl + `i = Inner(v: 1)
d = {i: "x"}
print d.Has(i), " ", i.Type(), "\n"
o = Outer(Inner: i, w: "s")
print o.w, " ", o.Type(), "\n"
print d.Has(i), " ", i.Type(), "\n"
print o.Inner.Type(), " ", o.Inner is Inner[Int], " ", o.Is(1), " ", o.Is("s"), "\n"
`, `true Inner[Int]
s Outer[Int | String]
true Inner[Int]
Inner[Int] true true false`},
		{"init", decl + `struct Init[T]:
    Inner[T]
    w: T
    def init(x: Inner[T], w: T):
        self.Inner = x
        self.w = w
i = Inner(v: 1)
d = {i: "x"}
o = Init(i, "s")
print o.w, " ", o.Type(), " ", o.Inner.Type(), "\n"
print d.Has(i), " ", i.Type(), "\n"
`, `s Init[Int | String] Inner[Int]
true Inner[Int]`},
		{"copy update", decl + `def widen(a: Outer[Int | String]) -> Outer[Int | String]:
    Outer(a, w: "s")
a = Outer(Inner: Inner(v: 1), w: 2)
b = widen(a)
print b.w, " ", b.Type(), " ", b.Inner.Type(), "\n"
print a.Type(), " ", a.Inner.Type(), "\n"
`, `s Outer[Int | String] Inner[Int]
Outer[Int] Inner[Int]`},
		{"shared", decl + `i = Inner(v: 1)
a = Outer(Inner: i, w: "s")
b = Outer(Inner: i, w: 2.5)
print a.w, " ", b.w, " ", a.Inner.Type(), " ", b.Inner.Type(), " ", i.Type(), "\n"
`, `s 2.5 Inner[Int] Inner[Int] Inner[Int]`},
		{"nested", decl + `struct Top[T]:
    Outer[T]
    z: T
m = Outer(Inner: Inner(v: 1), w: 2)
t = Top(Outer: m, z: "s")
print t.z, " ", t.Type(), " ", t.Outer.Type(), " ", t.Outer.Inner.Type(), "\n"
print m.Type(), " ", m.Inner.Type(), "\n"
`, `s Top[Int | String] Outer[Int] Inner[Int]
Outer[Int] Inner[Int]`},
		{"constraint", `struct C[T: Int]:
    v: T
struct D[T]:
    C[T]
    w: T
o = D(C: C(v: 1), w: "s")
print o.w, " ", o.C.Type(), "\n"
`, `s C[Int]`},
		{"undetermined", `struct Tag[T]:
    n: Int
struct Outer[T]:
    Tag[T]
    w: T
u = Tag(n: 1)
a = Outer(Tag: u, w: 1)
b = Outer(Tag: u, w: "s")
print a.w, " ", b.w, "\n"
print a.Tag.Type(), " ", a.Tag is Tag[Int], " ", a.Tag is Tag[String], "\n"
print b.Tag.Type(), " ", b.Tag is Tag[Int], " ", b.Tag is Tag[String], "\n"
print u.Type(), " ", a.Tag.n, "\n"
`, `1 s
Tag[Int] true false
Tag[String] false true
Tag 1`},
		{"partly undetermined", `struct Pair[A, B]:
    a: A
struct Outer[A, B]:
    Pair[A, B]
    w: A
    z: B
p = Pair(a: 1)
o = Outer(Pair: p, w: "s", z: 1.5)
q = Outer(Pair: p, w: 2, z: "x")
print o.w, " ", o.z, " ", q.w, " ", q.z, "\n"
print o.Type(), " ", o.Pair.Type(), " ", q.Pair.Type(), " ", p.Type(), "\n"
`, `s 1.5 2 x
Outer[Int | String, Float] Pair[Int, Float] Pair[Int, String] Pair`},
		{"partly unknown argument", dyn + decl + `i = Inner(v: (dyn("a"), 1))
o = Outer[(String, Int)](Inner: i, w: ("b", 2))
p = Outer(Inner: i, w: (2, dyn("b")))
print o.w, " ", o.Inner.Type(), " ", i.Type(), "\n"
print p.w, " ", p.Inner.Type(), "\n"
`, `(b, 2) Inner[(String, Int)] Inner[(Unknown, Int)]
(2, b) Inner[(Unknown, Int)]`},
		{"unresolved outer", `struct C[T]:
    v: T
struct D[T]:
    C[T]
struct E[T]:
    C[T]
    w: T
d = D(v: "s")
c = d.C
print d.Type(), " ", c.Type(), "\n"
e = E(C: c, w: "t")
f = E(C: c, w: 1)
print e.w, " ", f.w, " ", e.C.Type(), " ", f.C.Type(), " ", c.Type(), "\n"
`, `D C[Unknown]
t 1 C[String] C[Int] C[Unknown]`},
		{"default type argument", `struct Inner[T, U = Int]:
    v: T
struct Outer[T]:
    Inner[T]
    w: T
i = Inner(v: 1)
o = Outer(Inner: i, w: "s")
a = Outer(w: "s")
print o.w, " ", o.Inner.Type(), " ", i.Type(), "\n"
print a.w, " ", a.Inner.Type(), " ", a.Inner is Inner[String, Int], "\n"
`, `s Inner[Int, Int] Inner[Int, Int]
s Inner[String, Int] true`},
		{"leaked during init", dyn + `struct Inner[T]:
    n: Int = 0
struct Outer[T]:
    Inner[T]
    w: T
    early: Inner[T]
    d: {Inner[T]: Int}
    def init(w: T):
        self.early = self.Inner
        self.d = {self.Inner: 1}
        self.w = w
o = Outer("s")
print o.w, " ", o.Inner.Type(), " ", o.early.Type(), " ", o.d.Has(o.Inner), "\n"
p = Outer(dyn("s"))
print p.w, " ", p.Type(), " ", p.Inner.Type(), " ", p.d.Has(p.early), "\n"
`, `s Inner[String] Inner[String] true
s Outer[String] Inner[String] true`},
		{"self", dyn + `struct Tag[T]:
    name: String = "n"
struct C[T]:
    Tag[Self]
    item: T
c = C(item: dyn(42))
print c.item, " ", c.Tag.Type(), "\n"
d = C(Tag: Tag(name: "x"), item: 42)
print d.item, " ", d.Tag.Type(), "\n"
`, `42 Tag[C[Unknown]]
42 Tag[C[Int]]`},
		{"non-generic outer", `struct Tag[T]:
    n: Int = 0
struct Outer:
    Tag[Int]
u = Tag(n: 1)
o = Outer(Tag: u)
print o.Tag.Type(), " ", o.Tag is Tag[String], " ", u.Type(), "\n"
`, `Tag[Int] false Tag`},
		{"determined declaration in unresolved outer", `struct Tag[T]:
    n: Int = 0
struct Ph[T]:
    Tag[Int]
u = Tag(n: 1)
p = Ph(Tag: u)
print p.Type(), " ", p.Tag.Type(), " ", u.Type(), "\n"
`, `Ph Tag[Int] Tag`},
		{"partly determined declaration", `struct Tag[T]:
    n: Int = 0
struct Ph[T]:
    Tag[(String, T)]
u = Tag(n: 1)
p = Ph(Tag: u)
print p.Tag.Type(), " ", u.Type(), "\n"
`, `Tag[(String, Unknown)] Tag`},
		{"original keeps its observations", dyn + nested + `struct Plain:
    Inner[(String, Int)]
t = (dyn("a"), 1)
b = Box(v: dyn(t))
i = Inner(b: b)
print i.n, " ", b.v[1], "\n"
q = Plain(Inner: i)
print q.n, " ", t[0], "\n"
print {Inner(b: Box(v: ("a", 1))): 1}.Has(i), " ", i is Inner[(String, Int)], " ", i is Inner[(Int, Int)], "\n"
print b.Type(), " ", i.Type(), " ", q.Inner.Type(), "\n"
`, `0 1
0 a
true true false
Box[(String, Int)] Inner[(String, Int)] Inner[(String, Int)]`},
		{"nested values with explicit outer arguments", dyn + `struct Box[T]:
    v: T
    def IsPair(x: (String, Int) | (Int, Int)) -> Bool:
        x is T
struct Inner[T, U]:
    b: Box[T]
    n: Int = 0
struct Outer[T, U]:
    Inner[T, U]
    w: U
t = (dyn("a"), 1)
b = Box(v: dyn(t))
i = Inner(b: b)
print i.n, "\n"
print b.v[1], "\n"
o = Outer[(String, Int), Int](Inner: i, w: 3)
print o.w, "\n"
print t[0], "\n"
print b.Type(), " ", i.Type(), " ", o.Inner.Type(), " ", o.Inner.b.Type(), "\n"
print {b: 1}.Has(Box(v: ("a", 1))), " ", b.IsPair((1, 1)), "\n"
`, `0
1
3
a
Box[(String, Int)] Inner Inner[(String, Int), Int] Box[(String, Int)]
true false`},
		{"user type named Unknown", `struct Unknown:
    z: Int = 3
struct Inner[T]:
    v: T
struct Outer[T]:
    Inner[T]
    n: Int = 0
i = Inner(v: Unknown(z: 1))
o = Outer[Unknown | Int](Inner: i)
print o.Inner.Type(), " ", i.Type(), "\n"
`, `Inner[Unknown] Inner[Unknown]`},
		{"type name containing Unknown", dyn + decl + `struct UnknownThing:
    z: Int = 3
i = Inner(v: dyn(UnknownThing()))
print i.v.z, "\n"
o = Outer(Inner: i, w: "s")
print o.w, " ", o.Inner.Type(), "\n"
`, `3
s Inner[UnknownThing]`},
		{"evaluation count", `struct Inner[T]:
    v: Int
struct Outer[T]:
    Inner[T]
    w: T
def f() -> Int:
    print "f\n"
    7
i = Inner(v: f())
o = Outer(Inner: i, w: "s")
print o.w, " ", o.Inner.Type(), "\n"
print o.v, " ", i.v, " ", o.Inner.v, "\n"
`, `s Inner[String]
f
7 7 7`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runCheckedLesCode(tt.code)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// Embedding must not record inferred type arguments on any existing instance,
// however deeply the embedded value holds it.
func TestEmbeddingTypeArgsModifiesNothing(t *testing.T) {
	const src = `def dyn(x): x
struct Box[T]:
    v: T
struct Inner[T]:
    b: Box[T]
    n: Int = 0
    held: (Box[T], {Int: Box[T]})
struct Deep[T]:
    l: Box[T]
    r: Box[T]
struct Plain:
    Inner[(String, Int)]
struct PlainDeep:
    Deep[(String, Int)]
t = (dyn("a"), 1)
inTuple = Box(v: dyn(t))
inDict = Box(v: dyn(t))
direct = Box(v: dyn(t))
inner = Inner(b: direct, held: (inTuple, {1: inDict}))
shared = Box(v: dyn(t))
mid = Box(v: shared)
deep = Deep(l: mid, r: mid)
print inner.n, " ", inner.b.v[1], " ", inner.held[0].v[1], " ", inner.held[1][1].v[1], "\n"
print deep.l.v.v[1], "\n"
`
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	ev := NewEvaluator()
	ev.SetOutput(&strings.Builder{})
	if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
		t.Fatal(err)
	}
	get := func(name string) Value {
		v, ok := ev.globalEnv.Get(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		return Force(v)
	}
	// snapshot records the evidence of every instance reachable from v through
	// evaluated values.
	var snapshot func(v Value, out *[]string)
	snapshot = func(v Value, out *[]string) {
		v, ok := PeekEvaluated(v)
		if !ok {
			return
		}
		switch v := v.(type) {
		case *StructInstance:
			*out = append(*out, fmt.Sprintf("%s %q %d %v", v.Def.Name, v.TypeArgs, len(v.typeArgsRep), v.IsInitializing))
			for _, name := range v.Def.FieldOrder {
				snapshot(v.Fields[name], out)
			}
		case *TupleValue:
			for _, el := range v.Elements {
				snapshot(el, out)
			}
		case *DictValue:
			v.ForEach(func(_ DictKey, key, val Value) bool {
				snapshot(key, out)
				snapshot(val, out)
				return true
			})
		}
	}
	for _, tt := range []struct{ outer, embedded, value string }{
		{"Plain", "Inner", "inner"},
		{"PlainDeep", "Deep", "deep"},
	} {
		sub := get(tt.value).(*StructInstance)
		var before, after []string
		snapshot(sub, &before)
		outer := &StructInstance{
			Def:      get(tt.outer).(*StructDefValue),
			Fields:   map[string]Value{tt.embedded: sub},
			Embedded: map[string]*StructInstance{tt.embedded: sub},
		}
		fillEmbeddedTypeArgs(outer)
		snapshot(sub, &after)
		if !slices.Equal(before, after) {
			t.Errorf("%s was modified:\n%s\nbefore:\n%s", tt.value, strings.Join(after, "\n"), strings.Join(before, "\n"))
		}
		filled := outer.Embedded[tt.embedded]
		if filled == sub || strings.Join(filled.TypeArgs, ", ") != "(String, Int)" {
			t.Errorf("%s: no filled copy, type arguments %q", tt.value, filled.TypeArgs)
		}
	}
}

// inferredTypeArgs records nothing on the instances it walks, whether a field
// holds one or names it in an unevaluated thunk. It reuses what it has already
// inferred: otherwise the shared chain would take 2^60 steps, and the value that
// holds itself would never finish.
func TestInferredTypeArgsWithMemo(t *testing.T) {
	def := &StructDefValue{
		Name:       "P",
		TypeParams: []ast.TypeParam{{Name: "T"}},
		FieldTypes: map[string]string{"a": "T", "b": "T"},
		FieldOrder: []string{"a", "b"},
	}
	newP := func(v Value) *StructInstance {
		return &StructInstance{Def: def, Fields: map[string]Value{"a": v, "b": v}}
	}
	leaf := newP(NewIntValue(1))
	shared := leaf
	for range 60 {
		shared = newP(shared)
	}
	cyclic := newP(nil)
	cyclic.Fields["a"] = cyclic
	env := NewEnvironment(nil)
	env.Set("leaf", leaf)
	env.Set("holder", newP(leaf))
	byName := newP(&Thunk{Env: env, Expr: &ast.Identifier{Name: "leaf"}})
	byMember := newP(&Thunk{Env: env, Expr: &ast.MemberAccessExpr{
		Target: &ast.Identifier{Name: "holder"}, Member: "a",
	}})
	for _, v := range []*StructInstance{shared, cyclic, byName, byMember} {
		if _, ok := inferredTypeArgs(v, typeArgsMemo{}); !ok || len(v.TypeArgs)+len(leaf.TypeArgs) != 0 {
			t.Errorf("ok=%v, type arguments %q, of the leaf %q", ok, v.TypeArgs, leaf.TypeArgs)
		}
	}
}

// A copy made while the value is still in its init must not stay mutable.
// The type checker is bypassed because it rejects the assignment itself.
func TestEmbeddingTypeArgsCopyIsFrozen(t *testing.T) {
	const code = `struct Tag[T]:
    n: Int
    o: Unknown
    def init(n: Int):
        self.n = n
        self.o = Outer(Tag: self, w: "s")
struct Outer[T]:
    Tag[T]
    w: T
u = Tag(1)
t = u.o.Tag
t.n = 5
`
	_, err := runLesCode(code)
	if err == nil || !strings.Contains(err.Error(), "cannot mutate field 'n'") {
		t.Fatalf("expected a mutation error, got %v", err)
	}
}

// The short name, the qualified name and Embedded must reach the same value,
// also when the undetermined type arguments are filled on a copy.
func TestEmbeddingTypeArgsModuleAliases(t *testing.T) {
	dir := t.TempDir()
	const lib = "module lib\nstruct Inner[T]:\n    n: Int\n"
	if err := os.WriteFile(filepath.Join(dir, "lib.les"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	const src = `import "lib"
struct Outer[T]:
    lib::Inner[T]
    w: T
struct Init[T]:
    lib::Inner[T]
    w: T
    def init(x: lib::Inner[T], w: T):
        self.Inner = x
        self.w = w
u = lib::Inner(n: 1)
i = lib::Inner[Int](n: 1)
plain = Outer(Inner: u, w: "s")
viaInit = Init(u, "s")
auto = Outer(w: "s")
copied = Outer(plain, w: "t")
replaced = Outer(plain, Inner: u)
kept = Outer[Int | String](Inner: i, w: "s")
`
	for _, checked := range []bool{false, true} {
		p := parser.NewParser(lexer.NewLexer(src))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("parse errors: %v", p.Errors())
		}
		ev := NewEvaluator()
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
		get := func(name string) *StructInstance {
			v, ok := ev.globalEnv.Get(name)
			if !ok {
				t.Fatalf("missing %s", name)
			}
			return Force(v).(*StructInstance)
		}
		for _, tt := range []struct{ name, want string }{
			{"plain", "String"}, {"viaInit", "String"}, {"auto", "String"},
			{"copied", "String"}, {"replaced", "String"}, {"kept", "Int"},
		} {
			o := get(tt.name)
			emb := o.Embedded["lib::Inner"]
			for _, k := range []string{"Inner", "lib::Inner"} {
				if got, _ := Force(o.Fields[k]).(*StructInstance); got != emb {
					t.Errorf("checked=%v %s: Fields[%q] is not the embedded value", checked, tt.name, k)
				}
			}
			if got := strings.Join(emb.TypeArgs, ", "); got != tt.want {
				t.Errorf("checked=%v %s: type arguments [%s], want [%s]", checked, tt.name, got, tt.want)
			}
		}
		if get("kept").Embedded["lib::Inner"] != get("i") {
			t.Errorf("checked=%v: a determined value was copied", checked)
		}
		if got := get("u").TypeArgs; len(got) != 0 {
			t.Errorf("checked=%v: type arguments of the original became %v", checked, got)
		}
	}
}
