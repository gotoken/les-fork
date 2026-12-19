package eval

import (
	"fmt"
	"math/bits"
	"math/rand"
	"testing"
)

func TestDictHAMTPersistenceAndScale(t *testing.T) {
	const total = 5000
	snapshots := make([]*DictValue, 0, total/500+1)
	d := NewEmptyDict()

	for i := 0; i < total; i++ {
		kVal := NewIntValue(int64(i))
		dk := MakeDictKey(kVal)
		d = d.Set(dk, kVal, NewIntValue(int64(i*10)))
		if (i+1)%500 == 0 {
			snapshots = append(snapshots, d)
		}
	}

	if d.Len() != total {
		t.Fatalf("expected Len=%d, got %d", total, d.Len())
	}

	// Verify all keys and values in final version
	for i := 0; i < total; i++ {
		dk := MakeDictKey(NewIntValue(int64(i)))
		v, ok := d.Get(dk)
		if !ok {
			t.Fatalf("missing key %d", i)
		}
		iv, ok := v.(IntValue)
		if !ok || !iv.Equal(NewIntValue(int64(i*10))) {
			t.Fatalf("key %d: got %v, want %d", i, v, i*10)
		}
	}

	// Verify snapshots were never mutated by later updates
	for idx, snap := range snapshots {
		wantLen := (idx + 1) * 500
		if snap.Len() != wantLen {
			t.Fatalf("snapshot %d: expected Len=%d, got %d", idx, wantLen, snap.Len())
		}
		if snap.Has(MakeDictKey(NewIntValue(int64(wantLen)))) {
			t.Fatalf("snapshot %d unexpectedly contains later key %d", idx, wantLen)
		}
	}

	// Overwrite every even key without changing Len
	updated := d
	for i := 0; i < total; i += 2 {
		kVal := NewIntValue(int64(i))
		updated = updated.Set(MakeDictKey(kVal), kVal, NewIntValue(int64(-i)))
	}
	if updated.Len() != total {
		t.Fatalf("overwrite changed Len: got %d, want %d", updated.Len(), total)
	}
	// Original d remains untouched
	if v, _ := d.Get(MakeDictKey(NewIntValue(2))); !v.(IntValue).Equal(NewIntValue(20)) {
		t.Fatalf("original dict mutated after overwrite: got %v", v)
	}
	if v, _ := updated.Get(MakeDictKey(NewIntValue(2))); !v.(IntValue).Equal(NewIntValue(-2)) {
		t.Fatalf("updated dict wrong value: got %v", v)
	}

	// Delete missing key returns identical pointer (zero allocation)
	same := updated.Delete(MakeDictKey(NewIntValue(total + 1)))
	if same != updated {
		t.Fatalf("deleting absent key should return identical DictValue pointer")
	}

	// Delete all keys back down to empty singleton
	shrunk := updated
	for i := 0; i < total; i++ {
		dk := MakeDictKey(NewIntValue(int64(i)))
		shrunk = shrunk.Delete(dk)
		if shrunk.Has(dk) {
			t.Fatalf("key %d still present after delete", i)
		}
	}
	if shrunk.Len() != 0 || shrunk.root != nil {
		t.Fatalf("expected empty HAMT after deleting all keys, got len=%d root=%T", shrunk.Len(), shrunk.root)
	}
	// Previous version remains complete
	if updated.Len() != total {
		t.Fatalf("updated dict mutated after deletes: len=%d", updated.Len())
	}
}

func TestDictHAMTStructuralSharing(t *testing.T) {
	// Populate enough keys so root is a hamtBitmapNode with multiple children
	d := NewEmptyDict()
	for i := 0; i < 64; i++ {
		kVal := StringValue(fmt.Sprintf("key-%03d", i))
		d = d.Set(MakeDictKey(kVal), kVal, NewIntValue(int64(i)))
	}
	root1, ok := d.root.(*hamtBitmapNode)
	if !ok || len(root1.children) < 4 {
		t.Fatalf("expected multi-child bitmap root, got %T", d.root)
	}

	// Insert one new key and verify untouched sibling subtrees share exact pointers
	kNew := StringValue("key-brand-new")
	d2 := d.Set(MakeDictKey(kNew), kNew, NewIntValue(999))
	root2, ok := d2.root.(*hamtBitmapNode)
	if !ok {
		t.Fatalf("expected bitmap root after insert, got %T", d2.root)
	}
	shared := 0
	for _, c1 := range root1.children {
		for _, c2 := range root2.children {
			if c1 == c2 {
				shared++
				break
			}
		}
	}
	if shared < len(root1.children)-1 {
		t.Fatalf("expected structural sharing of at least %d sibling subtrees, got %d", len(root1.children)-1, shared)
	}
}

func TestDictHAMTForcedHashCollisionAndCompression(t *testing.T) {
	const forcedHash uint64 = 0xdeadbeefcafebabe
	k1 := DictKey{Type: "String", Key: "col-1"}
	k2 := DictKey{Type: "String", Key: "col-2"}
	k3 := DictKey{Type: "String", Key: "col-3"}

	var root hamtNode
	var added bool
	root, added = hamtSet(root, forcedHash, 0, hamtEntry{key: k1, keyVal: StringValue("col-1"), val: NewIntValue(1)})
	if !added {
		t.Fatal("expected added=true for k1")
	}
	root, added = hamtSet(root, forcedHash, 0, hamtEntry{key: k2, keyVal: StringValue("col-2"), val: NewIntValue(2)})
	if !added {
		t.Fatal("expected added=true for k2")
	}
	if _, ok := root.(*hamtCollision); !ok {
		t.Fatalf("expected *hamtCollision after 2 identical hashes, got %T", root)
	}
	root, added = hamtSet(root, forcedHash, 0, hamtEntry{key: k3, keyVal: StringValue("col-3"), val: NewIntValue(3)})
	if !added {
		t.Fatal("expected added=true for k3")
	}
	// Update existing key inside collision node
	rootUpdated, added := hamtSet(root, forcedHash, 0, hamtEntry{key: k2, keyVal: StringValue("col-2"), val: NewIntValue(22)})
	if added {
		t.Fatal("expected added=false when updating existing collision key")
	}
	// Original collision node must remain immutable
	if e, ok := hamtGet(root, forcedHash, 0, k2); !ok || !e.val.(IntValue).Equal(NewIntValue(2)) {
		t.Fatalf("original collision node mutated: got %v ok=%v", e, ok)
	}
	if e, ok := hamtGet(rootUpdated, forcedHash, 0, k2); !ok || !e.val.(IntValue).Equal(NewIntValue(22)) {
		t.Fatalf("updated collision node mismatch: got %v ok=%v", e, ok)
	}

	// Merge distinct hash sharing low bits with collision node -> bitmap split
	otherHash := forcedHash ^ (uint64(1) << 25)
	kOther := DictKey{Type: "String", Key: "other"}
	merged, added := hamtSet(rootUpdated, otherHash, 0, hamtEntry{key: kOther, keyVal: StringValue("other"), val: NewIntValue(99)})
	if !added {
		t.Fatal("expected added=true for kOther")
	}
	if e, ok := hamtGet(merged, forcedHash, 0, k3); !ok || !e.val.(IntValue).Equal(NewIntValue(3)) {
		t.Fatalf("lookup k3 after split failed: got %v ok=%v", e, ok)
	}
	if e, ok := hamtGet(merged, otherHash, 0, kOther); !ok || !e.val.(IntValue).Equal(NewIntValue(99)) {
		t.Fatalf("lookup kOther after split failed: got %v ok=%v", e, ok)
	}

	// Deleting kOther should compress path back to the collision node
	compressed, deleted := hamtDelete(merged, otherHash, 0, kOther)
	if !deleted {
		t.Fatal("expected deleted=true for kOther")
	}
	if _, ok := compressed.(*hamtCollision); !ok {
		t.Fatalf("expected path compression back to *hamtCollision, got %T", compressed)
	}

	// Deleting from 3-entry collision down to 1 entry degrades to *hamtLeaf, then nil
	c2, deleted := hamtDelete(compressed, forcedHash, 0, k1)
	if !deleted {
		t.Fatal("expected deleted=true for k1")
	}
	if _, ok := c2.(*hamtCollision); !ok {
		t.Fatalf("expected *hamtCollision with 2 entries, got %T", c2)
	}
	c1, deleted := hamtDelete(c2, forcedHash, 0, k2)
	if !deleted {
		t.Fatal("expected deleted=true for k2")
	}
	leaf, ok := c1.(*hamtLeaf)
	if !ok || leaf.entry.key != k3 {
		t.Fatalf("expected *hamtLeaf for k3, got %T (%v)", c1, c1)
	}
	c0, deleted := hamtDelete(c1, forcedHash, 0, k3)
	if !deleted || c0 != nil {
		t.Fatalf("expected nil after deleting last key, got %T deleted=%v", c0, deleted)
	}
}

func TestDictHAMTLesIntegrationLinearUpdates(t *testing.T) {
	code := `
d = {}
i = 0
for i < 5000:
    d = d.Set(i, i * 2)
    i = i + 1
d_del = d.Delete(1234)
print d.Len(), "|", d[1234], "|", d_del.Len(), "|", d_del.Has(1234), "|", d.Has(1234), "|"
d_m = {"a": 1}.Merge({"b": 2, "a": 10})
print d_m["a"], "|", d_m["b"], "|", d_m.Keys()
`
	out, err := runPhase1Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := "5000|2468|4999|false|true|10|2|(a, b)"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func assertHAMTInvariants(t *testing.T, d *DictValue) {
	t.Helper()
	if d == nil {
		return
	}
	if d.size == 0 {
		if d.root != nil {
			t.Fatalf("empty DictValue has non-nil root %T", d.root)
		}
		return
	}
	if d.root == nil {
		t.Fatalf("non-empty DictValue (size=%d) has nil root", d.size)
	}
	var count int
	var walk func(n hamtNode, shift uint, pathPrefix uint64)
	walk = func(n hamtNode, shift uint, pathPrefix uint64) {
		if n == nil {
			t.Fatalf("unexpected nil child at shift=%d", shift)
		}
		mask := uint64(0)
		if shift > 0 {
			if shift >= 64 {
				mask = ^uint64(0)
			} else {
				mask = (uint64(1) << shift) - 1
			}
		}
		switch node := n.(type) {
		case *hamtLeaf:
			expectedHash := hashDictKey(node.entry.key)
			if node.hash != expectedHash {
				t.Fatalf("leaf hash mismatch: got %x want %x", node.hash, expectedHash)
			}
			if (node.hash & mask) != (pathPrefix & mask) {
				t.Fatalf("leaf placed on wrong bit path at shift=%d: hash=%x prefix=%x", shift, node.hash, pathPrefix)
			}
			count++
		case *hamtCollision:
			if len(node.entries) < 2 {
				t.Fatalf("collision node has %d entries (must be >= 2)", len(node.entries))
			}
			if (node.hash & mask) != (pathPrefix & mask) {
				t.Fatalf("collision placed on wrong bit path at shift=%d", shift)
			}
			seen := make(map[DictKey]bool, len(node.entries))
			for _, e := range node.entries {
				if hashDictKey(e.key) != node.hash {
					t.Fatalf("collision entry hash mismatch for %v", e.key)
				}
				if seen[e.key] {
					t.Fatalf("duplicate key %v inside collision node", e.key)
				}
				seen[e.key] = true
				count++
			}
		case *hamtBitmapNode:
			if len(node.children) == 0 {
				t.Fatalf("bitmap node at shift=%d has 0 children", shift)
			}
			if bits.OnesCount32(node.bitmap) != len(node.children) {
				t.Fatalf("bitmap popcount %d != len(children) %d", bits.OnesCount32(node.bitmap), len(node.children))
			}
			if len(node.children) == 1 {
				switch node.children[0].(type) {
				case *hamtLeaf, *hamtCollision:
					t.Fatalf("uncompressed 1-child bitmap node holding %T at shift=%d", node.children[0], shift)
				}
			}
			bm := node.bitmap
			for i, child := range node.children {
				slot := uint(bits.TrailingZeros32(bm))
				bm &^= uint32(1) << slot
				nextPrefix := pathPrefix | (uint64(slot) << shift)
				_ = i
				walk(child, shift+hamtBits, nextPrefix)
			}
		default:
			t.Fatalf("unknown hamtNode type %T", n)
		}
	}
	walk(d.root, 0, 0)
	if count != d.size {
		t.Fatalf("walked entry count %d != DictValue.size %d", count, d.size)
	}
}

func TestDictHAMTRandomModelAndInvariants(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	const keySpace = 200
	const steps = 3000

	type snap struct {
		dict  *DictValue
		model map[DictKey]int64
	}
	var snaps []snap

	d := NewEmptyDict()
	model := make(map[DictKey]int64)

	cloneModel := func(m map[DictKey]int64) map[DictKey]int64 {
		cp := make(map[DictKey]int64, len(m))
		for k, v := range m {
			cp[k] = v
		}
		return cp
	}

	verifyAgainstModel := func(dv *DictValue, m map[DictKey]int64) {
		t.Helper()
		assertHAMTInvariants(t, dv)
		if dv.Len() != len(m) {
			t.Fatalf("Len mismatch: dict=%d model=%d", dv.Len(), len(m))
		}
		for dk, want := range m {
			v, ok := dv.Get(dk)
			if !ok {
				t.Fatalf("missing key %v in HAMT", dk)
			}
			if !v.(IntValue).Equal(NewIntValue(want)) {
				t.Fatalf("key %v: got %v want %d", dk, v, want)
			}
		}
	}

	for step := 0; step < steps; step++ {
		op := rng.Intn(10)
		kIdx := rng.Intn(keySpace)
		var kVal Value
		if kIdx%2 == 0 {
			kVal = NewIntValue(int64(kIdx))
		} else {
			kVal = StringValue(fmt.Sprintf("k%d", kIdx))
		}
		dk := MakeDictKey(kVal)

		switch {
		case op < 5: // Set / overwrite
			val := int64(rng.Intn(100000))
			d = d.Set(dk, kVal, NewIntValue(val))
			model[dk] = val
		case op < 8: // Delete
			d = d.Delete(dk)
			delete(model, dk)
		case op == 8: // Self-merge short-circuit
			merged := d.Merge(d)
			if merged != d {
				t.Fatalf("step %d: self-merge should return identical pointer", step)
			}
		default: // Merge with a random small dict
			other := NewEmptyDict()
			otherModel := make(map[DictKey]int64)
			for j := 0; j < 8; j++ {
				okIdx := rng.Intn(keySpace)
				okVal := StringValue(fmt.Sprintf("k%d", okIdx))
				odk := MakeDictKey(okVal)
				ov := int64(rng.Intn(100000))
				other = other.Set(odk, okVal, NewIntValue(ov))
				otherModel[odk] = ov
			}
			d = d.Merge(other)
			for odk, ov := range otherModel {
				model[odk] = ov
			}
		}

		if step%100 == 0 {
			verifyAgainstModel(d, model)
			snaps = append(snaps, snap{dict: d, model: cloneModel(model)})
		}
	}

	verifyAgainstModel(d, model)
	// Verify all historical snapshots remain completely intact and invariant-valid
	for i, s := range snaps {
		verifyAgainstModel(s.dict, s.model)
		_ = i
	}
}

func BenchmarkDictHAMTSet(b *testing.B) {
	base := NewEmptyDict()
	for i := 0; i < 4096; i++ {
		kv := NewIntValue(int64(i))
		base = base.Set(MakeDictKey(kv), kv, kv)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		kv := NewIntValue(int64(4096 + (i & 1023)))
		_ = base.Set(MakeDictKey(kv), kv, kv)
	}
}

func BenchmarkDictHAMTGet(b *testing.B) {
	base := NewEmptyDict()
	keys := make([]DictKey, 4096)
	for i := 0; i < 4096; i++ {
		kv := NewIntValue(int64(i))
		dk := MakeDictKey(kv)
		keys[i] = dk
		base = base.Set(dk, kv, kv)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = base.Get(keys[i&4095])
	}
}

func BenchmarkDictHAMTDelete(b *testing.B) {
	base := NewEmptyDict()
	keys := make([]DictKey, 4096)
	for i := 0; i < 4096; i++ {
		kv := NewIntValue(int64(i))
		dk := MakeDictKey(kv)
		keys[i] = dk
		base = base.Set(dk, kv, kv)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = base.Delete(keys[i&4095])
	}
}
