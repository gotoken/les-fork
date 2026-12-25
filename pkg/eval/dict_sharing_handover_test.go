package eval

import (
	"fmt"
	"strings"
	"testing"
)

// The node modes start a key as a string and hand the unfinished traversal over
// to the node builder. Go code that runs while an element is forced can change
// containers on either side of that point, so nothing may be read twice.
func TestDictSharingHandOverMutation(t *testing.T) {
	num := func(n int64) Value { return NewIntValue(n) }
	def := &StructDefValue{Name: "HandOver"}

	// Each case builds a value that changes itself while its key is built.
	cases := map[string]func(pad Value) Value{
		"tuple element replaced after it was read": func(pad Value) Value {
			v := &TupleValue{}
			v.Elements = []Value{pad, NewActionThunk(func() (Value, error) { v.Elements[0] = num(9); return num(1), nil }), num(2)}
			return v
		},
		"tuple slice replaced": func(pad Value) Value {
			v := &TupleValue{}
			v.Elements = []Value{NewActionThunk(func() (Value, error) { v.Elements = []Value{num(9)}; return pad, nil }), num(2)}
			return v
		},
		"outer container changed from inside": func(pad Value) Value {
			outer := &TupleValue{}
			inner := &TupleValue{Elements: []Value{pad, NewActionThunk(func() (Value, error) {
				outer.Elements[0] = num(9)
				outer.Elements = []Value{num(8)}
				return num(1), nil
			})}}
			outer.Elements = []Value{num(7), inner, num(3)}
			return outer
		},
		"field read before it changes": func(pad Value) Value {
			def.FieldOrder = []string{"a", "b", "c"}
			v := &StructInstance{Def: def, Fields: map[string]Value{"a": pad, "c": num(3)}}
			v.Fields["b"] = NewActionThunk(func() (Value, error) {
				v.Fields["a"] = num(9)
				v.Fields["c"] = num(4)
				def.FieldOrder = def.FieldOrder[:1]
				return num(2), nil
			})
			return v
		},
		"generic struct inferred from a lazy field": func(pad Value) Value {
			v := &StructInstance{Def: shareBoxDef, Fields: map[string]Value{}}
			v.Fields["v"] = NewActionThunk(func() (Value, error) { return num(1), nil })
			return &TupleValue{Elements: []Value{v, pad, v}}
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			for _, size := range []int{1, 63, 65, 200, 300} {
				pad := StringValue(strings.Repeat("p", size))
				useKeyMode(t, dictKeyFinal, 256)
				want := mustKey(t, build(pad))
				for _, m := range shareModes {
					for limit := 0; limit <= 420; limit++ {
						dictKeyMode, dictKeyShortLimit = m.mode, limit
						k := mustKey(t, build(pad))
						if k.Type != want.Type || keyText(k) != want.Key {
							t.Fatalf("%s L=%d pad %d: got %q, want %q", m.name, limit, size, keyText(k), want.Key)
						}
						if got := fmt.Sprint(hashKey(k)); got != fmt.Sprint(hashDictKey(want.DictKey)) {
							t.Fatalf("%s L=%d pad %d: hash differs", m.name, limit, size)
						}
					}
				}
			}
		})
	}
}
