package eval

import (
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
	"sync/atomic"
)

// keyMemoSlot is the field of tuples, dicts and structs that holds their node.
type keyMemoSlot = atomic.Pointer[keyNode]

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
	hashes hashMemo
	source Value // set only for dictKeyCompareByValue
}

type keyPart struct {
	raw  string
	node *keyNode // may be nil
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
	if c, ok := n.hashes.get(low); ok {
		return h*n.mul + c
	}
	x := h
	for _, p := range n.parts {
		x = fnvString(x, p.raw)
		if p.node != nil {
			x = p.node.apply(x)
		}
	}
	n.hashes.put(low, x-h*n.mul)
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

// nodeFrame is a container whose node is being built. The traversal of the
// container itself is that of the string form (dictKeyWriter.begin and
// nextElement), so both force the same elements in the same order. The text
// written by them collects in w until it is moved to parts.
type nodeFrame struct {
	dictKeyFrame
	w      dictKeyWriter
	parts  []keyPart
	height int // of the highest child
	shared bool
}

type keyBuilder struct {
	// stack holds the unfinished containers, outermost first. It lives on the
	// heap for the same reason as in writeContainer: forcing an element can
	// build another key. Frames beyond its length are reused.
	stack []*nodeFrame
	memo  map[any]*keyNode // dictKeyNodes: nodes built for this key
}

// flush moves the pending text, followed by node, to parts.
func (f *nodeFrame) flush(node *keyNode) {
	f.parts = append(f.parts, keyPart{f.w.sb.String(), node})
	f.w.sb.Reset()
}

// reference appends a Key without copying it.
func (f *nodeFrame) reference(p keyPart) {
	if p.node != nil {
		f.flush(p.node)
		return
	}
	f.flush(nil)
	f.parts = append(f.parts, p)
}

// child writes a child's type and Key, each framed by its byte length.
func (f *nodeFrame) child(r keyResult) {
	f.height = max(f.height, r.height)
	f.shared = f.shared && r.shared
	writeFramedDictField(&f.w.sb, r.typ)
	switch {
	case r.node != nil:
		f.w.sb.WriteString(r.node.lengthString())
		f.w.sb.WriteByte(':')
		f.reference(keyPart{node: r.node})
	case len(r.str) > segmentLimit:
		f.w.sb.WriteString(strconv.Itoa(len(r.str)))
		f.w.sb.WriteByte(':')
		f.reference(keyPart{raw: r.str})
	default:
		writeFramedDictField(&f.w.sb, r.str)
	}
}

func (b *keyBuilder) push(v Value) {
	n := len(b.stack)
	var f *nodeFrame
	if n < cap(b.stack) {
		f = b.stack[:n+1][n]
	}
	if f == nil {
		f = new(nodeFrame)
	} else {
		*f = nodeFrame{}
	}
	b.stack = append(b.stack, f)
	f.shared = true
	f.w.splitNodes = true
	f.dictKeyFrame = f.w.begin(v)
	if s, ok := v.(*StructInstance); ok && s.Def != nil {
		if len(s.Def.TypeParams) > 0 && !dictKeyShareGeneric {
			f.shared = false
		}
		if s.IsInitializing && !dictKeyShareInitializing {
			f.shared = false
		}
	}
	// begin leaves long type arguments out of the text.
	if len(f.w.prefixes) > 0 {
		payload, pos := f.w.sb.String(), 0
		f.w.sb.Reset()
		for _, p := range f.w.prefixes {
			f.w.sb.WriteString(payload[pos:p.at])
			f.reference(keyPart{raw: f.w.typeArgs[^p.n]})
			pos = p.at
		}
		f.w.sb.WriteString(payload[pos:])
		f.w.prefixes, f.w.typeArgs, f.w.omitted = nil, nil, 0
	}
}

// memoized returns the node already built for v, if any.
func (b *keyBuilder) memoized(v Value) *keyNode {
	if dictKeyMode == dictKeyCached {
		return keyMemo(v).Load()
	}
	return b.memo[v]
}

// memoizedKeyNode returns the node that v carries, if any.
func memoizedKeyNode(v Value) *keyNode {
	if dictKeyMode != dictKeyCached {
		return nil
	}
	return keyMemo(v).Load()
}

// shareableContainer reports whether the node of v, and of the containers
// around it, may be memoized. It is asked when v is entered.
func shareableContainer(v Value) bool {
	s, ok := v.(*StructInstance)
	if !ok || s.Def == nil {
		return true
	}
	if len(s.Def.TypeParams) > 0 && !dictKeyShareGeneric {
		return false
	}
	return !s.IsInitializing || dictKeyShareInitializing
}

var errKeyHandOver = errors.New("dictionary key continues as a tree of nodes")

// handOver turns the unfinished traversal of the string form into the state of
// a keyBuilder. The text written so far is divided among the containers on
// stack, and their remaining elements stay as they are.
func (w *dictKeyWriter) handOver(stack []dictKeyFrame, next Value, hasNext bool) error {
	payload := w.sb.String()
	b := &keyBuilder{stack: make([]*nodeFrame, len(stack))}
	pos, p := 0, 0
	for i := range stack {
		f := &nodeFrame{dictKeyFrame: stack[i], height: int(stack[i].below), shared: i >= w.unshared}
		f.w.splitNodes = true
		b.stack[i] = f
		// The text of this container ends where that of the next one begins,
		// and so do the records of the finished lengths inside it.
		end, last := len(payload), len(w.prefixes)
		if i+1 < len(stack) {
			last = int(stack[i+1].prefix)
			end = w.prefixes[last].at
		}
		for ; p < last; p++ {
			pre := w.prefixes[p]
			f.w.sb.WriteString(payload[pos:pre.at])
			pos = pre.at
			if pre.n < 0 {
				f.reference(keyPart{raw: w.typeArgs[^pre.n]})
			} else {
				f.w.sb.WriteString(strconv.Itoa(pre.n))
				f.w.sb.WriteByte(':')
			}
		}
		tail := payload[pos:end]
		pos = end
		if i+1 < len(stack) {
			// The type of the next container is written again by child.
			var typ strings.Builder
			writeFramedDictField(&typ, dictKeyContainerType(stack[i+1].container))
			tail = strings.TrimSuffix(tail, typ.String())
			p++ // the record of the unfinished length of the next container
		}
		f.w.sb.WriteString(tail)
	}
	if pending := w.pending; pending != (keyPart{}) {
		b.stack[len(b.stack)-1].reference(pending)
	}
	w.builder, w.next, w.hasNext = b, next, hasNext
	return errKeyHandOver
}

// finish turns the outermost unfinished container into its result.
func (b *keyBuilder) finish(f *nodeFrame) keyResult {
	res := keyResult{typ: dictKeyContainerType(f.container), height: f.height + 1, shared: f.shared}
	if len(f.parts) == 0 && f.w.sb.Len() <= dictKeyShortLimit {
		res.str = f.w.sb.String()
		return res
	}
	if f.w.sb.Len() > 0 {
		f.flush(nil)
	}
	node := newKeyNode(f.parts, res.height)
	if node.big == nil && node.size <= uint64(dictKeyShortLimit) {
		res.str = node.String()
		return res
	}
	if dictKeyCompareByValue {
		node.source = f.container
	}
	res.node = node
	if res.shared {
		if dictKeyMode == dictKeyCached {
			keyMemo(f.container).Store(node)
		} else {
			if b.memo == nil {
				b.memo = make(map[any]*keyNode)
			}
			b.memo[f.container] = node
		}
	}
	return res
}

// run completes the key that handOver passed on. It is writeContainer with one
// more shortcut: a memoized container is not entered again.
func (b *keyBuilder) run(next Value, hasNext bool) (keyResult, error) {
	visited := make(map[any]bool, len(b.stack)) // the containers in stack
	for _, f := range b.stack {
		visited[f.container] = true
	}
	for {
		f := b.stack[len(b.stack)-1]
		el, ok := next, hasNext
		if hasNext {
			next, hasNext = nil, false
		} else {
			el, ok = f.w.nextElement(&f.dictKeyFrame)
		}
		if p := f.w.pending; p.node != nil || p.raw != "" {
			// The Key of a dict entry: it adds no depth.
			f.w.pending = keyPart{}
			f.reference(p)
		}
		if !ok {
			delete(visited, f.container)
			r := b.finish(f)
			b.stack = b.stack[:len(b.stack)-1]
			if len(b.stack) == 0 {
				return r, nil
			}
			b.stack[len(b.stack)-1].child(r)
			continue
		}

		v := Force(el)
		typ := dictKeyContainerType(v)
		if typ == "" {
			dk := dictKeyOfLeaf(v)
			f.child(keyResult{typ: dk.Type, str: dk.Key, shared: true})
			continue
		}
		if node := b.memoized(v); node != nil {
			if len(b.stack)+node.height > maxDictKeyDepth {
				return keyResult{}, ErrDictKeyTooDeep
			}
			if dictStatsOn {
				dictStats.memoHits++
			}
			f.child(keyResult{typ: typ, node: node, height: node.height, shared: true})
			continue
		}
		if visited[v] {
			marker := "(...)"
			if typ == "Dict" {
				marker = "{...}"
			}
			f.child(keyResult{typ: typ, str: marker, shared: dictKeyShareCyclic})
			continue
		}
		if len(b.stack) >= maxDictKeyDepth {
			return keyResult{}, ErrDictKeyTooDeep
		}
		visited[v] = true
		if dictStatsOn {
			dictStats.visits++
		}
		b.push(v)
	}
}

func makeDictKeyNodes(v Value) (dictKey, error) {
	v = Force(v)
	typ := dictKeyContainerType(v)
	if typ == "" {
		return dictKey{DictKey: dictKeyOfLeaf(v)}, nil
	}
	if node := memoizedKeyNode(v); node != nil {
		if dictStatsOn {
			dictStats.memoHits++
		}
		return dictKey{DictKey{Type: typ}, node}, nil
	}
	w := dictKeyWriter{splitNodes: true, limited: true, limit: dictKeyShortLimit}
	err := w.writeContainer(v)
	if err == nil {
		return dictKey{DictKey: DictKey{Type: typ, Key: w.key()}}, nil
	}
	if err != errKeyHandOver {
		return dictKey{}, err
	}
	r, err := w.builder.run(w.next, w.hasNext)
	if err != nil {
		return dictKey{}, err
	}
	return dictKey{DictKey{Type: r.typ, Key: r.str}, r.node}, nil
}

// keyMemo is the place where a tuple, dict or struct keeps its node.
func keyMemo(v Value) *keyMemoSlot {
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
