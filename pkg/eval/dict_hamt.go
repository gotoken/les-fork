package eval

import (
	"math/bits"
	"sort"
)

const (
	hamtBits     = 5
	hamtMask     = (1 << hamtBits) - 1
	hamtMaxShift = 65 // 13 levels * 5 bits covers all 64 hash bits
)

// hamtEntry stores a canonical DictKey alongside its original Les key Value and mapped Value.
type hamtEntry struct {
	key    DictKey
	keyVal Value
	val    Value
	node   *keyNode // stands for key.Key when set
}

func (e *hamtEntry) matches(k dictKey) bool {
	if e.node == nil && k.node == nil {
		return e.key == k.DictKey
	}
	return e.key.Type == k.Type && equalKeys(e.key.Key, e.node, k.Key, k.node)
}

// publicKey returns the DictKey of e, writing out a node key.
func (e *hamtEntry) publicKey() DictKey {
	if e.node == nil {
		return e.key
	}
	return DictKey{Type: e.key.Type, Key: e.node.String()}
}

type hamtNode interface {
	hamtNodeMarker()
}

type hamtLeaf struct {
	hash  uint64
	entry hamtEntry
}

func (*hamtLeaf) hamtNodeMarker() {}

type hamtCollision struct {
	hash    uint64
	entries []hamtEntry
}

func (*hamtCollision) hamtNodeMarker() {}

type hamtBitmapNode struct {
	bitmap   uint32
	children []hamtNode
}

func (*hamtBitmapNode) hamtNodeMarker() {}

// hashDictKey computes a fast, deterministic 64-bit FNV-1a hash of dk without allocations.
func hashDictKey(dk DictKey) uint64 {
	return hashKey(dictKey{DictKey: dk})
}

// hashKey is the FNV-1a hash of Type, 0xff and Key, whether Key is a string or
// a node.
func hashKey(k dictKey) uint64 {
	h := fnvString(fnvOffset, k.Type)
	h ^= 0xff
	h *= fnvPrime
	if k.node != nil {
		h = k.node.apply(h)
	} else {
		h = fnvString(h, k.Key)
	}
	switch dictHashMode {
	case "const": // every key collides
		return 7
	case "deep": // distinct low bits only: long shared prefixes, late branches
		return h << 40
	case "low": // 4 distinct hashes: branches and collision nodes together
		return h & 3
	case "alt": // same quality, different order
		return bits.Reverse64(h)
	}
	return h
}

func (e *hamtEntry) ik() dictKey { return dictKey{e.key, e.node} }

func hamtBitPos(hash uint64, shift uint) uint32 {
	return uint32(1) << ((hash >> shift) & hamtMask)
}

func hamtIndex(bitmap, bit uint32) int {
	return bits.OnesCount32(bitmap & (bit - 1))
}

func hamtGet(n hamtNode, hash uint64, shift uint, dk DictKey) (hamtEntry, bool) {
	return hamtFind(n, hash, shift, dictKey{DictKey: dk})
}

func hamtFind(n hamtNode, hash uint64, shift uint, k dictKey) (hamtEntry, bool) {
	for n != nil {
		switch node := n.(type) {
		case *hamtLeaf:
			if node.hash == hash && node.entry.matches(k) {
				return node.entry, true
			}
			return hamtEntry{}, false
		case *hamtCollision:
			if node.hash != hash {
				return hamtEntry{}, false
			}
			for _, e := range node.entries {
				if e.matches(k) {
					return e, true
				}
			}
			return hamtEntry{}, false
		case *hamtBitmapNode:
			bit := hamtBitPos(hash, shift)
			if node.bitmap&bit == 0 {
				return hamtEntry{}, false
			}
			idx := hamtIndex(node.bitmap, bit)
			n = node.children[idx]
			shift += hamtBits
		default:
			return hamtEntry{}, false
		}
	}
	return hamtEntry{}, false
}

func hamtSet(n hamtNode, hash uint64, shift uint, entry hamtEntry) (hamtNode, bool) {
	if n == nil {
		return &hamtLeaf{hash: hash, entry: entry}, true
	}
	switch node := n.(type) {
	case *hamtLeaf:
		if node.hash == hash && node.entry.matches(entry.ik()) {
			return &hamtLeaf{hash: hash, entry: entry}, false
		}
		if node.hash == hash {
			return &hamtCollision{
				hash:    hash,
				entries: []hamtEntry{node.entry, entry},
			}, true
		}
		return hamtMergeLeaves(shift, node, &hamtLeaf{hash: hash, entry: entry}), true

	case *hamtCollision:
		if node.hash == hash {
			for i, existing := range node.entries {
				if existing.matches(entry.ik()) {
					cp := make([]hamtEntry, len(node.entries))
					copy(cp, node.entries)
					cp[i] = entry
					return &hamtCollision{hash: hash, entries: cp}, false
				}
			}
			cp := make([]hamtEntry, len(node.entries)+1)
			copy(cp, node.entries)
			cp[len(node.entries)] = entry
			return &hamtCollision{hash: hash, entries: cp}, true
		}
		// Distinct hash collided at an earlier prefix; split into a bitmap node.
		return hamtMergeDistinct(shift, node.hash, node, hash, &hamtLeaf{hash: hash, entry: entry}), true

	case *hamtBitmapNode:
		bit := hamtBitPos(hash, shift)
		idx := hamtIndex(node.bitmap, bit)
		if node.bitmap&bit == 0 {
			newChildren := make([]hamtNode, len(node.children)+1)
			copy(newChildren[:idx], node.children[:idx])
			newChildren[idx] = &hamtLeaf{hash: hash, entry: entry}
			copy(newChildren[idx+1:], node.children[idx:])
			return &hamtBitmapNode{
				bitmap:   node.bitmap | bit,
				children: newChildren,
			}, true
		}
		updatedChild, added := hamtSet(node.children[idx], hash, shift+hamtBits, entry)
		newChildren := make([]hamtNode, len(node.children))
		copy(newChildren, node.children)
		newChildren[idx] = updatedChild
		return &hamtBitmapNode{
			bitmap:   node.bitmap,
			children: newChildren,
		}, added
	}
	return &hamtLeaf{hash: hash, entry: entry}, true
}

func hamtMergeLeaves(shift uint, a, b *hamtLeaf) hamtNode {
	return hamtMergeDistinct(shift, a.hash, a, b.hash, b)
}

func hamtMergeDistinct(shift uint, h1 uint64, n1 hamtNode, h2 uint64, n2 hamtNode) hamtNode {
	if shift >= hamtMaxShift {
		// Unreachable for distinct 64-bit hashes, but guard defensively.
		return &hamtBitmapNode{bitmap: 3, children: []hamtNode{n1, n2}}
	}
	b1 := hamtBitPos(h1, shift)
	b2 := hamtBitPos(h2, shift)
	if b1 == b2 {
		child := hamtMergeDistinct(shift+hamtBits, h1, n1, h2, n2)
		return &hamtBitmapNode{
			bitmap:   b1,
			children: []hamtNode{child},
		}
	}
	if b1 < b2 {
		return &hamtBitmapNode{
			bitmap:   b1 | b2,
			children: []hamtNode{n1, n2},
		}
	}
	return &hamtBitmapNode{
		bitmap:   b1 | b2,
		children: []hamtNode{n2, n1},
	}
}

func hamtDelete(n hamtNode, hash uint64, shift uint, dk DictKey) (hamtNode, bool) {
	return hamtRemove(n, hash, shift, dictKey{DictKey: dk})
}

func hamtRemove(n hamtNode, hash uint64, shift uint, k dictKey) (hamtNode, bool) {
	if n == nil {
		return nil, false
	}
	switch node := n.(type) {
	case *hamtLeaf:
		if node.hash == hash && node.entry.matches(k) {
			return nil, true
		}
		return node, false

	case *hamtCollision:
		if node.hash != hash {
			return node, false
		}
		found := -1
		for i, e := range node.entries {
			if e.matches(k) {
				found = i
				break
			}
		}
		if found == -1 {
			return node, false
		}
		if len(node.entries) <= 1 {
			return nil, true
		}
		if len(node.entries) == 2 {
			other := node.entries[1-found]
			return &hamtLeaf{hash: hash, entry: other}, true
		}
		cp := make([]hamtEntry, 0, len(node.entries)-1)
		cp = append(cp, node.entries[:found]...)
		cp = append(cp, node.entries[found+1:]...)
		return &hamtCollision{hash: hash, entries: cp}, true

	case *hamtBitmapNode:
		bit := hamtBitPos(hash, shift)
		if node.bitmap&bit == 0 {
			return node, false
		}
		idx := hamtIndex(node.bitmap, bit)
		updatedChild, deleted := hamtRemove(node.children[idx], hash, shift+hamtBits, k)
		if !deleted {
			return node, false
		}
		if updatedChild == nil {
			if len(node.children) == 1 {
				return nil, true
			}
			newBitmap := node.bitmap &^ bit
			newChildren := make([]hamtNode, 0, len(node.children)-1)
			newChildren = append(newChildren, node.children[:idx]...)
			newChildren = append(newChildren, node.children[idx+1:]...)
			if len(newChildren) == 1 {
				switch sole := newChildren[0].(type) {
				case *hamtLeaf, *hamtCollision:
					return sole, true
				}
			}
			return &hamtBitmapNode{
				bitmap:   newBitmap,
				children: newChildren,
			}, true
		}
		if len(node.children) == 1 {
			switch sole := updatedChild.(type) {
			case *hamtLeaf, *hamtCollision:
				return sole, true
			}
		}
		newChildren := make([]hamtNode, len(node.children))
		copy(newChildren, node.children)
		newChildren[idx] = updatedChild
		return &hamtBitmapNode{
			bitmap:   node.bitmap,
			children: newChildren,
		}, true
	}
	return n, false
}

func hamtForEachWithHash(n hamtNode, fn func(uint64, hamtEntry) bool) bool {
	if n == nil {
		return true
	}
	switch node := n.(type) {
	case *hamtLeaf:
		return fn(node.hash, node.entry)
	case *hamtCollision:
		for _, e := range node.entries {
			if !fn(node.hash, e) {
				return false
			}
		}
		return true
	case *hamtBitmapNode:
		for _, child := range node.children {
			if !hamtForEachWithHash(child, fn) {
				return false
			}
		}
		return true
	}
	return true
}

func hamtForEach(n hamtNode, fn func(hamtEntry) bool) bool {
	return hamtForEachWithHash(n, func(_ uint64, e hamtEntry) bool {
		return fn(e)
	})
}

func sortHamtEntries(entries []hamtEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := &entries[i], &entries[j]
		if a.key.Type != b.key.Type {
			return a.key.Type < b.key.Type
		}
		if a.node == nil && b.node == nil {
			return a.key.Key < b.key.Key
		}
		return compareKeys(a.key.Key, a.node, b.key.Key, b.node) < 0
	})
}

var emptyDictSingleton = &DictValue{}

// NewEmptyDict returns the shared immutable empty DictValue.
func NewEmptyDict() *DictValue {
	return emptyDictSingleton
}

// Len returns the number of entries in d in O(1).
func (d *DictValue) Len() int {
	if d == nil {
		return 0
	}
	return d.size
}

// Has reports whether key dk exists in d in O(log32 n).
func (d *DictValue) Has(dk DictKey) bool {
	_, ok := d.find(dictKey{DictKey: dk})
	return ok
}

// Get looks up value by dk in O(log32 n).
func (d *DictValue) Get(dk DictKey) (Value, bool) {
	return d.get(dictKey{DictKey: dk})
}

func (d *DictValue) has(k dictKey) bool {
	_, ok := d.find(k)
	return ok
}

func (d *DictValue) get(k dictKey) (Value, bool) {
	e, ok := d.find(k)
	if !ok {
		return nil, false
	}
	return e.val, true
}

func (d *DictValue) find(k dictKey) (hamtEntry, bool) {
	if d == nil || d.root == nil {
		return hamtEntry{}, false
	}
	if dictStatsOn {
		defer dictStats.lookupDone(dictStats.enter())
	}
	return hamtFind(d.root, hashKey(k), 0, k)
}

// Set returns a new persistent DictValue with dk mapped to val using O(log32 n) structural sharing.
func (d *DictValue) Set(dk DictKey, keyVal Value, val Value) *DictValue {
	return d.set(dictKey{DictKey: dk}, keyVal, val)
}

func (d *DictValue) set(k dictKey, keyVal Value, val Value) *DictValue {
	var root hamtNode
	size := 0
	if d != nil {
		root = d.root
		size = d.size
	}
	if dictStatsOn {
		defer dictStats.setDone(dictStats.enter())
	}
	newRoot, added := hamtSet(root, hashKey(k), 0, hamtEntry{
		key:    k.DictKey,
		node:   k.node,
		keyVal: keyVal,
		val:    val,
	})
	if added {
		size++
	}
	return &DictValue{root: newRoot, size: size}
}

// Delete returns a new persistent DictValue without dk using O(log32 n) structural sharing.
// If dk is absent, returns d unchanged without allocation.
func (d *DictValue) Delete(dk DictKey) *DictValue {
	return d.delete(dictKey{DictKey: dk})
}

func (d *DictValue) delete(k dictKey) *DictValue {
	if d == nil || d.root == nil {
		return NewEmptyDict()
	}
	if dictStatsOn {
		defer dictStats.leave(dictStats.enter())
	}
	newRoot, deleted := hamtRemove(d.root, hashKey(k), 0, k)
	if !deleted {
		return d
	}
	if newRoot == nil {
		return emptyDictSingleton
	}
	return &DictValue{root: newRoot, size: d.size - 1}
}

// Merge returns a new persistent DictValue combining d and other (other wins on matching keys).
func (d *DictValue) Merge(other *DictValue) *DictValue {
	if other == nil || other.size == 0 {
		if d == nil {
			return emptyDictSingleton
		}
		return d
	}
	if d == nil || d.size == 0 {
		return other
	}
	if d == other {
		return d
	}
	if dictStatsOn {
		defer dictStats.leave(dictStats.enter())
	}
	root := d.root
	size := d.size
	hamtForEachWithHash(other.root, func(h uint64, e hamtEntry) bool {
		var added bool
		root, added = hamtSet(root, h, 0, e)
		if added {
			size++
		}
		return true
	})
	return &DictValue{root: root, size: size}
}

// ForEach visits every entry in d; stops early if fn returns false.
func (d *DictValue) ForEach(fn func(dk DictKey, keyVal Value, val Value) bool) {
	if d == nil || d.root == nil {
		return
	}
	hamtForEach(d.root, func(e hamtEntry) bool {
		return fn(e.publicKey(), e.keyVal, e.val)
	})
}

// forEachEntry is ForEach without writing out node keys.
func (d *DictValue) forEachEntry(fn func(e hamtEntry) bool) {
	if d == nil || d.root == nil {
		return
	}
	hamtForEach(d.root, fn)
}

// SortedEntries returns all entries in deterministic (Type, Key) ascending order.
func (d *DictValue) SortedEntries() []hamtEntry {
	if d == nil || d.size == 0 {
		return nil
	}
	entries := make([]hamtEntry, 0, d.size)
	hamtForEach(d.root, func(e hamtEntry) bool {
		entries = append(entries, e)
		return true
	})
	if dictStatsOn {
		defer dictStats.leave(dictStats.enter())
	}
	sortHamtEntries(entries)
	return entries
}
