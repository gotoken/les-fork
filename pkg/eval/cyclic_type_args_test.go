package eval

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/types"
)

// The type arguments of a struct that contains itself are inferred from names
// that end where the value repeats. Not ending there overflows the Go stack.
func TestCyclicTypeArgs(t *testing.T) {
	const decl = `def dyn(x): x
struct Box[T]:
    v: T
struct Pair[A, B]:
    a: A
    b: B
struct Node[T]:
    v: T
    next: Node[T]
struct Wrap[T]:
    Box[T]
struct Holder:
    Pair[Int, (String, Int)]
struct Meth[T]:
    v: T
    def Name() -> String:
        "meth"
`
	const self = decl + `b = Box(v: dyn((1, b)))
print b.v[1].v[0], "\n"
`
	const mutual = decl + `a = Box(v: dyn((1, b)))
b = Pair(a: dyn("s"), b: dyn((2.5, a)))
print a.v[1].b[1].v[0], b.a, "\n"
`
	tests := []struct{ name, code, want string }{
		{"self", self + `print b.Type(), " ", b.Type()`, "1\nBox[(Int, Box)] Box[(Int, Box)]"},
		{"self without a container", decl + `b = Box(v: dyn(b))
print b.v is Int, " ", b.Type()`, "false Box[Box]"},
		{"is", self + `print b is Box[Int], " ", b is Box[(Int, Int)], " ", b is Box, " ", b is Box[(Int, Box)]`,
			"1\nfalse false true true"},
		{"dict key", self + `print {b: 1}.Len(), " ", {b: 2}[b]`, "1\n1 2"},
		{"mutual", mutual + `print a.Type(), " ", b.Type()`, "1s\nBox[(Int, Pair)] Pair[String, (Float, Box)]"},
		{"mutual from the other", mutual + `print b.Type(), " ", a.Type()`, "1s\nPair[String, (Float, Box)] Box[(Int, Pair)]"},
		{"dict value", decl + `b = Box(v: dyn({"k": b, "n": 1}))
print b.v["n"], b.v["k"].v["n"], "\n"
print b.Type()`, "11\nBox[{String: Box | Int}]"},
		{"outside the cycle", self + `o = Pair(a: dyn(b), b: dyn("s"))
print o.a is Box, o.b, "\n"
print o.Type()`, "1\ntrues\nPair[Box[(Int, Box)], String]"},
		{"evaluation is not forced", decl + `def f(x):
    print "forced\n"
    x
b = Box(v: dyn((1, b, f(2))))
print b.v[1] is Box, "\n"
print b.Type()`, "true\nBox[(Int, Box, Unknown)]"},
		{"undetermined inside", decl + `def f(x): x
o = Box(v: dyn(Box(v: f(1))))
print o.v is Box, "\n"
print o.Type()`, "true\nBox[Box]"},
		// The type argument of a is known only through m.
		{"node", decl + `def f(x): x
n = Node(v: dyn((f(2), 1)[0]), next: dyn(m))
m = Node(v: dyn(1), next: dyn(n))
print m.v, m.next is Node, n.next is Node, "\n"
print n.Type(), " ", m.Type()`, "1truetrue\nNode[Int] Node[Int]"},
		// The type argument of a is known one round before that of b.
		{"arguments known in different rounds", decl + `def f(x): x
struct Two[C, D]:
    c: Node[C]
    d: Node[D]
a = Node(v: f(1), next: f(w))
b = Node(v: f((f(2), 1)[0]), next: f(a))
w = Two(c: f(a), d: f(b))
print a.v, a.next is Two, b.next is Node, w.c is Node, w.d is Node, "\n"
print w.Type(), " ", b.Type()`, "1truetruetruetrue\nTwo[Int, Int] Node[Int]"},
		{"embedded value in the cycle", decl + `b = Box(v: dyn((1, w)))
w = Wrap(Box: b)
print w.v[1].v[0], "\n"
print w.Type(), " ", b.Type(), " ", w.Box.Type()`, "1\nWrap[(Int, Wrap)] Box[(Int, Wrap)] Box[(Int, Wrap)]"},
		{"cycle through an embedded value", decl + `p = Pair(a: dyn((1, o)), b: dyn("s"))
o = Wrap(Box: Box(v: dyn(p)))
print o.v.a[1].v.b, "\n"
print o.Type(), " ", p.Type(), " ", o.Box.Type()`, "s\nWrap[Pair] Pair[(Int, Wrap), String] Box[Pair]"},
		{"method call first", decl + `m = Meth(v: dyn((1, m)))
print m.v[1].v[0], "\n"
print m.Name(), " ", m.Type()`, "1\nmeth Meth[(Int, Meth)]"},
		// The embedded value keeps the argument it has: the tuple is not an Int.
		{"partly unknown argument embedded", decl + `p = Pair(a: dyn((1, p)), b: dyn((dyn(0), 1)))
print p.a[1].b[1], "\n"
o = Holder(Pair: p)
print o.Pair.Type()`, "1\nPair[(Int, Pair), (String, Int)]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !inDictKeyChild(t) {
				return
			}
			wantLesOutput(t, nil, tt.code, tt.want)

			if out, err := runCheckedLesCode(tt.code); err != nil || strings.TrimSpace(out) != tt.want {
				t.Errorf("checked: got %q, %v; want %q", out, err, tt.want)
			}
		})
	}
}

// A ring of R[A, C] in which only one value of C is known. The tuple a is bound
// to bare names at once and C is taken from the next member later. Replacing a by
// full names then would double the names with every member.
func TestCyclicTypeArgsRing(t *testing.T) {
	if !inDictKeyChild(t) {
		return
	}
	for _, n := range []int{3, 60} {
		var code strings.Builder
		code.WriteString(`def f(x): x
struct R[A, C]:
    a: A
    v: C
    n: R[Int, C]
`)
		for i := range n {
			v := "f((f(2), 1)[0])"
			if i == 0 {
				v = "f(1)"
			}
			prev := (i + n - 1) % n
			fmt.Fprintf(&code, "r%d = R(a: f((r%d, r%d)), v: %s, n: f(r%d))\n", i, prev, prev, v, prev)
		}
		for i := range n {
			fmt.Fprintf(&code, "print r%d.a[0] is R, r%d.n is R\n", i, i)
		}
		code.WriteString(`print r0.v, "\n"` + "\n") // the other values stay unknown
		for first := range n {
			query := code.String()
			for i := range n {
				query += fmt.Sprintf("print r%d.Type(), \";\"\n", (first+i)%n)
			}
			out, err := runLesWithVars(nil, query)
			_, names, _ := strings.Cut(out, "\n")
			if want := strings.Repeat("R[(R, R), Int];", n); err != nil || names != want {
				t.Fatalf("%d members, from %d: %.300q, %v", n, first, names, err)
			}
			if n > 3 {
				break // one order is enough for the long ring
			}
		}
	}
}

// A later round keeps what the fields bound before, also a partly unknown value
// of a parameter with a default, and builds a default again from the arguments
// that it found.
func TestCyclicTypeArgsDefaults(t *testing.T) {
	const code = `def f(x): x
struct G[C, D = Int]:
    v: C
    d: D
    n: G[C]
struct E[C, L = (C, C)]:
    v: C
    n: E[C]
g = G(v: f((f(2), 1)[0]), d: f((f(0), h)), n: f(h))
h = G(v: f(1), d: f(0), n: f(g))
x = E(v: f((f(2), 1)[0]), n: f(y))
y = E(v: f(1), n: f(x))
print g.d[1] is G, g.n is G, h.n is G, h.v, h.d, x.n is E, y.n is E, y.v, "\n"
print g.Type(), "; ", x.Type()`
	if !inDictKeyChild(t) {
		return
	}
	wantLesOutput(t, nil, code, "truetruetrue10truetrue1\nG[Int, (Unknown, G)]; E[Int, (Int, Int)]")
}

// Those solved in a round are not visible to the others of the same round: h
// takes its argument from m, solved before, and not from k, solved with h.
func TestCyclicTypeArgsRounds(t *testing.T) {
	if !inDictKeyChild(t) {
		return
	}
	const code = `def f(x): x
struct N[T]:
    v: T
    p: N[T]
    q: N[T]
m = N(v: f(1), p: f(h), q: f(h))
s = N(v: f("s"), p: f(h), q: f(h))
k = N(v: f((f(2), 1)[0]), p: f(s), q: f(s))
h = N(v: f((f(2), 1)[0]), p: f(m), q: f(k))
print m.v, s.v, m.p is N, s.p is N, k.p is N, h.p is N, h.q is N, "\n"
print h.Type(), " ", k.Type()`
	for range 50 { // the order within a round follows map order
		wantLesOutput(t, nil, code, "1struetruetruetruetrue\nN[Int] N[String]")
	}
}

// typedDef returns a generic struct with one type parameter, T, and fields of
// the given types.
func typedDef(name string, fields map[string]types.Type) *StructDefValue {
	return &StructDefValue{
		Name:       name,
		TypeParams: []ast.TypeParam{{Name: "T"}},
		StructType: &types.StructType{Name: name, Fields: fields},
	}
}

// A traversal that must not modify instances does not record in the rounds
// either.
func TestCyclicTypeArgsNotRecorded(t *testing.T) {
	if !inDictKeyChild(t) {
		return
	}
	param := &types.TypeParamType{Name: "T"}
	def := typedDef("Node", map[string]types.Type{
		"v": param, "next": &types.StructType{Name: "Node", TypeArgs: []types.Type{param}},
	})
	unsolved := &StructInstance{Def: def}
	solved := &StructInstance{Def: def, Fields: map[string]Value{"v": NewIntValue(1), "next": unsolved}}
	unsolved.Fields = map[string]Value{"v": &Thunk{Expr: &ast.CallExpr{}}, "next": solved}
	got := (&typeArgsMemo{}).visit(unsolved)
	if !got.determined || strings.Join(got.typeArgs, ",") != "Int" {
		t.Errorf("determined=%v, type arguments %q", got.determined, got.typeArgs)
	}
	if len(unsolved.TypeArgs)+len(solved.TypeArgs) != 0 {
		t.Errorf("recorded %q and %q", unsolved.TypeArgs, solved.TypeArgs)
	}
}

// Every order of asking for the types gives the same ones, whatever order the
// fields are visited in. No two fields give different types for one parameter:
// either could then win, as for values without cycles.
func TestCyclicTypeArgsOrder(t *testing.T) {
	if !inDictKeyChild(t) {
		return
	}
	box := &StructDefValue{
		Name:       "Box",
		TypeParams: []ast.TypeParam{{Name: "A"}, {Name: "B"}},
		FieldTypes: map[string]string{"a": "A", "b": "B"},
	}
	param := &types.TypeParamType{Name: "T"}
	nodeOfT := &types.StructType{Name: "Node", TypeArgs: []types.Type{param}}
	node := typedDef("Node", map[string]types.Type{
		"v": param, "next": &types.TupleType{IsVariadic: true, Elems: []types.Type{nodeOfT}},
	})
	build := func(seed int64) []*StructInstance {
		r := rand.New(rand.NewSource(seed))
		insts := make([]*StructInstance, 2+r.Intn(5))
		for i := range insts {
			insts[i] = &StructInstance{Def: []*StructDefValue{box, node}[r.Intn(2)]}
		}
		leaf := func() Value {
			if r.Intn(3) == 0 {
				return NewIntValue(1)
			}
			return &Thunk{Expr: &ast.CallExpr{}} // of an unknown type
		}
		for _, inst := range insts {
			other := func() Value { return insts[r.Intn(len(insts))] }
			if inst.Def == node {
				next := &TupleValue{Elements: []Value{other()}, IsVariadic: true}
				inst.Fields = map[string]Value{"v": leaf(), "next": next}
				continue
			}
			inst.Fields = map[string]Value{
				"a": &TupleValue{Elements: []Value{leaf(), other()}},
				"b": NewDictValue(map[DictKey]Value{{Type: "Int", Key: "1"}: other()}),
			}
		}
		return insts
	}
	names := func(insts []*StructInstance, order []int) string {
		res := make([]string, len(insts))
		for _, i := range order {
			res[i] = typeNameOf(insts[i])
		}
		return strings.Join(res, "\n")
	}
	for seed := range int64(500) {
		insts := build(seed)
		want := names(insts, rand.Perm(len(insts)))
		if again := names(insts, rand.Perm(len(insts))); again != want {
			t.Fatalf("seed %d: asked again:\n%s\nfirst:\n%s", seed, again, want)
		}
		for range 5 {
			insts := build(seed)
			if got := names(insts, rand.Perm(len(insts))); got != want {
				t.Fatalf("seed %d: in another order:\n%s\nfirst:\n%s", seed, got, want)
			}
		}
	}
}

// Shared instances whose type arguments are not determined are visited once.
func TestTypeArgsOfSharedUndetermined(t *testing.T) {
	if !inDictKeyChild(t) {
		return
	}
	def := &StructDefValue{
		Name:       "Tree",
		TypeParams: []ast.TypeParam{{Name: "T"}},
		FieldTypes: map[string]string{"l": "Tree[T]", "r": "Tree[T]"},
	}
	var v Value = NewIntValue(1)
	for range 60 {
		v = &StructInstance{Def: def, Fields: map[string]Value{"l": v, "r": v}}
	}
	if got := typeNameOf(v); got != "Tree" {
		t.Errorf("got %q", got)
	}
}
