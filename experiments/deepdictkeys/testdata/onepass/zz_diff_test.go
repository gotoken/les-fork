package eval

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"les/pkg/ast"
)

// node describes a value; build makes a fresh copy, so that each
// implementation starts from the same unevaluated state.
type node struct {
	kind  string
	i     int
	s     string
	kids  []*node
	lazy  int // number of thunks around the value
	fail  string
	id    int
	up    int // for "back": how many ancestors to go up
	multi *node
}

type world struct {
	log   []string
	anc   []*Value
	insts []*StructInstance
	thks  []*Thunk
	share map[*node]Value
}

type logged struct {
	w  *world
	id int
}

func (l logged) String() string {
	l.w.log = append(l.w.log, fmt.Sprintf("String%d", l.id))
	return fmt.Sprintf("v:%d", l.id%3)
}

// At most one field has a type to infer from: inference visits FieldTypes in map
// order, which would make even the reference implementation nondeterministic.
var (
	dDefs = []*StructDefValue{
		{Name: "A", FieldOrder: []string{"x", "y"}},
		{Name: "B", FieldOrder: []string{"Base", "n"}, EmbeddedNames: []string{"Base"}},
		{Name: "G", TypeParams: []ast.TypeParam{{Name: "T"}}, FieldOrder: []string{"v"}, FieldTypes: map[string]string{"v": "T"}},
		{Name: "H", TypeParams: []ast.TypeParam{{Name: "T"}, {Name: "U", Default: "Int"}}, FieldOrder: []string{"v", "w"}, FieldTypes: map[string]string{"v": "T"}},
		{Name: "Empty"},
	}
	opaques = []*StructInstance{
		{Def: &StructDefValue{Name: "Handle"}, Fields: map[string]Value{"m": NilValue{}}},
		{Fields: map[string]Value{}},
	}
	closures = []Value{&Closure{}, &BuiltinFunc{}, &ModuleValue{}, &InterfaceDefValue{}}
	errBoom  = errors.New("boom")
)

func (w *world) build(n *node) Value {
	if n.kind == "ref" {
		if v, ok := w.share[n.multi]; ok {
			return v
		}
		return w.build(n.multi)
	}
	var v Value
	slot := new(Value)
	container := true
	kid := func(i int) Value { return w.build(n.kids[i]) }
	w.anc = append(w.anc, slot)
	switch n.kind {
	case "tuple", "vtuple":
		t := &TupleValue{IsVariadic: n.kind == "vtuple"}
		*slot = t
		for i := range n.kids {
			t.Elements = append(t.Elements, kid(i))
		}
		v = t
	case "dict":
		d := NewEmptyDict()
		for i := range n.kids {
			k := Value(NewIntValue(int64((i*7 + n.i) % 13)))
			if i%2 == 1 {
				k = &TupleValue{Elements: []Value{StringValue("k:" + strconv.Itoa(i)), NilValue{}}}
			}
			dk, _ := baseKey(k)
			d = d.Set(dk, k, kid(i))
		}
		*slot = d
		v = d
	case "struct":
		def := dDefs[n.i%len(dDefs)]
		s := &StructInstance{Def: def, Fields: map[string]Value{}}
		*slot = s
		for i, f := range def.FieldOrder {
			if i < len(n.kids) {
				s.Fields[f] = kid(i)
			}
		}
		w.insts = append(w.insts, s)
		v = s
	default:
		container = false
	}
	w.anc = w.anc[:len(w.anc)-1]
	if !container {
		switch n.kind {
		case "int":
			v = NewIntValue(int64(n.i))
		case "float":
			v = []Value{FloatValue(0), FloatValue(math.Copysign(0, -1)), FloatValue(math.NaN()), FloatValue(math.Inf(1)), FloatValue(1e21), FloatValue(float64(n.i) / 7)}[n.i%6]
		case "str":
			v = StringValue(n.s)
		case "bytes":
			v = BytesValue(n.s)
		case "bool":
			v = BoolValue(n.i%2 == 0)
		case "nil":
			v = []Value{NilValue{}, nil, (*TupleValue)(nil), (*DictValue)(nil), (*StructInstance)(nil), (*RegexValue)(nil), (*StructDefValue)(nil)}[n.i%7]
		case "re":
			v = &RegexValue{Pattern: n.s, Flags: "i"}
		case "match":
			v = &MatchValue{Target: n.s, Spans: [][2]int{{0, n.i}}}
		case "def":
			v = dDefs[n.i%len(dDefs)]
		case "sdef": // a specialized definition, with type arguments of various lengths
			o := dDefs[2]
			v = &StructDefValue{Name: o.Name, Origin: o, TypeArgs: []string{strings.Repeat("x", n.i%200), "Int"}}
		case "fn":
			v = closures[n.i%len(closures)]
		case "opaque":
			v = opaques[n.i%len(opaques)]
		case "logged":
			v = logged{w, n.id}
		case "back":
			if len(w.anc) == 0 {
				v = NilValue{}
				break
			}
			p := w.anc[len(w.anc)-1-n.up%len(w.anc)]
			t := NewActionThunk(func() (Value, error) { w.log = append(w.log, "back"); return *p, nil })
			w.thks = append(w.thks, t)
			return t
		}
	}
	if n.fail != "" || n.lazy > 0 {
		l := n.lazy
		if l == 0 {
			l = 1
		}
		for i := 0; i < l; i++ {
			inner, i := v, i
			t := NewActionThunk(func() (Value, error) {
				w.log = append(w.log, fmt.Sprintf("force%d.%d", n.id, i))
				if i == 0 {
					switch n.fail {
					case "error":
						return nil, fmt.Errorf("%w %d", errBoom, n.id)
					case "panic":
						panic(fmt.Sprintf("raw panic %d", n.id))
					case "panicerr":
						panic(errBoom)
					case "limiterr":
						return nil, ErrDictKeyTooDeep
					case "exit":
						panic(&ExitError{Code: n.id % 256})
					case "nested": // builds another key while this one is under way
						w.log = append(w.log, "nested")
						_, err := baseKey(chainD(n.id%20, NewIntValue(1)))
						return inner, err
					}
				}
				return inner, nil
			})
			w.thks = append(w.thks, t)
			v = t
		}
	}
	w.share[n] = v
	return v
}

func chainD(d int, leaf Value) Value {
	for i := 0; i < d; i++ {
		leaf = &TupleValue{Elements: []Value{leaf, NewIntValue(0)}}
	}
	return leaf
}

type gen struct {
	r   *rand.Rand
	id  int
	all []*node
	// budget bounds the expanded size, counting shared parts every time.
	back bool
}

var strs = []string{"", "a", "1:", "(...)", "{...}", "5:Tuple", "3:Int1:0", "val:", strings.Repeat("z", 120), "\x00\xff", "日本"}

func (g *gen) leaf() *node {
	g.id++
	ks := []string{"int", "int", "int", "float", "str", "str", "bytes", "bool", "nil", "re", "match", "def", "fn", "opaque", "logged"}
	if g.back {
		ks = append(ks, "back")
	}
	return &node{kind: ks[g.r.Intn(len(ks))], i: g.r.Intn(1200), s: strs[g.r.Intn(len(strs))], id: g.id, up: g.r.Intn(4)}
}

func (g *gen) deco(n *node) *node {
	if n.kind != "back" && g.r.Intn(3) == 0 {
		n.lazy = 1 + g.r.Intn(2)
	}
	return n
}

func (g *gen) wrap(kids ...*node) *node {
	g.id++
	k := []string{"tuple", "tuple", "vtuple", "dict", "struct", "struct"}[g.r.Intn(6)]
	return g.deco(&node{kind: k, i: g.r.Intn(100), kids: kids, id: g.id})
}

func (g *gen) tree(d int) *node {
	if d == 0 || g.r.Intn(4) == 0 {
		return g.deco(g.leaf())
	}
	var kids []*node
	for i := g.r.Intn(4); i > 0; i-- {
		if !g.back && len(kids) > 0 && g.r.Intn(6) == 0 {
			kids = append(kids, &node{kind: "ref", multi: kids[0]})
			continue
		}
		kids = append(kids, g.tree(d-1))
	}
	return g.wrap(kids...)
}

// spine wraps n in levels, with small siblings before and after.
func (g *gen) spine(n *node, levels int) *node {
	for i := 0; i < levels; i++ {
		switch g.r.Intn(8) {
		case 0:
			n = g.wrap(g.deco(g.leaf()), n)
		case 1:
			n = g.wrap(n, g.deco(g.leaf()))
		default:
			n = g.wrap(n)
		}
		// Only definitions with two fields, so that the spine is not cut off;
		// generic ones are rare because their keys grow quadratically.
		n.i = []int{0, 1}[g.r.Intn(2)]
		if g.r.Intn(60) == 0 {
			n.i = 3
		}
	}
	return n
}

func collect(n *node, out *[]*node) {
	if n.kind == "ref" {
		return
	}
	*out = append(*out, n)
	for _, k := range n.kids {
		collect(k, out)
	}
}

type outcome struct {
	key      DictKey
	err      string
	panicked string
	log      []string
	typeArgs [][]string
	forced   []bool
}

func run(n *node, f func(Value) (DictKey, error)) (o outcome) {
	w := &world{share: map[*node]Value{}}
	v := w.build(n)
	func() {
		defer func() {
			if r := recover(); r != nil {
				o.panicked = fmt.Sprintf("%T %v", r, r)
				if e, ok := r.(*ExitError); ok {
					o.panicked = fmt.Sprintf("exit %d", e.Code)
				}
			}
		}()
		k, err := f(v)
		o.key = k
		if err != nil {
			o.err = err.Error()
		}
	}()
	o.log = w.log
	for _, s := range w.insts {
		o.typeArgs = append(o.typeArgs, s.TypeArgs)
	}
	for _, t := range w.thks {
		o.forced = append(o.forced, t.Evaluated, t.Evaluating)
	}
	return o
}

func diffOutcome(a, b outcome) string {
	for _, c := range []struct {
		n    string
		x, y any
	}{{"key", a.key, b.key}, {"err", a.err, b.err}, {"panic", a.panicked, b.panicked}, {"log", a.log, b.log}, {"typeArgs", a.typeArgs, b.typeArgs}, {"forced", a.forced, b.forced}} {
		if !reflect.DeepEqual(c.x, c.y) {
			return fmt.Sprintf("%s:\n %.600v\n %.600v", c.n, c.x, c.y)
		}
	}
	return ""
}

func TestDiffRandom(t *testing.T) {
	N := 20000
	if s := os.Getenv("DIFF_N"); s != "" {
		N, _ = strconv.Atoi(s)
	}
	stat := map[string]int{}
	fails := []string{"error", "panic", "panicerr", "limiterr", "exit", "nested"}
	for i := 0; i < N; i++ {
		g := &gen{r: rand.New(rand.NewSource(int64(20261223 + i))), back: i%3 == 0}
		n := g.tree(1 + g.r.Intn(5))
		levels := 0
		switch i % 5 {
		case 1:
			levels = 60 + g.r.Intn(60)
		case 2:
			levels = 150 + g.r.Intn(300)
		}
		if i%500 == 499 {
			levels = 4085 + g.r.Intn(16)
		}
		n = g.spine(n, levels)
		var all []*node
		collect(n, &all)
		// The plain value, then a failure placed at random positions; every
		// position for small values.
		type trial struct {
			at   *node
			kind string
		}
		trials := []trial{{}}
		if len(all) <= 12 && i%4 == 0 {
			for _, a := range all {
				trials = append(trials, trial{a, fails[g.r.Intn(len(fails))]})
			}
		} else {
			trials = append(trials, trial{all[g.r.Intn(len(all))], fails[g.r.Intn(len(fails))]})
		}
		for _, tr := range trials {
			if tr.at != nil {
				if tr.at.kind == "back" {
					continue
				}
				tr.at.fail = tr.kind
			}
			ref := run(n, prevKey)
			got := run(n, TryMakeDictKey)
			if d := diffOutcome(ref, got); d != "" {
				t.Fatalf("seed %d levels %d vs first fix: %s", i, levels, d)
			}
			stat["vs prev"]++
			if levels > 101 {
				stat["vs prev (more than 101 levels)"]++
			}
			if levels > 4000 {
				stat["vs prev (4085-4105 levels)"]++
			}
			switch {
			case ref.err != "":
				stat["limit error"]++
			case ref.panicked != "":
				stat["panic "+strings.SplitN(ref.panicked, " ", 2)[0]]++
			default:
				stat["key"]++
			}
			if levels == 0 {
				if d := diffOutcome(run(n, baseKey), got); d != "" {
					t.Fatalf("seed %d vs base: %s", i, d)
				}
				stat["vs base"]++
			} else if levels < 95 { // spine plus tree stays within 101 levels
				if d := diffOutcome(run(n, baseKey), got); d != "" {
					t.Fatalf("seed %d levels %d vs base: %s", i, levels, d)
				}
				stat["vs base (61-100 levels)"]++
			}
			if tr.at != nil {
				tr.at.fail = ""
			}
		}
	}
	t.Logf("%v", stat)
}

// Order of DictKeys as used by SortedEntries follows from byte equality; this
// checks framing at the points where the decimal width of a length changes.
func TestDiffPrefixWidths(t *testing.T) {
	for n := 0; n <= 1100; n++ {
		for d := 1; d <= 5; d++ {
			v := chainD(d, StringValue(strings.Repeat("x", n)))
			a, _ := prevKey(v)
			b, err := TryMakeDictKey(v)
			if a != b || err != nil {
				t.Fatal(n, d, err)
			}
		}
	}
	for _, n := range []int{9970, 9980, 9990, 9999, 10000, 99970, 99980, 99990, 100000, 999980, 1000000} {
		for k := n - 5; k < n+5; k++ {
			v := chainD(3, StringValue(strings.Repeat("x", k)))
			a, _ := prevKey(v)
			if b, _ := TryMakeDictKey(v); a != b {
				t.Fatal(k)
			}
		}
	}
}

// Chains of generic structs, whose type arguments grow with every level.
func TestDiffGeneric(t *testing.T) {
	N := 3000
	if s := os.Getenv("DIFF_GENERIC_N"); s != "" {
		N, _ = strconv.Atoi(s)
	}
	stat := map[string]int{}
	fails := []string{"error", "panic", "panicerr", "limiterr", "exit", "nested"}
	for i := 0; i < N; i++ {
		g := &gen{r: rand.New(rand.NewSource(int64(20261223 + i)))}
		n := g.deco(g.leaf())
		if i%10 == 0 {
			g.id++
			n = &node{kind: "sdef", i: g.r.Intn(200), id: g.id}
		}
		levels := 1 + g.r.Intn(95)
		if i%3 == 1 {
			levels = 100 + g.r.Intn(200)
		}
		for l := 0; l < levels; l++ {
			g.id++
			switch g.r.Intn(12) {
			case 0:
				n = g.wrap(g.deco(g.leaf()), n)
			case 1, 2: // H[T, U=Int], with a sibling after the chain
				n = g.deco(&node{kind: "struct", i: 3, kids: []*node{n, g.deco(g.leaf())}, id: g.id})
			case 3: // two generic fields that share a subtree
				n = g.deco(&node{kind: "struct", i: 3, kids: []*node{n, {kind: "ref", multi: n}}, id: g.id})
				if l > 6 {
					n = g.deco(&node{kind: "struct", i: 2, kids: n.kids[:1], id: g.id})
				}
			default:
				n = g.deco(&node{kind: "struct", i: 2, kids: []*node{n}, id: g.id})
			}
		}
		var all []*node
		collect(n, &all)
		trials := []*node{nil, all[g.r.Intn(len(all))]}
		for _, at := range trials {
			if at != nil {
				at.fail = fails[g.r.Intn(len(fails))]
			}
			ref := run(n, prevKey)
			got := run(n, TryMakeDictKey)
			if d := diffOutcome(ref, got); d != "" {
				t.Fatalf("seed %d levels %d vs first fix: %s", i, levels, d)
			}
			stat["vs prev"]++
			long := false
			for _, args := range got.typeArgs {
				for _, a := range args {
					long = long || len(a) >= 64
				}
			}
			if long {
				stat["with a type argument of 64 bytes or more"]++
			}
			if ref.err != "" || ref.panicked != "" {
				stat["error or panic"]++
			}
			if levels <= 95 {
				if d := diffOutcome(run(n, baseKey), got); d != "" {
					t.Fatalf("seed %d levels %d vs base: %s", i, levels, d)
				}
				stat["vs base"]++
			}
			if at != nil {
				at.fail = ""
			}
		}
	}
	t.Logf("%v", stat)
}
