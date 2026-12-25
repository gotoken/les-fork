package eval

// Property tests for the experimental key representations. The reference is
// always TryMakeDictKey of the same binary.

import (
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"testing"

	"les/pkg/ast"
)

var shareModes = []struct {
	name string
	mode int
}{{"node", dictKeyNodes}, {"cached", dictKeyCached}}

var shareHashes = []string{"", "const", "low", "deep", "alt"}

// The full sizes take about half a minute; by default smaller ones run.
var dictFull = flag.Bool("dictfull", false, "run the dictionary key sharing tests at full size")

func dictSize(small, full int) int {
	if *dictFull {
		return full
	}
	return small
}

// useKeyMode sets the switches and restores them when the test ends.
func useKeyMode(t testing.TB, mode, limit int) {
	t.Helper()
	m, l, h := dictKeyMode, dictKeyShortLimit, dictHashMode
	t.Cleanup(func() { dictKeyMode, dictKeyShortLimit, dictHashMode = m, l, h })
	dictKeyMode, dictKeyShortLimit = mode, limit
}

func keyText(k dictKey) string {
	if k.node != nil {
		return k.node.String()
	}
	return k.Key
}

func mustKey(t testing.TB, v Value) dictKey {
	t.Helper()
	k, err := makeKey(v)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

var shareBoxDef = &StructDefValue{
	Name:       "Box",
	TypeParams: []ast.TypeParam{{Name: "T"}},
	FieldOrder: []string{"v"},
	FieldTypes: map[string]string{"v": "T"},
}

var sharePairDef = &StructDefValue{Name: "P", FieldOrder: []string{"x", "yy"}}

type shareGen struct {
	r    *rand.Rand
	pool []Value
	box  bool // a generic struct was built for this item
}

func (g *shareGen) leaf() Value {
	r := g.r
	switch r.Intn(8) {
	case 0:
		return NewIntValue(int64(r.Intn(3)) * []int64{1, 10, 1000}[r.Intn(3)])
	case 1:
		return StringValue([]string{"", "1:", "a", "3:Int1:0", "\xff\x00", "(...)"}[r.Intn(6)])
	case 2:
		return FloatValue([]float64{0, math.Copysign(0, -1), math.NaN(), 0.5}[r.Intn(4)])
	case 3:
		return NilValue{}
	case 4:
		return BytesValue("a")
	case 5:
		if r.Intn(4) == 0 {
			return StringValue(strings.Repeat("long:", 10+r.Intn(70)))
		}
		return StringValue("b")
	}
	return BoolValue(r.Intn(2) == 0)
}

// value returns a random value. Dict keys are built with the current mode, so
// that stored keys may be nodes.
func (g *shareGen) value(depth int) Value {
	r := g.r
	if len(g.pool) > 0 && r.Intn(4) == 0 {
		return g.pool[r.Intn(len(g.pool))]
	}
	if depth == 0 || r.Intn(5) == 0 {
		return g.leaf()
	}
	var v Value
	switch r.Intn(5) {
	case 0:
		d := NewEmptyDict()
		for i := r.Intn(3); i >= 0; i-- {
			k := g.value(min(depth-1, 2))
			dk, err := makeKey(k)
			if err != nil {
				panic(err)
			}
			d = d.set(dk, k, g.value(depth-1))
		}
		v = d
	case 1:
		v = &StructInstance{Def: sharePairDef, Fields: map[string]Value{"x": g.value(depth - 1), "yy": g.value(depth - 1)}}
	case 2:
		g.box = true
		v = &StructInstance{Def: shareBoxDef, Fields: map[string]Value{"v": g.value(depth - 1)}}
	default:
		t := &TupleValue{IsVariadic: r.Intn(8) == 0}
		for i := r.Intn(4); i > 0; i-- {
			t.Elements = append(t.Elements, g.value(depth-1))
		}
		v = t
	}
	g.pool = append(g.pool, v)
	return v
}

func (g *shareGen) item(i int) Value {
	g.pool, g.box = nil, false
	v := g.value(5)
	// Type argument inference does not terminate on a cycle through a generic
	// struct (the string form has the same problem), so those get no cycle.
	if i%20 == 0 && !g.box && len(g.pool) > 0 { // add cycles
		if tv, ok := g.pool[g.r.Intn(len(g.pool))].(*TupleValue); ok {
			tv.Elements = append(tv.Elements, v)
			// The evaluator never changes a tuple; this test does, so drop
			// the keys memoized while the item was being built.
			for _, x := range g.pool {
				keyMemo(x).Store(nil)
			}
		}
	}
	return v
}

// T2: length, bytes, hash, order and equality match the string form.
func TestDictSharingRandomKeys(t *testing.T) {
	n := dictSize(1500, 12000)
	const maxLen = 1 << 16
	ref := func() []dictKey {
		useKeyMode(t, dictKeyFinal, 256)
		g := &shareGen{r: rand.New(rand.NewSource(20261223))}
		out := make([]dictKey, n)
		for i := range out {
			out[i] = mustKey(t, g.item(i))
		}
		return out
	}()
	for _, m := range shareModes {
		for _, limit := range []int{0, 24, 256} {
			t.Run(fmt.Sprintf("%s/L=%d", m.name, limit), func(t *testing.T) {
				useKeyMode(t, m.mode, limit)
				g := &shareGen{r: rand.New(rand.NewSource(20261223))}
				vals := make([]Value, n)
				keys := make([]dictKey, n)
				nodes, skipped := 0, 0
				for i := range keys {
					vals[i] = g.item(i)
				}
				for pass := 0; pass < 2; pass++ { // the second pass sees the memos
					for i := range keys {
						if len(ref[i].Key) > maxLen {
							skipped++
							continue
						}
						k := mustKey(t, vals[i])
						keys[i] = k
						if k.node != nil {
							nodes++
							if k.node.big != nil || k.node.size != uint64(len(ref[i].Key)) {
								t.Fatalf("item %d: length %s, want %d", i, k.node.lengthString(), len(ref[i].Key))
							}
						}
						if k.Type != ref[i].Type || keyText(k) != ref[i].Key {
							t.Fatalf("item %d: key %.200q, want %.200q", i, keyText(k), ref[i].Key)
						}
						if hashKey(k) != hashDictKey(ref[i].DictKey) {
							t.Fatalf("item %d: hash differs for %.200q", i, ref[i].Key)
						}
					}
				}
				r := rand.New(rand.NewSource(1))
				equal, unequal := 0, 0
				for c := 0; c < dictSize(30000, 300000); c++ {
					i, j := r.Intn(n), r.Intn(n)
					if c%3 == 0 { // near neighbours in the reference order are likelier equal
						j = i
					}
					a, b := keys[i], keys[j]
					if len(ref[i].Key) > maxLen || len(ref[j].Key) > maxLen || a.Type != b.Type {
						continue
					}
					want := strings.Compare(ref[i].Key, ref[j].Key)
					// Against the other key, and against its string form.
					for _, o := range []dictKey{b, {DictKey: ref[j].DictKey}} {
						if got := compareKeys(a.Key, a.node, o.Key, o.node); got != want {
							t.Fatalf("order of %d, %d: got %d, want %d", i, j, got, want)
						}
						if got := equalKeys(a.Key, a.node, o.Key, o.node); got != (want == 0) {
							t.Fatalf("equality of %d, %d: got %v\n%.200q\n%.200q", i, j, got, ref[i].Key, ref[j].Key)
						}
					}
					if want == 0 {
						equal++
					} else {
						unequal++
					}
				}
				// Equal values built separately.
				g2 := &shareGen{r: rand.New(rand.NewSource(20261223))}
				for i := range keys {
					v := g2.item(i)
					if len(ref[i].Key) > maxLen {
						continue
					}
					k := mustKey(t, v)
					if !equalKeys(k.Key, k.node, keys[i].Key, keys[i].node) || compareKeys(k.Key, k.node, keys[i].Key, keys[i].node) != 0 {
						t.Fatalf("item %d: separately built value differs: %.200q", i, ref[i].Key)
					}
				}
				t.Logf("values=%d skipped=%d node keys=%d pairs equal=%d unequal=%d", n, skipped/2, nodes/2, equal, unequal)
			})
		}
	}
}

// shareTrace runs random dict operations whose keys and values are thunks with
// numbers, and records which are evaluated, in order, and each error.
func shareTrace(seed int64) string {
	r := rand.New(rand.NewSource(seed))
	var log strings.Builder
	next := 0
	var shared []Value
	var thunk func(depth int) Value
	thunk = func(depth int) Value {
		if len(shared) > 0 && r.Intn(5) == 0 {
			return shared[r.Intn(len(shared))]
		}
		next++
		id := next
		var v Value
		fail := r.Intn(25) == 0
		switch c := r.Intn(8); {
		case depth == 0 || c < 2:
			v = NewIntValue(int64(r.Intn(3)))
		case c < 5:
			v = &TupleValue{Elements: []Value{thunk(depth - 1), thunk(depth - 1)}}
		case c == 5:
			v = &StructInstance{Def: sharePairDef, Fields: map[string]Value{"x": thunk(depth - 1), "yy": thunk(depth - 1)}}
		default:
			d := NewEmptyDict()
			d = d.Set(MakeDictKey(NewIntValue(1)), NewIntValue(1), thunk(depth-1))
			d = d.Set(MakeDictKey(NewIntValue(2)), NewIntValue(2), thunk(depth-1))
			v = d
		}
		runs := 0
		th := NewActionThunk(func() (Value, error) {
			if runs++; runs > 1 {
				log.WriteString("TWICE ")
			}
			fmt.Fprintf(&log, "%d ", id)
			if fail {
				return nil, fmt.Errorf("thunk %d failed", id)
			}
			return v, nil
		})
		shared = append(shared, th)
		return th
	}
	d := NewEmptyDict()
	for op := 0; op < 60; op++ {
		var keyv Value
		if len(shared) > 0 && r.Intn(2) == 0 {
			keyv = shared[r.Intn(len(shared))]
		} else {
			keyv = thunk(4)
		}
		val := thunk(2)
		kind := r.Intn(4)
		func() {
			defer func() {
				if p := recover(); p != nil {
					fmt.Fprintf(&log, "[%v] ", p)
					// A thunk that failed stays "being evaluated": drop it.
					shared = nil
					d = NewEmptyDict()
				}
			}()
			k, err := makeKey(keyv)
			if err != nil {
				fmt.Fprintf(&log, "{%v} ", err)
				return
			}
			switch kind {
			case 0:
				d = d.set(k, Force(keyv), val)
			case 1:
				fmt.Fprintf(&log, "has=%v ", d.has(k))
			case 2:
				_, ok := d.get(k)
				fmt.Fprintf(&log, "get=%v ", ok)
			case 3:
				d = d.delete(k)
			}
			fmt.Fprintf(&log, "len=%d; ", d.Len())
		}()
	}
	return log.String()
}

// T3: the same thunks are evaluated, in the same order and at most once.
func TestDictSharingForceOrder(t *testing.T) {
	seeds := dictSize(200, 3000)
	want := make([]string, seeds)
	useKeyMode(t, dictKeyFinal, 256)
	for s := range want {
		want[s] = shareTrace(int64(s))
		if strings.Contains(want[s], "TWICE") {
			t.Fatalf("seed %d: a thunk was evaluated twice", s)
		}
	}
	failures, completed := 0, 0
	for _, w := range want {
		failures += strings.Count(w, "runtime error in thunk")
		completed += strings.Count(w, "len=")
	}
	t.Logf("sequences=%d thunk errors=%d completed operations=%d", seeds, failures, completed)
	for _, m := range shareModes {
		for _, limit := range []int{0, 24, 256} {
			dictKeyMode, dictKeyShortLimit = m.mode, limit
			for s := range want {
				if got := shareTrace(int64(s)); got != want[s] {
					t.Fatalf("%s L=%d seed %d:\n got %s\nwant %s", m.name, limit, s, got, want[s])
				}
			}
		}
	}
}

// T5: old versions of a dict keep their contents.
func TestDictSharingPersistence(t *testing.T) {
	hashes := shareHashes
	if !*dictFull {
		hashes = []string{"", "const"}
	}
	for _, m := range shareModes {
		for _, hash := range hashes {
			t.Run(m.name+"/hash="+hash, func(t *testing.T) {
				useKeyMode(t, m.mode, 16)
				dictHashMode = hash
				r := rand.New(rand.NewSource(7))
				g := &shareGen{r: r}
				var keys []Value
				var texts []string
				for i := 0; i < 80; i++ {
					v := g.item(1)
					dk := MakeDictKey(v)
					keys = append(keys, v)
					texts = append(texts, dk.Type+"\x00"+dk.Key)
				}
				type version struct {
					d    *DictValue
					want map[string]int
				}
				cur := version{NewEmptyDict(), map[string]int{}}
				versions := []version{cur}
				for op := 0; op < dictSize(300, 600); op++ {
					i := r.Intn(len(keys))
					k := mustKey(t, keys[i])
					next := version{cur.d, map[string]int{}}
					for s, n := range cur.want {
						next.want[s] = n
					}
					switch r.Intn(5) {
					case 0:
						next.d = cur.d.delete(k)
						delete(next.want, texts[i])
					case 1:
						other := NewEmptyDict().set(k, keys[i], NewIntValue(int64(op)))
						next.d = cur.d.Merge(other)
						next.want[texts[i]] = op
					default:
						next.d = cur.d.set(k, keys[i], NewIntValue(int64(op)))
						next.want[texts[i]] = op
					}
					cur = next
					versions = append(versions, cur)
				}
				for vi, v := range versions {
					var wantOrder []string
					for s := range v.want {
						wantOrder = append(wantOrder, s)
					}
					sort.Strings(wantOrder) // (Type, Key) order: no Type has a NUL
					es := v.d.SortedEntries()
					if len(es) != len(wantOrder) || v.d.Len() != len(wantOrder) {
						t.Fatalf("version %d: %d entries, want %d", vi, len(es), len(wantOrder))
					}
					for j, e := range es {
						pk := e.publicKey()
						s := pk.Type + "\x00" + pk.Key
						if s != wantOrder[j] || e.val.(IntValue).String() != fmt.Sprint(v.want[s]) {
							t.Fatalf("version %d entry %d differs", vi, j)
						}
					}
					for i := 0; i < len(keys); i += 7 {
						_, want := v.want[texts[i]]
						if got := v.d.has(mustKey(t, keys[i])); got != want {
							t.Fatalf("version %d: has(%d) = %v", vi, i, got)
						}
						typ, key, _ := strings.Cut(texts[i], "\x00")
						if got := v.d.Has(DictKey{typ, key}); got != want {
							t.Fatalf("version %d: Has(string %d) = %v", vi, i, got)
						}
					}
				}
			})
		}
	}
}

// T6: keying a value again, or a part of it first, changes nothing.
func TestDictSharingMemoIndependence(t *testing.T) {
	for _, limit := range []int{0, 24, 256} {
		for _, m := range shareModes {
			for seed := int64(0); seed < int64(dictSize(250, 1500)); seed++ {
				useKeyMode(t, dictKeyFinal, limit)
				build := func() (Value, []Value) {
					g := &shareGen{r: rand.New(rand.NewSource(seed))}
					v := g.item(int(seed))
					return v, g.pool
				}
				ref, _ := build()
				want := MakeDictKey(ref)
				if len(want.Key) > 1<<16 {
					continue
				}
				dictKeyMode = m.mode
				v, parts := build()
				for round := 0; round < 2; round++ {
					k := mustKey(t, v)
					if keyText(k) != want.Key || hashKey(k) != hashDictKey(want) {
						t.Fatalf("%s L=%d seed %d round %d: %.200q, want %.200q", m.name, limit, seed, round, keyText(k), want.Key)
					}
				}
				v, parts = build()
				r := rand.New(rand.NewSource(seed))
				for i := 0; i < len(parts) && i < 3; i++ {
					p := parts[r.Intn(len(parts))]
					k := mustKey(t, p)
					dictKeyMode = dictKeyFinal
					if s := MakeDictKey(p); keyText(k) != s.Key {
						t.Fatalf("%s L=%d seed %d part: %.200q, want %.200q", m.name, limit, seed, keyText(k), s.Key)
					}
					dictKeyMode = m.mode
				}
				if k := mustKey(t, v); keyText(k) != want.Key {
					t.Fatalf("%s L=%d seed %d after parts: %.200q, want %.200q", m.name, limit, seed, keyText(k), want.Key)
				}
			}
		}
	}
}

// Programs in which one value has different keys at different times.
var shareDriftPrograms = map[string]string{
	"generic": `
import json
struct Box[T]:
    v: T
def pick(d): d["a"]
def wrapTuple(x): (x, 1)
def wrapDict(x): {0: x}
def check(wrap):
    b = Box(v: pick(json::Parse("{\"a\": 1}")))
    w = wrap(b)!
    d = {w: "first"}
    print "Len ", d.Len(), " found ", d.Has(w), " ", b.Type(), " again ", d.Set(w, "second").Len(), "\n"
check(|x|: x)
check(wrapTuple)
check(wrapDict)
`,
	"embed": `
struct Inner[T]:
    v: T
struct Outer[T]:
    Inner[T]
    w: T
def wrapTuple(x): (x, 1)
def wrapDict(x): {0: x}
def check(wrap):
    i = Inner(v: 1)
    k = wrap(i)!
    d = {k: "x"}
    print d.Has(k), " ", i.Type(), "\n"
    o = Outer(Inner: i, w: "s")
    print o.w, " ", o.v, "\n"
    print d.Has(k), " ", i.Type(), "\n"
check(|x|: x)
check(wrapTuple)
check(wrapDict)
`,
	"init": `
struct P:
    x: Int = 0
    mode: Int = 0
    def init(a: Int, m: Int):
        self.x = a
        self.mode = m
        w = m == 0 ? self : (m == 1 ? (self, 1) : {0: self})
        d = {w: "in init"}
        print "same state: ", d.Has(w), "\n"
        self.x = a + 1
        v = m == 0 ? self : (m == 1 ? (self, 1) : {0: self})
        print "after self.x=: ", d.Has(v), "\n"
print P(1, 0).x, P(1, 1).x, P(1, 2).x, "\n"
`,
	"cyclic": `
def mk():
    t = (1, t)
    t
a = mk()
b = mk()
print {a: 1}.Has(b), {a: 1}.Has(a), " ", a == b, "\n"
print {a[1]: 1}.Has((1, a)), "\n"
print {(a, 2): 1}.Has((b, 2)), {0: a}.Keys().Len(), "\n"
`,
}

// shareRing returns two different cycles through each other, x = (y, 0) and
// y = (x, 1), wrapped by wrap.
func shareRing(wrap func(Value) Value) (Value, Value) {
	x := &TupleValue{Elements: []Value{nil, NewIntValue(0)}}
	y := &TupleValue{Elements: []Value{x, NewIntValue(1)}}
	x.Elements[0] = y
	return wrap(x), wrap(y)
}

// shareTwice holds values that change between two visits within one key.
var shareTwice = map[string]func() Value{
	// Inference runs before the field is forced, so only the second visit
	// finds the type argument.
	"generic": func() Value {
		th := NewActionThunk(func() (Value, error) { return NewIntValue(1), nil })
		b := &StructInstance{Def: shareBoxDef, Fields: map[string]Value{"v": th}}
		return &TupleValue{Elements: []Value{b, b}}
	},
	// A thunk between the two visits assigns a field of a struct in init.
	"init": func() Value {
		s := &StructInstance{Def: sharePairDef, IsInitializing: true, Fields: map[string]Value{"x": NewIntValue(1)}}
		th := NewActionThunk(func() (Value, error) {
			s.Fields["x"] = NewIntValue(2)
			return NewIntValue(0), nil
		})
		return &TupleValue{Elements: []Value{s, th, s}}
	},
	// y is first met below x, where its reference back to x is a marker.
	"cycle": func() Value {
		x, y := shareRing(func(v Value) Value { return v })
		return &TupleValue{Elements: []Value{x, y}}
	},
}

// T7: values that may not be memoized behave as with string keys.
func TestDictSharingExclusions(t *testing.T) {
	for name, code := range shareDriftPrograms {
		for _, limit := range []int{0, 256} {
			useKeyMode(t, dictKeyFinal, limit)
			want, err := runLesWithVars(nil, code)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for _, m := range shareModes {
				dictKeyMode = m.mode
				got, err := runLesWithVars(nil, code)
				if err != nil || got != want {
					t.Errorf("%s %s L=%d: %v\n got %q\nwant %q", name, m.name, limit, err, got, want)
				}
			}
		}
	}
	for name, mk := range shareTwice {
		for _, m := range shareModes {
			for _, limit := range []int{0, 256} {
				useKeyMode(t, dictKeyFinal, limit)
				want := MakeDictKey(mk())
				dictKeyMode = m.mode
				if k := mustKey(t, mk()); keyText(k) != want.Key {
					t.Errorf("%s twice in one key, %s L=%d: %q, want %q", name, m.name, limit, keyText(k), want.Key)
				}
			}
		}
	}
	wraps := map[string]func(Value) Value{
		"plain": func(v Value) Value { return v },
		"tuple": func(v Value) Value { return &TupleValue{Elements: []Value{v, v}} },
		"dict": func(v Value) Value {
			return NewEmptyDict().Set(MakeDictKey(NewIntValue(0)), NewIntValue(0), v)
		},
	}
	for name, wrap := range wraps {
		for _, m := range shareModes {
			useKeyMode(t, m.mode, 0)
			x, y := shareRing(wrap)
			for _, v := range []Value{x, y, x} {
				k := mustKey(t, v)
				dictKeyMode = dictKeyFinal
				want := MakeDictKey(v)
				dictKeyMode = m.mode
				if keyText(k) != want.Key {
					t.Errorf("ring in %s, %s: %q, want %q", name, m.name, keyText(k), want.Key)
				}
			}
		}
	}
}

// T8: the depth limit, also below a memoized subtree.
func TestDictSharingDepthLimit(t *testing.T) {
	wraps := []func(Value) Value{
		func(v Value) Value { return &TupleValue{Elements: []Value{v}} },
		func(v Value) Value {
			return NewEmptyDict().Set(MakeDictKey(NewIntValue(0)), NewIntValue(0), v)
		},
		func(v Value) Value {
			return &StructInstance{Def: sharePairDef, Fields: map[string]Value{"x": v}}
		},
	}
	build := func(wrap func(Value) Value, v Value, n int) Value {
		for i := 0; i < n; i++ {
			v = wrap(v)
		}
		return v
	}
	outcome := func(v Value) string {
		k, err := makeKey(v)
		if err != nil {
			return "error: " + err.Error()
		}
		return fmt.Sprintf("%s %x", k.Type, hashKey(k))
	}
	for wi, wrap := range wraps {
		depths := []int{maxDictKeyDepth, maxDictKeyDepth + 1}
		subs := []int{100}
		if *dictFull {
			depths = append(depths, maxDictKeyDepth-1)
			subs = []int{0, 1, 100, maxDictKeyDepth}
		}
		for _, depth := range depths {
			for _, sub := range subs {
				sub = min(sub, depth)
				useKeyMode(t, dictKeyFinal, 256)
				want := outcome(build(wrap, NewIntValue(0), depth))
				if ok := !strings.HasPrefix(want, "error"); ok != (depth <= maxDictKeyDepth) {
					t.Fatalf("shape %d depth %d: unexpected reference %.80s", wi, depth, want)
				}
				for _, m := range shareModes {
					for _, limit := range []int{0, 256} {
						dictKeyMode, dictKeyShortLimit = m.mode, limit
						part := build(wrap, NewIntValue(0), sub)
						if sub > 0 {
							mustKey(t, part)
						}
						whole := build(wrap, part, depth-sub)
						// The same subtree also met near the root and then deeper.
						if got := outcome(whole); got != want {
							t.Fatalf("shape %d depth %d sub %d %s L=%d: %.80s, want %.80s", wi, depth, sub, m.name, limit, got, want)
						}
					}
				}
			}
		}
		// One subtree used first at a shallow position and then too deep.
		for _, m := range shareModes {
			deeps := []int{maxDictKeyDepth - 100, maxDictKeyDepth - 99}
			if *dictFull {
				deeps = append(deeps, maxDictKeyDepth-101)
			}
			for _, deep := range deeps {
				useKeyMode(t, dictKeyFinal, 0)
				mk := func() Value {
					part := build(wrap, NewIntValue(0), 100)
					return &TupleValue{Elements: []Value{part, build(wrap, part, deep-1)}}
				}
				want := outcome(mk())
				dictKeyMode = m.mode
				if got := outcome(mk()); got != want {
					t.Fatalf("shape %d reuse at %d, %s: %.80s, want %.80s", wi, deep, m.name, got, want)
				}
			}
		}
	}
}

// T9: keys on both sides of the short key limit.
func TestDictSharingShortKeyBoundary(t *testing.T) {
	for _, limit := range []int{64, 256, 1024} {
		mk := func() []Value {
			var out []Value
			for _, fill := range []string{"a", "b"} {
				for n := limit - 40; n <= limit+2; n++ {
					tv := &TupleValue{Elements: []Value{StringValue(strings.Repeat(fill, n))}}
					out = append(out, tv,
						&TupleValue{Elements: []Value{tv, NewIntValue(1)}},
						NewEmptyDict().Set(MakeDictKey(NewIntValue(0)), NewIntValue(0), tv))
				}
			}
			return out
		}
		useKeyMode(t, dictKeyFinal, limit)
		var want []DictKey
		for _, v := range mk() {
			want = append(want, MakeDictKey(v))
		}
		for _, m := range shareModes {
			dictKeyMode = m.mode
			var keys []dictKey
			lengths := map[int]bool{}
			for _, v := range mk() {
				k := mustKey(t, v)
				keys = append(keys, k)
				lengths[len(keyText(k))-limit] = true
				if (k.node != nil) != (len(keyText(k)) > limit) {
					t.Fatalf("L=%d: a key of length %d has the wrong form", limit, len(keyText(k)))
				}
			}
			if !lengths[-1] || !lengths[0] || !lengths[1] {
				t.Fatalf("L=%d: boundary lengths not covered", limit)
			}
			for i, a := range keys {
				for j, b := range keys {
					if a.Type != b.Type {
						continue
					}
					w := strings.Compare(want[i].Key, want[j].Key)
					if compareKeys(a.Key, a.node, b.Key, b.node) != w || equalKeys(a.Key, a.node, b.Key, b.node) != (w == 0) {
						t.Fatalf("L=%d %s: keys %d and %d compare wrongly", limit, m.name, i, j)
					}
				}
			}
		}
	}
}

// Lengths that do not fit in 64 bits.
func TestDictSharingHugeKeys(t *testing.T) {
	double := func(n int, leaf int64) Value {
		var v Value = NewIntValue(leaf)
		for i := 0; i < n; i++ {
			v = &TupleValue{Elements: []Value{v, v}}
		}
		return v
	}
	for _, m := range shareModes {
		useKeyMode(t, m.mode, 256)
		levels := []int{62, 64, 66, 100}
		if *dictFull {
			levels = []int{56, 62, 64, 66, 100, 1000, maxDictKeyDepth}
		}
		for _, n := range levels {
			a, b, c := mustKey(t, double(n, 0)), mustKey(t, double(n, 0)), mustKey(t, double(n, 1))
			if !equalKeys("", a.node, "", b.node) || hashKey(a) != hashKey(b) || compareKeys("", a.node, "", c.node) >= 0 || equalKeys("", a.node, "", c.node) {
				t.Fatalf("%s: wrong comparison at %d levels", m.name, n)
			}
			if a.node.length().BitLen() < n {
				t.Fatalf("%s: length %s too small at %d levels", m.name, a.node.lengthString(), n)
			}
		}
		if _, err := makeKey(double(maxDictKeyDepth+1, 0)); err == nil {
			t.Fatal("no depth error")
		}
	}
}

// Known difference: on a tree without the embedding fix, embedding a value
// writes type arguments into it, even when its definition has no type
// parameters, so the rule that keeps generic structs from being shared does not
// cover it, and the node modes are not exactly equivalent to the final form.
// This records the difference; it is not a behaviour to keep. With the fix the
// difference has to be gone.
func TestDictSharingKnownEmbeddingDifference(t *testing.T) {
	run := func(file string) string {
		code, err := os.ReadFile("../../experiments/dictkeysharing/les/repro/" + file)
		if err != nil {
			t.Fatal(err)
		}
		out, err := runLesWithVars(nil, string(code))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	useKeyMode(t, dictKeyFinal, 256)
	fixed := !strings.Contains(run("embed_mutation.les"), "Int | String")
	t.Logf("embedding fix present: %v", fixed)
	for _, c := range []struct {
		file    string
		differs map[int]bool
	}{
		{"emb_nongeneric_cached.les", map[int]bool{dictKeyCached: true}},
		{"emb_nongeneric_node.les", map[int]bool{dictKeyNodes: true, dictKeyCached: true}},
	} {
		dictKeyMode = dictKeyFinal
		want := run(c.file)
		for _, m := range shareModes {
			dictKeyMode = m.mode
			expect := !fixed && c.differs[m.mode]
			if got := run(c.file); (got != want) != expect {
				t.Errorf("%s %s: %q, final keys give %q; differs should be %v", c.file, m.name, got, want, expect)
			}
		}
	}
}
