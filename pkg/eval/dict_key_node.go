package eval

import (
	"fmt"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
	"sync/atomic"
)

// A keyNode is the frozen Key of a tuple, dict or struct. It stands for the
// same bytes as the string form: the concatenation, over its parts, of raw
// followed by the Key of node. It never refers back to values, so nothing is
// forced after it has been built.
type keyNode struct {
	parts  []keyPart
	size   uint64   // len(Key), unless big is set
	big    *big.Int // len(Key) when it does not fit in size
	mul    uint64   // fnvPrime to the power len(Key)
	height int      // levels of nested containers, this one included
	hashes atomic.Pointer[[]lowHash]
	source Value // set only for dictKeyCompareByValue
}

type keyPart struct {
	raw  string
	node *keyNode // may be nil
}

type lowHash struct {
	low byte
	c   uint64
}

const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

// segmentLimit is the longest child Key copied into the parent's buffer;
// longer strings are referenced as a part of their own.
const segmentLimit = 64

func fnvString(h uint64, s string) uint64 {
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= fnvPrime
	}
	return h
}

func fnvPow(n uint64) uint64 {
	r, b := uint64(1), uint64(fnvPrime)
	for ; n > 0; n >>= 1 {
		if n&1 == 1 {
			r *= b
		}
		b *= b
	}
	return r
}

// apply continues an FNV-1a hash h over the Key of n. The result is
// h*mul + c, where c depends only on the low byte of h and is memoized.
func (n *keyNode) apply(h uint64) uint64 {
	low := byte(h)
	old := n.hashes.Load()
	if old != nil {
		for _, m := range *old {
			if m.low == low {
				return h*n.mul + m.c
			}
		}
	}
	x := h
	for _, p := range n.parts {
		x = fnvString(x, p.raw)
		if p.node != nil {
			x = p.node.apply(x)
		}
	}
	var next []lowHash
	if old = n.hashes.Load(); old != nil {
		next = append(next, *old...)
	}
	next = append(next, lowHash{low, x - h*n.mul})
	n.hashes.Store(&next)
	return x
}

func (n *keyNode) length() *big.Int {
	if n.big != nil {
		return n.big
	}
	return new(big.Int).SetUint64(n.size)
}

func (n *keyNode) lengthString() string {
	if n.big != nil {
		return n.big.String()
	}
	return strconv.FormatUint(n.size, 10)
}

// newKeyNode computes the length and hash multiplier of parts.
func newKeyNode(parts []keyPart, height int) *keyNode {
	n := &keyNode{parts: parts, mul: 1, height: height}
	add := func(x uint64) {
		if n.big == nil {
			sum, carry := bits.Add64(n.size, x, 0)
			if carry == 0 {
				n.size = sum
				return
			}
			n.big = new(big.Int).SetUint64(n.size)
		}
		n.big.Add(n.big, new(big.Int).SetUint64(x))
	}
	for _, p := range parts {
		add(uint64(len(p.raw)))
		n.mul *= fnvPow(uint64(len(p.raw)))
		if c := p.node; c != nil {
			if c.big == nil {
				add(c.size)
			} else {
				if n.big == nil {
					n.big = new(big.Int).SetUint64(n.size)
				}
				n.big.Add(n.big, c.big)
			}
			n.mul *= c.mul
		}
	}
	return n
}

// String writes out the whole Key. Only the public DictKey needs it.
func (n *keyNode) String() string {
	if n.big != nil || n.size > 1<<31 {
		panic(fmt.Errorf("dictionary key is too long to materialize (%s bytes)", n.lengthString()))
	}
	var sb strings.Builder
	sb.Grow(int(n.size))
	var write func(*keyNode)
	write = func(n *keyNode) {
		for _, p := range n.parts {
			sb.WriteString(p.raw)
			if p.node != nil {
				write(p.node)
			}
		}
	}
	write(n)
	return sb.String()
}

// keyCursor reads a Key, given as a string or a node, without expanding it.
type keyCursor struct {
	seg   string   // unread raw bytes
	child *keyNode // a node that starts here, not yet entered
	stack []keyFrame
}

type keyFrame struct {
	n       *keyNode
	i       int
	rawDone bool
	pair    *keyNode // equal in length and started together with n
}

func (c *keyCursor) enter(n, pair *keyNode) {
	c.stack = append(c.stack, keyFrame{n: n, pair: pair})
}

// fill moves to the next bytes or node; both are empty at the end.
func (c *keyCursor) fill(equal *map[[2]*keyNode]bool) {
	for c.seg == "" && c.child == nil && len(c.stack) > 0 {
		f := &c.stack[len(c.stack)-1]
		if f.i == len(f.n.parts) {
			if f.pair != nil {
				if *equal == nil {
					*equal = make(map[[2]*keyNode]bool)
				}
				(*equal)[[2]*keyNode{f.n, f.pair}] = true
			}
			c.stack = c.stack[:len(c.stack)-1]
			continue
		}
		p := f.n.parts[f.i]
		if !f.rawDone {
			c.seg, f.rawDone = p.raw, true
			continue
		}
		f.i, f.rawDone = f.i+1, false
		c.child = p.node
	}
}

// compareKeys orders two Keys like their string forms.
func compareKeys(as string, an *keyNode, bs string, bn *keyNode) int {
	if an == bn && an != nil {
		return 0
	}
	if an == nil && bn == nil {
		return strings.Compare(as, bs)
	}
	a := keyCursor{seg: as, child: an}
	b := keyCursor{seg: bs, child: bn}
	// Pairs of nodes already found equal, so that equal trees built
	// separately take time in their number of nodes, not their length.
	var equal map[[2]*keyNode]bool
	for {
		a.fill(&equal)
		b.fill(&equal)
		switch {
		case a.child != nil && b.child != nil:
			x, y := a.child, b.child
			a.child, b.child = nil, nil
			if x == y || equal[[2]*keyNode{x, y}] {
				continue
			}
			var pair *keyNode
			if sameLength(x, y) {
				pair = y
			}
			a.enter(x, pair)
			b.enter(y, nil)
		case a.child != nil:
			a.enter(a.child, nil)
			a.child = nil
		case b.child != nil:
			b.enter(b.child, nil)
			b.child = nil
		case a.seg == "" || b.seg == "":
			return min(1, len(a.seg)) - min(1, len(b.seg))
		default:
			n := min(len(a.seg), len(b.seg))
			if r := strings.Compare(a.seg[:n], b.seg[:n]); r != 0 {
				return r
			}
			a.seg, b.seg = a.seg[n:], b.seg[n:]
		}
	}
}

func sameLength(a, b *keyNode) bool {
	if a.big == nil && b.big == nil {
		return a.size == b.size
	}
	return a.length().Cmp(b.length()) == 0
}

// equalKeys reports whether two Keys are the same bytes.
func equalKeys(as string, an *keyNode, bs string, bn *keyNode) bool {
	switch {
	case an == nil && bn == nil:
		return as == bs
	case an == bn:
		return true
	case an != nil && bn != nil:
		if dictKeyCompareByValue {
			eq, err := valuesEqualWithVisited(an.source, bn.source, map[eqPair]bool{}, 0)
			return err == nil && bool(eq)
		}
		if an.height != bn.height || !sameLength(an, bn) {
			return false
		}
	case an != nil:
		if an.big != nil || an.size != uint64(len(bs)) {
			return false
		}
	default:
		if bn.big != nil || bn.size != uint64(len(as)) {
			return false
		}
	}
	return compareKeys(as, an, bs, bn) == 0
}

// keyResult is what one value contributes to a key: str, or node when the Key
// is longer than dictKeyShortLimit.
type keyResult struct {
	typ, str string
	node     *keyNode
	height   int
	shared   bool // the same in every context, so it may be reused
}

type keyBuilder struct {
	visited map[any]bool
	memo    map[any]*keyNode // dictKeyNodes: nodes built for this key
}

type keyWriter struct {
	sb     strings.Builder
	parts  []keyPart
	height int
	shared bool
}

func (w *keyWriter) flush(node *keyNode) {
	w.parts = append(w.parts, keyPart{w.sb.String(), node})
	w.sb.Reset()
}

// field writes a child's type and Key, each framed by its byte length.
func (w *keyWriter) field(typ, str string, node *keyNode) {
	writeFramedDictField(&w.sb, typ)
	switch {
	case node != nil:
		w.sb.WriteString(node.lengthString())
		w.sb.WriteByte(':')
		w.flush(node)
	case len(str) > segmentLimit:
		w.sb.WriteString(strconv.Itoa(len(str)))
		w.sb.WriteByte(':')
		w.flush(nil)
		w.parts = append(w.parts, keyPart{raw: str})
	default:
		writeFramedDictField(&w.sb, str)
	}
}

func (w *keyWriter) child(r keyResult) {
	w.height = max(w.height, r.height)
	w.shared = w.shared && r.shared
	w.field(r.typ, r.str, r.node)
}

func makeDictKeyNodes(v Value) (dictKey, error) {
	v = Force(v)
	if keyContainerType(v) == "" {
		dk, err := makeDictKeyWithVisited(v, nil, 0)
		return dictKey{DictKey: dk}, err
	}
	b := keyBuilder{visited: make(map[any]bool)}
	r, err := b.value(v, 0)
	if err != nil {
		return dictKey{}, err
	}
	return dictKey{DictKey{Type: r.typ, Key: r.str}, r.node}, nil
}

// keyContainerType returns the DictKey type of a forced tuple, dict or struct
// instance, and "" for any other value.
func keyContainerType(v Value) string {
	switch val := v.(type) {
	case *TupleValue:
		if val != nil {
			return "Tuple"
		}
	case *DictValue:
		if val != nil {
			return "Dict"
		}
	case *StructInstance:
		if val != nil {
			return "Struct"
		}
	}
	return ""
}

func keyMemo(v Value) *atomic.Pointer[keyNode] {
	switch val := v.(type) {
	case *TupleValue:
		return &val.keyNode
	case *DictValue:
		return &val.keyNode
	case *StructInstance:
		return &val.keyNode
	}
	return nil
}

// value follows makeDictKeyWithVisited in what it forces, in which order, and
// in the errors it reports.
func (b *keyBuilder) value(v Value, depth int) (keyResult, error) {
	v = Force(v)
	typ := keyContainerType(v)
	if typ == "" {
		dk, err := makeDictKeyWithVisited(v, b.visited, depth)
		return keyResult{typ: dk.Type, str: dk.Key, shared: true}, err
	}
	var node *keyNode
	if dictKeyMode == dictKeyCached {
		node = keyMemo(v).Load()
	} else if b.memo != nil {
		node = b.memo[v]
	}
	if node != nil {
		if depth+node.height > maxDictKeyDepth {
			return keyResult{}, dictKeyDepthError()
		}
		if dictStatsOn {
			dictStats.memoHits++
		}
		return keyResult{typ: typ, node: node, height: node.height, shared: true}, nil
	}
	if b.visited[v] {
		marker := "(...)"
		if typ == "Dict" {
			marker = "{...}"
		}
		return keyResult{typ: typ, str: marker, shared: dictKeyShareCyclic}, nil
	}
	if depth >= maxDictKeyDepth {
		return keyResult{}, dictKeyDepthError()
	}
	b.visited[v] = true
	defer delete(b.visited, v)
	if dictStatsOn {
		dictStats.visits++
	}

	w := keyWriter{shared: true}
	switch val := v.(type) {
	case *TupleValue:
		if val.IsVariadic {
			w.sb.WriteByte('1')
		} else {
			w.sb.WriteByte('0')
		}
		for _, el := range val.Elements {
			r, err := b.value(el, depth+1)
			if err != nil {
				return keyResult{}, err
			}
			w.child(r)
		}
	case *DictValue:
		entries := val.SortedEntries()
		w.sb.WriteString(strconv.Itoa(len(entries)))
		w.sb.WriteByte(':')
		for _, e := range entries {
			// The key was frozen when it was inserted: it adds no depth.
			w.field(e.key.Type, e.key.Key, e.node)
			r, err := b.value(e.val, depth+1)
			if err != nil {
				return keyResult{}, err
			}
			w.child(r)
		}
	case *StructInstance:
		if val.Def == nil || (len(val.Def.FieldOrder) == 0 && len(val.Def.EmbeddedNames) == 0 && len(val.Fields) > 0) {
			w.sb.WriteString(fmt.Sprintf("ptr:%p", val))
			break
		}
		if len(val.TypeArgs) == 0 && len(val.Def.TypeParams) > 0 {
			inferStructInstanceTypeArgs(val)
		}
		if len(val.Def.TypeParams) > 0 && !dictKeyShareGeneric {
			w.shared = false
		}
		if val.IsInitializing && !dictKeyShareInitializing {
			w.shared = false
		}
		w.sb.WriteString("val:")
		writeStructDefKey(&w.sb, val.Def, val.TypeArgs)
		w.sb.WriteString(strconv.Itoa(len(val.Def.FieldOrder)))
		w.sb.WriteByte(':')
		for _, fName := range val.Def.FieldOrder {
			writeFramedDictField(&w.sb, fName)
			if fVal, ok := val.Fields[fName]; ok && fVal != nil {
				w.sb.WriteByte('1')
				r, err := b.value(fVal, depth+1)
				if err != nil {
					return keyResult{}, err
				}
				w.child(r)
			} else {
				w.sb.WriteByte('0')
			}
		}
	}
	res := keyResult{typ: typ, height: w.height + 1, shared: w.shared}
	if len(w.parts) == 0 && w.sb.Len() <= dictKeyShortLimit {
		res.str = w.sb.String()
		return res, nil
	}
	if w.sb.Len() > 0 {
		w.flush(nil)
	}
	node = newKeyNode(w.parts, res.height)
	if node.big == nil && node.size <= uint64(dictKeyShortLimit) {
		res.str = node.String()
		return res, nil
	}
	if dictKeyCompareByValue {
		node.source = v
	}
	res.node = node
	if res.shared {
		if dictKeyMode == dictKeyCached {
			keyMemo(v).Store(node)
		} else {
			if b.memo == nil {
				b.memo = make(map[any]*keyNode)
			}
			b.memo[v] = node
		}
	}
	return res, nil
}
