package eval

import (
	"strings"
	"sync"
	"testing"

	"les/pkg/ast"
)

// writeStructDefKey does not write the type arguments themselves. Values that
// differ only in them must still have different keys, also when the arguments
// are long enough to be left out of the text by writeTypeArgs, and when the
// keys are nodes.
func TestDictSharingTypeArguments(t *testing.T) {
	def := &StructDefValue{
		Name:       "Box",
		TypeParams: []ast.TypeParam{{Name: "T"}},
		FieldOrder: []string{"v"},
		FieldTypes: map[string]string{"v": "T"},
	}
	long := strings.Repeat("x", 100)
	args := []string{"Int", "String", "Str", long + "a", long + "b", long + "a?", strings.Repeat("y", 700)}
	mk := func(arg string) Value {
		return &StructInstance{Def: def, TypeArgs: []string{arg}, Fields: map[string]Value{"v": NilValue{}}}
	}
	wraps := []func(Value) Value{
		func(v Value) Value { return v },
		func(v Value) Value { return &TupleValue{Elements: []Value{v, v}} },
		func(v Value) Value {
			k := mustKey(t, v)
			return NewEmptyDict().set(k, v, NilValue{})
		},
	}
	for _, mode := range []int{dictKeyNodes, dictKeyCached} {
		for _, limit := range []int{0, 256} {
			for wi, wrap := range wraps {
				useKeyMode(t, mode, limit)
				var keys []dictKey
				d := NewEmptyDict()
				for _, a := range args {
					v := wrap(mk(a))
					k := mustKey(t, v)
					dictKeyMode = dictKeyFinal
					want := MakeDictKey(v)
					dictKeyMode = mode
					if keyText(k) != want.Key || hashKey(k) != hashDictKey(want) {
						t.Fatalf("mode %d L=%d wrap %d %.10s: %q, want %q", mode, limit, wi, a, keyText(k), want.Key)
					}
					keys = append(keys, k)
					d = d.set(k, v, StringValue(a))
				}
				if d.Len() != len(args) {
					t.Fatalf("mode %d L=%d wrap %d: %d entries for %d types", mode, limit, wi, d.Len(), len(args))
				}
				for i, a := range keys {
					for j, b := range keys {
						if equalKeys(a.Key, a.node, b.Key, b.node) != (i == j) {
							t.Fatalf("mode %d L=%d wrap %d: keys %d and %d", mode, limit, wi, i, j)
						}
					}
				}
			}
		}
	}
}

// Nodes are shared between dicts, so their hash memo may be used from several
// goroutines. Run with -race.
func TestDictSharingConcurrentHash(t *testing.T) {
	useKeyMode(t, dictKeyCached, 0)
	for round := 0; round < 20; round++ {
		var v Value = NewIntValue(int64(round))
		for i := 0; i < 40; i++ {
			v = &TupleValue{Elements: []Value{v, StringValue("abc"), v}}
		}
		node := mustKey(t, v).node
		// Hashes with all 256 low bytes, from a fresh memo and in two orders.
		var fresh [256]uint64
		for i := range fresh {
			fresh[i] = newKeyNode(node.parts, node.height).apply(uint64(i))
		}
		var wg sync.WaitGroup
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for n := 0; n < 512; n++ {
					i := n % 256
					if g%2 == 1 {
						i = 255 - i
					}
					if got := node.apply(uint64(i)); got != fresh[i] {
						t.Errorf("round %d low %d: %x, want %x", round, i, got, fresh[i])
						return
					}
				}
			}()
		}
		wg.Wait()
	}
}
