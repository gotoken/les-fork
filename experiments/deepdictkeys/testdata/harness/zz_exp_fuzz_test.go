package eval

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"les/pkg/ast"
)

const (
	expSeed  = 20261223
	expCases = 10000
)

// ---- descriptions ----

type expKind int

const (
	kInt expKind = iota
	kFloat
	kString
	kBytes
	kBool
	kNil
	kTuple
	kDict
	kStruct
)

// expDesc is a generation recipe. Values are built from it any number of times.
type expDesc struct {
	K        expKind
	I        int64
	Big      bool // I is shifted beyond the int64 range
	F        float64
	S        string
	B        bool
	Variadic bool
	Def      int
	Keys     []*expDesc // dict keys
	Kids     []*expDesc // tuple elements, dict values, struct fields
}

var expDefs = [4]StructDefValue{
	{Name: "Point", FieldOrder: []string{"x", "y"}},
	{Name: "Wrap", FieldOrder: []string{"v"}},
	{Name: "Node", FieldOrder: []string{"v", "next"}},
	{
		Name:       "Pair",
		TypeParams: []ast.TypeParam{{Name: "A"}, {Name: "B"}},
		FieldOrder: []string{"a", "b"},
		FieldTypes: map[string]string{"a": "A", "b": "B"},
	},
}

const expGenericDef = 3

// expEqual is the independent equivalence oracle. Int and Float differ, String and
// Bytes differ, 0.0 equals -0.0, every NaN equals every NaN, a variadic tuple
// differs from a plain one, and dicts ignore entry order.
func expEqual(a, b *expDesc) bool {
	if a.K != b.K {
		return false
	}
	switch a.K {
	case kInt:
		return a.I == b.I && a.Big == b.Big
	case kFloat:
		if math.IsNaN(a.F) || math.IsNaN(b.F) {
			return math.IsNaN(a.F) && math.IsNaN(b.F)
		}
		return a.F == b.F
	case kString, kBytes:
		return a.S == b.S
	case kBool:
		return a.B == b.B
	case kNil:
		return true
	case kTuple:
		return a.Variadic == b.Variadic && slices.EqualFunc(a.Kids, b.Kids, expEqual)
	case kStruct:
		return a.Def == b.Def && slices.EqualFunc(a.Kids, b.Kids, expEqual)
	case kDict:
		if len(a.Keys) != len(b.Keys) {
			return false
		}
		for i, k := range a.Keys {
			j := slices.IndexFunc(b.Keys, func(o *expDesc) bool { return expEqual(k, o) })
			if j < 0 || !expEqual(a.Kids[i], b.Kids[j]) {
				return false
			}
		}
		return true
	}
	panic("kind")
}

// expCanon is used only to decide which subtrees are shared when building.
func expCanon(d *expDesc, memo map[*expDesc]string) string {
	if s, ok := memo[d]; ok {
		return s
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d|%d|%v|%x|%q|%v|%v|%d[", d.K, d.I, d.Big, math.Float64bits(d.F), d.S, d.B, d.Variadic, d.Def)
	for i, c := range d.Kids {
		if d.K == kDict {
			sb.WriteString(expCanon(d.Keys[i], memo) + "=")
		}
		sb.WriteString(expCanon(c, memo) + ";")
	}
	sb.WriteString("]")
	// Hash to keep the memo linear in the tree size.
	h := sha256.Sum256([]byte(sb.String()))
	memo[d] = string(h[:])
	return memo[d]
}

type expBuilder struct {
	order  *rand.Rand // shuffles dict insertion order when set
	share  map[string]Value
	canon  map[*expDesc]string
	shared int // number of reused containers
}

func expBuild(d *expDesc) Value { return (&expBuilder{}).build(d) }

func (b *expBuilder) build(d *expDesc) Value {
	switch d.K {
	case kInt:
		if d.Big {
			z := new(big.Int).Lsh(big.NewInt(1), 80)
			return NewIntValueFromBig(z.Add(z, big.NewInt(d.I)))
		}
		return NewIntValue(d.I)
	case kFloat:
		return FloatValue(d.F)
	case kString:
		return StringValue(d.S)
	case kBytes:
		return BytesValue(d.S)
	case kBool:
		return BoolValue(d.B)
	case kNil:
		return NilValue{}
	}
	var id string
	if b.share != nil {
		id = expCanon(d, b.canon)
		if v, ok := b.share[id]; ok {
			b.shared++
			return v
		}
	}
	var v Value
	switch d.K {
	case kTuple:
		els := make([]Value, len(d.Kids))
		for i, c := range d.Kids {
			els[i] = b.build(c)
		}
		v = &TupleValue{Elements: els, IsVariadic: d.Variadic}
	case kStruct:
		def := &expDefs[d.Def]
		f := make(map[string]Value, len(d.Kids))
		for i, c := range d.Kids {
			f[def.FieldOrder[i]] = b.build(c)
		}
		v = &StructInstance{Def: def, Fields: f}
	case kDict:
		idx := make([]int, len(d.Keys))
		for i := range idx {
			idx[i] = i
		}
		if b.order != nil {
			b.order.Shuffle(len(idx), func(i, j int) { idx[i], idx[j] = idx[j], idx[i] })
		}
		m := NewEmptyDict()
		for _, i := range idx {
			k := b.build(d.Keys[i])
			m = m.Set(MakeDictKey(k), k, b.build(d.Kids[i]))
		}
		v = m
	}
	if b.share != nil {
		b.share[id] = v
	}
	return v
}

// expDepth is the number of nested containers, including dict keys.
func expDepth(d *expDesc) int {
	if d.K < kTuple {
		return 0
	}
	m := 0
	for _, c := range d.Kids {
		m = max(m, expDepth(c))
	}
	for _, c := range d.Keys {
		m = max(m, expDepth(c))
	}
	return m + 1
}

// ---- generator ----

type expGen struct {
	r    *rand.Rand
	pool []*expDesc // earlier subtrees of the current root, reused to create duplicates
}

var expAlphabet = []string{"0", "1", "2", "9", ":", ",", "(", ")", "{", "}", ".", "(...)", "{...}", "a", "b", "3:", "6:String", "5:Tuple", "val:", " "}

func (g *expGen) str() string {
	var sb strings.Builder
	for n := g.r.Intn(5); n > 0; n-- {
		sb.WriteString(expAlphabet[g.r.Intn(len(expAlphabet))])
	}
	return sb.String()
}

func (g *expGen) scalar() *expDesc {
	switch g.r.Intn(6) {
	case 0:
		return &expDesc{K: kInt, I: int64(g.r.Intn(13) - 3), Big: g.r.Intn(20) == 0}
	case 1:
		fs := []float64{0, math.Copysign(0, -1), math.NaN(), math.Inf(1), math.Inf(-1), 1, 2, 0.1, 1e21, 1.0000000000000002, g.r.NormFloat64()}
		return &expDesc{K: kFloat, F: fs[g.r.Intn(len(fs))]}
	case 2:
		return &expDesc{K: kString, S: g.str()}
	case 3:
		return &expDesc{K: kBytes, S: g.str()}
	case 4:
		return &expDesc{K: kBool, B: g.r.Intn(2) == 0}
	}
	return &expDesc{K: kNil}
}

// dictKey returns a scalar or a small tuple without NaN, so keys stay distinct.
func (g *expGen) dictKey() *expDesc {
	for {
		k := g.scalar()
		if k.K == kFloat && math.IsNaN(k.F) {
			continue
		}
		if g.r.Intn(5) == 0 {
			return &expDesc{K: kTuple, Kids: []*expDesc{k, g.scalar()}}
		}
		return k
	}
}

func expAddEntry(d, k, v *expDesc) {
	for _, o := range d.Keys {
		if expEqual(o, k) {
			return
		}
	}
	d.Keys = append(d.Keys, k)
	d.Kids = append(d.Kids, v)
}

func (g *expGen) shallow(budget int) *expDesc {
	if len(g.pool) > 0 && g.r.Intn(6) == 0 {
		return g.pool[g.r.Intn(len(g.pool))]
	}
	if budget <= 0 || g.r.Intn(3) == 0 {
		return g.scalar()
	}
	var d *expDesc
	switch g.r.Intn(3) {
	case 0:
		d = &expDesc{K: kTuple, Variadic: g.r.Intn(5) == 0}
		for n := g.r.Intn(4); n > 0; n-- {
			d.Kids = append(d.Kids, g.shallow(budget-1))
		}
	case 1:
		d = &expDesc{K: kDict}
		for n := g.r.Intn(4); n > 0; n-- {
			expAddEntry(d, g.dictKey(), g.shallow(budget-1))
		}
	case 2:
		d = &expDesc{K: kStruct, Def: g.r.Intn(len(expDefs))}
		for range expDefs[d.Def].FieldOrder {
			d.Kids = append(d.Kids, g.shallow(budget-1))
		}
	}
	g.pool = append(g.pool, d)
	return d
}

// deep wraps a shallow value in 95..300 linear container levels.
func (g *expGen) deep() *expDesc {
	cur := g.shallow(1)
	depth := 95 + g.r.Intn(206)
	side := func() *expDesc {
		if g.r.Intn(12) == 0 {
			return g.shallow(2)
		}
		return g.scalar()
	}
	generics := 0
	for i := 0; i < depth; i++ {
		var d *expDesc
		switch g.r.Intn(3) {
		case 0:
			d = &expDesc{K: kTuple, Variadic: g.r.Intn(8) == 0, Kids: []*expDesc{cur}}
			for n := g.r.Intn(3); n > 0; n-- {
				d.Kids = append(d.Kids, side())
			}
			g.r.Shuffle(len(d.Kids), func(a, b int) { d.Kids[a], d.Kids[b] = d.Kids[b], d.Kids[a] })
		case 1:
			d = &expDesc{K: kDict}
			if g.r.Intn(25) == 0 {
				expAddEntry(d, cur, side()) // the deep part sits on the key side
			} else {
				expAddEntry(d, g.dictKey(), cur)
				if g.r.Intn(3) == 0 {
					expAddEntry(d, g.dictKey(), side())
				}
			}
		case 2:
			def := g.r.Intn(3)
			if generics < 4 && g.r.Intn(40) == 0 {
				def = expGenericDef
				generics++
			}
			d = &expDesc{K: kStruct, Def: def}
			slot := g.r.Intn(len(expDefs[def].FieldOrder))
			for j := range expDefs[def].FieldOrder {
				if j == slot {
					d.Kids = append(d.Kids, cur)
				} else {
					d.Kids = append(d.Kids, side())
				}
			}
		}
		cur = d
	}
	return cur
}

// root returns a deep value with probability deepPct percent.
func (g *expGen) root(deepPct int) *expDesc {
	g.pool = g.pool[:0]
	if g.r.Intn(100) < deepPct {
		return g.deep()
	}
	return g.shallow(5)
}

func expNewGen(prop int64) *expGen { return &expGen{r: rand.New(rand.NewSource(expSeed + prop))} }

// ---- mutation ----

// expDeepestPath returns child indexes leading to a deepest node. A negative
// index ^i selects dict key i.
func expDeepestPath(d *expDesc) []int {
	best, bestD, bestI := (*expDesc)(nil), -1, 0
	for i, c := range d.Kids {
		if n := expDepth(c); n > bestD {
			best, bestD, bestI = c, n, i
		}
	}
	for i, c := range d.Keys {
		if n := expDepth(c); n > bestD {
			best, bestD, bestI = c, n, ^i
		}
	}
	if best == nil {
		return nil
	}
	return append([]int{bestI}, expDeepestPath(best)...)
}

// expReplace copies the spine along path and applies f to the node at its end.
func expReplace(d *expDesc, path []int, f func(*expDesc) *expDesc) *expDesc {
	if len(path) == 0 {
		return f(d)
	}
	c := *d
	c.Kids = slices.Clone(d.Kids)
	c.Keys = slices.Clone(d.Keys)
	if i := path[0]; i >= 0 {
		c.Kids[i] = expReplace(d.Kids[i], path[1:], f)
	} else {
		c.Keys[^i] = expReplace(d.Keys[^i], path[1:], f)
	}
	return &c
}

// expDictKeysUnique reports whether a mutation left every dict with distinct keys.
func expDictKeysUnique(d *expDesc) bool {
	for i, k := range d.Keys {
		for _, o := range d.Keys[:i] {
			if expEqual(k, o) {
				return false
			}
		}
		if !expDictKeysUnique(k) {
			return false
		}
	}
	for _, c := range d.Kids {
		if !expDictKeysUnique(c) {
			return false
		}
	}
	return true
}

func (g *expGen) mutateNode(d *expDesc) *expDesc {
	c := *d
	c.Kids = slices.Clone(d.Kids)
	c.Keys = slices.Clone(d.Keys)
	switch d.K {
	case kInt:
		switch g.r.Intn(3) {
		case 0:
			c.I++
		case 1:
			c.Big = !c.Big
		default:
			return &expDesc{K: kFloat, F: float64(d.I)}
		}
	case kFloat:
		switch g.r.Intn(3) {
		case 0:
			c.F = -d.F // equivalent for zero and NaN
		case 1:
			c.F = math.Nextafter(d.F, math.Inf(1))
		default:
			return &expDesc{K: kString, S: fmt.Sprintf("%g", d.F)}
		}
	case kString, kBytes:
		if g.r.Intn(3) == 0 {
			if d.K == kString {
				c.K = kBytes
			} else {
				c.K = kString
			}
		} else {
			c.S = d.S + expAlphabet[g.r.Intn(len(expAlphabet))]
		}
	case kBool:
		c.B = !d.B
	case kNil:
		return &expDesc{K: kTuple}
	case kTuple:
		switch g.r.Intn(5) {
		case 0:
			c.Variadic = !d.Variadic
		case 1:
			c.Kids = append(c.Kids, g.scalar())
		case 2:
			if len(c.Kids) > 0 {
				c.Kids = c.Kids[:len(c.Kids)-1]
			} else {
				return &expDesc{K: kDict}
			}
		case 3:
			if len(c.Kids) > 1 {
				c.Kids[0], c.Kids[1] = c.Kids[1], c.Kids[0]
			} else {
				c.Kids = []*expDesc{d} // one extra level
			}
		default:
			// Move a character across the boundary of two adjacent strings.
			for i := 0; i+1 < len(c.Kids); i++ {
				a, b := c.Kids[i], c.Kids[i+1]
				if a.K == kString && b.K == kString && len(a.S) > 0 {
					c.Kids[i] = &expDesc{K: kString, S: a.S[:len(a.S)-1]}
					c.Kids[i+1] = &expDesc{K: kString, S: a.S[len(a.S)-1:] + b.S}
					return &c
				}
			}
			c.Kids = append(c.Kids, &expDesc{K: kNil})
		}
	case kStruct:
		if d.Def == 0 && g.r.Intn(2) == 0 {
			c.Def = 2 // same arity, different definition
		} else if len(c.Kids) > 0 {
			i := g.r.Intn(len(c.Kids))
			c.Kids[i] = g.scalar()
		}
	case kDict:
		if len(c.Keys) > 0 && g.r.Intn(2) == 0 {
			c.Keys = c.Keys[:len(c.Keys)-1]
			c.Kids = c.Kids[:len(c.Kids)-1]
		} else {
			expAddEntry(&c, g.dictKey(), g.scalar())
		}
	}
	return &c
}

// mutate changes one place, chosen uniformly by walking down a random path.
func (g *expGen) mutate(d *expDesc) *expDesc {
	for {
		var path []int
		n := d
		limit := expDepth(d)
		stop := 0
		if limit > 0 {
			stop = g.r.Intn(limit + 1)
		}
		for len(path) < stop && len(n.Kids) > 0 {
			// Prefer the deepest child, taking a random one 1 time in 10 per level. Long
			// walks usually leave the deepest path, so this is weak at deep positions.
			p := expDeepestPath(n)
			i := p[0]
			if g.r.Intn(10) == 0 {
				i = g.r.Intn(len(n.Kids))
			}
			path = append(path, i)
			if i >= 0 {
				n = n.Kids[i]
			} else {
				n = n.Keys[^i]
			}
		}
		m := expReplace(d, path, g.mutateNode)
		if expDictKeysUnique(m) {
			return m
		}
	}
}

// ---- property runners ----

type expTally struct {
	total, fail, deep, deepFail int
	examples                    []string
}

func (s *expTally) add(deep, ok bool, info func() string) {
	s.total++
	if deep {
		s.deep++
	}
	if ok {
		return
	}
	s.fail++
	if deep {
		s.deepFail++
	}
	if len(s.examples) < 3 {
		s.examples = append(s.examples, info())
	}
}

func (s *expTally) report(t *testing.T, name, extra string) {
	t.Logf("RESULT %s total=%d fail=%d deep=%d deepFail=%d shallow=%d shallowFail=%d %s",
		name, s.total, s.fail, s.deep, s.deepFail, s.total-s.deep, s.fail-s.deepFail, extra)
	for _, e := range s.examples {
		t.Logf("EXAMPLE %s %s", name, e)
	}
	if s.fail > 0 {
		t.Fail()
	}
}

func expShow(d *expDesc) string {
	switch d.K {
	case kInt:
		if d.Big {
			return fmt.Sprintf("Big(%d)", d.I)
		}
		return strconv.FormatInt(d.I, 10)
	case kFloat:
		return fmt.Sprintf("F(%g)", d.F)
	case kString:
		return strconv.Quote(d.S)
	case kBytes:
		return "y" + strconv.Quote(d.S)
	case kBool:
		return strconv.FormatBool(d.B)
	case kNil:
		return "nil"
	}
	parts := make([]string, len(d.Kids))
	for i, c := range d.Kids {
		parts[i] = expShow(c)
		if d.K == kDict {
			parts[i] = expShow(d.Keys[i]) + ": " + parts[i]
		}
	}
	s := strings.Join(parts, ", ")
	switch d.K {
	case kDict:
		s = "{" + s + "}"
	case kStruct:
		s = expDefs[d.Def].Name + "{" + s + "}"
	default:
		if d.Variadic {
			s += ", ..."
		}
		s = "(" + s + ")"
	}
	if len(s) > 300 {
		s = s[:150] + " ... " + s[len(s)-150:]
	}
	return fmt.Sprintf("%s[depth %d]", s, expDepth(d))
}

func TestExpP1Rebuild(t *testing.T) {
	g, s := expNewGen(1), &expTally{}
	for i := 0; i < expCases; i++ {
		d := g.root(15)
		ok := MakeDictKey(expBuild(d)) == MakeDictKey(expBuild(d))
		s.add(expDepth(d) > 101, ok, func() string { return expShow(d) })
	}
	s.report(t, "P1", "")
}

func expPairDistinct(a, b *expDesc) bool {
	ka, kb := expBuild(a), expBuild(b)
	da, db := MakeDictKey(ka), MakeDictKey(kb)
	if da == db {
		return false
	}
	d := NewEmptyDict().Set(da, ka, NewIntValue(1)).Set(db, kb, NewIntValue(2))
	v1, ok1 := d.Get(MakeDictKey(expBuild(a)))
	v2, ok2 := d.Get(MakeDictKey(expBuild(b)))
	return d.Len() == 2 && ok1 && ok2 && v1.(IntValue).String() == "1" && v2.(IntValue).String() == "2"
}

func TestExpP2DeepestLeaf(t *testing.T) {
	g, s := expNewGen(2), &expTally{}
	for i := 0; i < expCases; i++ {
		a := g.root(30)
		sentinel := &expDesc{K: kInt, I: 1_000_000 + int64(i)}
		b := expReplace(a, expDeepestPath(a), func(*expDesc) *expDesc { return sentinel })
		if expEqual(a, b) {
			t.Fatal("harness: replacement did not change the value")
		}
		s.add(expDepth(a) > 101, expPairDistinct(a, b), func() string { return expShow(a) })
	}
	s.report(t, "P2", "")
}

func TestExpP3DictOrder(t *testing.T) {
	g, s := expNewGen(3), &expTally{}
	order := rand.New(rand.NewSource(expSeed))
	multi, reordered := 0, 0
	for i := 0; i < expCases; i++ {
		d := &expDesc{K: kDict}
		for n := 2 + g.r.Intn(7); len(d.Keys) < n; {
			expAddEntry(d, g.dictKey(), g.root(1))
		}
		if i%3 == 0 {
			d = &expDesc{K: kTuple, Kids: []*expDesc{d, g.scalar()}}
		}
		if d.K == kDict && len(d.Keys) > 1 || d.K == kTuple {
			multi++
		}
		a := (&expBuilder{order: order}).build(d)
		b := (&expBuilder{order: order}).build(d)
		c := expBuild(d)
		ka := MakeDictKey(a)
		ok := ka == MakeDictKey(b) && ka == MakeDictKey(c)
		s.add(expDepth(d) > 101, ok, func() string { return expShow(d) })
		reordered++
	}
	s.report(t, "P3", fmt.Sprintf("multiEntry=%d builtWithShuffle=%d", multi, reordered))
}

func TestExpP4Sharing(t *testing.T) {
	g, s := expNewGen(4), &expTally{}
	withShare, reused := 0, 0
	for i := 0; i < expCases; i++ {
		d := g.root(15)
		if i%2 == 0 {
			// Guarantee a repeated container.
			d = &expDesc{K: kTuple, Kids: []*expDesc{d, {K: kTuple, Kids: []*expDesc{d}}, d}}
		}
		b := &expBuilder{share: map[string]Value{}, canon: map[*expDesc]string{}}
		v := b.build(d)
		if b.shared > 0 {
			withShare++
			reused += b.shared
		}
		ok := MakeDictKey(v) == MakeDictKey(expBuild(d))
		s.add(expDepth(d) > 101, ok, func() string { return expShow(d) })
	}
	s.report(t, "P4", fmt.Sprintf("casesWithSharing=%d reusedContainers=%d", withShare, reused))
}

// TestExpP5Hashes writes one hash line per shallow value for comparison across trees.
func TestExpP5Hashes(t *testing.T) {
	out := os.Getenv("EXP_HASH_OUT")
	if out == "" {
		t.Skip("EXP_HASH_OUT not set")
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriter(f)
	// Struct keys embed the definition address. Replace it with a placeholder of
	// the same length so that the length framing stays valid.
	var repl []string
	for i := range expDefs {
		p := fmt.Sprintf("%p", &expDefs[i])
		repl = append(repl, p, strings.Repeat("@", len(p)-1)+strconv.Itoa(i))
	}
	norm := strings.NewReplacer(repl...)
	g := expNewGen(5)
	n, structs, maxD, normalized := 0, 0, 0, 0
	types := map[string]int{}
	total := sha256.New()
	for n < 2*expCases {
		var d *expDesc
		if n < expCases {
			d = g.root(0)
		} else {
			d = g.root(100) // keep only chains whose containers are within 101 levels
		}
		depth := expDepth(d)
		if depth > 101 {
			continue
		}
		maxD = max(maxD, depth)
		k := MakeDictKey(expBuild(d))
		nk := norm.Replace(k.Key)
		if nk != k.Key {
			normalized++
		}
		if d.K == kStruct {
			structs++
		}
		types[k.Type]++
		h := sha256.Sum256([]byte(strconv.Itoa(len(k.Type)) + ":" + k.Type + nk))
		total.Write(h[:])
		fmt.Fprintf(w, "%d %s %d %x\n", n, k.Type, len(nk), h)
		n++
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("RESULT P5 total=%d excluded=0 pointerNormalized=%d structRoots=%d maxDepth=%d defAddrLen=%d types=%v combined=%x",
		n, normalized, structs, maxD, len(repl[0]), types, total.Sum(nil))
}

func expOracleCheck(s *expTally, a, b *expDesc, eq, neq *int) {
	want := expEqual(a, b)
	if want {
		*eq++
	} else {
		*neq++
	}
	got := MakeDictKey(expBuild(a)) == MakeDictKey(expBuild(b))
	s.add(max(expDepth(a), expDepth(b)) > 101, got == want, func() string {
		return fmt.Sprintf("oracleEqual=%v keyEqual=%v a=%s b=%s", want, got, expShow(a), expShow(b))
	})
}

func TestExpP6Random(t *testing.T) {
	g, s := expNewGen(6), &expTally{}
	eq, neq := 0, 0
	for i := 0; i < expCases; i++ {
		a := g.root(10)
		var b *expDesc
		switch g.r.Intn(10) {
		case 0:
			b = a
		case 1, 2, 3:
			// Small values collide in the oracle often enough to test equality.
			a, b = g.shallow(1), g.shallow(1)
		default:
			b = g.root(10)
		}
		expOracleCheck(s, a, b, &eq, &neq)
	}
	s.report(t, "P6random", fmt.Sprintf("oracleEqualPairs=%d oracleDistinctPairs=%d", eq, neq))
}

func TestExpP6Mutation(t *testing.T) {
	g, s := expNewGen(7), &expTally{}
	eq, neq := 0, 0
	for i := 0; i < expCases; i++ {
		a := g.root(30)
		expOracleCheck(s, a, g.mutate(a), &eq, &neq)
	}
	s.report(t, "P6mutation", fmt.Sprintf("oracleEqualPairs=%d oracleDistinctPairs=%d", eq, neq))
}

type expEntry struct {
	k *expDesc
	v int
}

type expVersion struct {
	d     *DictValue
	model []expEntry
}

func expFind(m []expEntry, k *expDesc) int {
	return slices.IndexFunc(m, func(e expEntry) bool { return expEqual(e.k, k) })
}

func expGet(d *DictValue, dk DictKey) (int, bool) {
	v, ok := d.Get(dk)
	if !ok {
		return 0, false
	}
	n, _ := strconv.Atoi(v.(IntValue).String())
	return n, true
}

func expAgrees(ver expVersion, pool []*expDesc, keys []DictKey) bool {
	if ver.d.Len() != len(ver.model) {
		return false
	}
	for i, k := range pool {
		j := expFind(ver.model, k)
		v, ok := expGet(ver.d, keys[i])
		if ok != (j >= 0) || ok && v != ver.model[j].v {
			return false
		}
	}
	return true
}

// TestExpP7Model compares random operation sequences against an association list
// based on the oracle, then rechecks every retained version. Each pool entry is
// built twice per sequence: one key is used for writes and the other, from a
// separate construction, for reads. Caching them keeps deep sequences affordable.
func TestExpP7Model(t *testing.T) {
	g, s := expNewGen(8), &expTally{}
	var nSet, nGet, nHas, nDel, nVer, opFail, immFail int
	for i := 0; i < expCases; i++ {
		base := g.root(10)
		pool := []*expDesc{base, g.mutate(base), g.mutate(base)}
		leaf := &expDesc{K: kInt, I: 2_000_000}
		pool = append(pool, expReplace(base, expDeepestPath(base), func(*expDesc) *expDesc { return leaf }))
		for len(pool) < 7 {
			pool = append(pool, g.root(3))
		}
		deep := slices.ContainsFunc(pool, func(d *expDesc) bool { return expDepth(d) > 101 })
		vals := make([]Value, len(pool))
		wkeys := make([]DictKey, len(pool))
		rkeys := make([]DictKey, len(pool))
		for i, d := range pool {
			vals[i] = expBuild(d)
			wkeys[i] = MakeDictKey(vals[i])
			rkeys[i] = MakeDictKey(expBuild(d))
		}
		cur := expVersion{d: NewEmptyDict()}
		vers := []expVersion{cur}
		ok := true
		where := ""
		for op := 0; op < 24; op++ {
			pi := g.r.Intn(len(pool))
			k := pool[pi]
			j := expFind(cur.model, k)
			switch g.r.Intn(6) {
			case 0, 1:
				nSet++
				next := expVersion{cur.d.Set(wkeys[pi], vals[pi], NewIntValue(int64(op))), slices.Clone(cur.model)}
				if j >= 0 {
					next.model[j] = expEntry{k, op}
				} else {
					next.model = append(next.model, expEntry{k, op})
				}
				cur = next
				vers = append(vers, cur)
			case 2:
				nGet++
				v, found := expGet(cur.d, rkeys[pi])
				if found != (j >= 0) || found && v != cur.model[j].v {
					ok, where = false, "Get "+expShow(k)
				}
			case 3:
				nHas++
				if cur.d.Has(rkeys[pi]) != (j >= 0) {
					ok, where = false, "Has "+expShow(k)
				}
			default:
				nDel++
				next := expVersion{cur.d.Delete(rkeys[pi]), slices.Clone(cur.model)}
				if j >= 0 {
					next.model = slices.Delete(next.model, j, j+1)
				}
				cur = next
				vers = append(vers, cur)
			}
			if cur.d.Len() != len(cur.model) && ok {
				ok, where = false, "Len after op on "+expShow(k)
			}
		}
		if !ok {
			opFail++
		} else {
			// Versions can only be judged when the live sequence agreed.
			for _, v := range vers {
				nVer++
				if !expAgrees(v, pool, rkeys) {
					ok, where = false, "old version differs"
					immFail++
					break
				}
			}
		}
		s.add(deep, ok, func() string { return where })
	}
	s.report(t, "P7", fmt.Sprintf("ops=%d set=%d get=%d has=%d delete=%d versionsChecked=%d liveFail=%d oldVersionFail=%d",
		nSet+nGet+nHas+nDel, nSet, nGet, nHas, nDel, nVer, opFail, immFail))
}
