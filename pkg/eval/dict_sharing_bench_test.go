package eval

// Benchmarks of shallow keys, to be compared with the same benchmarks built at
// the commit the experiment starts from. Run with -tags dkexp and LES_DICT_KEY.

import "testing"

var (
	shareSinkKey   dictKey
	shareSinkValue Value
)

func BenchmarkDictSharing(b *testing.B) {
	tup := func(el ...Value) Value { return &TupleValue{Elements: el} }
	smallDict := NewEmptyDict().
		Set(MakeDictKey(StringValue("a")), StringValue("a"), NewIntValue(1)).
		Set(MakeDictKey(StringValue("b")), StringValue("b"), NewIntValue(2))
	smallStruct := &StructInstance{
		Def:    &StructDefValue{Name: "P", FieldOrder: []string{"x", "y"}},
		Fields: map[string]Value{"x": NewIntValue(1), "y": NewIntValue(2)},
	}
	for _, c := range []struct {
		name string
		v    Value
	}{
		{"Int", NewIntValue(123456)},
		{"String", StringValue("hello, world")},
		{"Tuple2", tup(NewIntValue(1), NewIntValue(2))},
		{"Nested3", tup(tup(tup(NewIntValue(1), NewIntValue(2)), NewIntValue(3)), NewIntValue(4))},
		{"SmallDict", smallDict},
		{"SmallStruct", smallStruct},
	} {
		b.Run("Key/"+c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				shareSinkKey, _ = makeKey(c.v)
			}
		})
		b.Run("SetGet/"+c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				k, _ := makeKey(c.v)
				d := NewEmptyDict().set(k, c.v, c.v)
				k, _ = makeKey(c.v)
				shareSinkValue, _ = d.get(k)
			}
		})
	}
	b.Run("DictSetGet1000", func(b *testing.B) {
		keys := make([]Value, 1000)
		for i := range keys {
			keys[i] = NewIntValue(int64(i))
		}
		b.ReportAllocs()
		for b.Loop() {
			d := NewEmptyDict()
			for _, v := range keys {
				k, _ := makeKey(v)
				d = d.set(k, v, v)
			}
			for _, v := range keys {
				k, _ := makeKey(v)
				shareSinkValue, _ = d.get(k)
			}
		}
	})
	b.Run("MakeTuple", func(b *testing.B) {
		one := NewIntValue(1)
		b.ReportAllocs()
		for b.Loop() {
			shareSinkValue = &TupleValue{Elements: []Value{one, one}}
		}
	})
}
