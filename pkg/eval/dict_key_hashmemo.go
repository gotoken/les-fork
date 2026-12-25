package eval

import "sync/atomic"

// hashMemo remembers, for each low byte of an incoming hash, the constant c of
// the FNV-1a hash over one node (see keyNode.apply). It may be used from several
// goroutines: c is a function of the node and the low byte alone, so writers of
// the same entry store the same value, and an entry is published only after its
// value is stored. Nothing is ever copied or replaced.
//
// Most nodes see one low byte only; that entry is kept alone. The others go into
// a two-level table that is allocated as needed: at most one root of 16 pointers
// and 16 pages of 16 values, about 2.5 KiB for a node that has seen all 256.
type hashMemo struct {
	one  atomic.Pointer[lowHash]
	more atomic.Pointer[hashRoot]
}

type lowHash struct {
	low byte
	c   uint64
}

type hashRoot [16]atomic.Pointer[hashPage]

type hashPage struct {
	has atomic.Uint32 // bit i: c[i] is set
	c   [16]atomic.Uint64
}

func (m *hashMemo) get(low byte) (uint64, bool) {
	if p := m.one.Load(); p != nil && p.low == low {
		return p.c, true
	}
	if r := m.more.Load(); r != nil {
		if p := r[low>>4].Load(); p != nil && p.has.Load()&(1<<(low&15)) != 0 {
			return p.c[low&15].Load(), true
		}
	}
	return 0, false
}

func (m *hashMemo) put(low byte, c uint64) {
	if m.one.Load() == nil && m.one.CompareAndSwap(nil, &lowHash{low, c}) {
		return
	}
	r := m.more.Load()
	if r == nil {
		m.more.CompareAndSwap(nil, new(hashRoot))
		r = m.more.Load()
	}
	p := r[low>>4].Load()
	if p == nil {
		r[low>>4].CompareAndSwap(nil, new(hashPage))
		p = r[low>>4].Load()
	}
	p.c[low&15].Store(c)
	p.has.Or(1 << (low & 15))
}
