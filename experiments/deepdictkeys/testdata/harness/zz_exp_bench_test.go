package eval

import (
	"fmt"
	"strings"
	"testing"

	"les/pkg/ast"
)

var (
	expSinkKey   DictKey
	expSinkDict  *DictValue
	expPointDef  = &StructDefValue{Name: "ExpPoint", FieldOrder: []string{"x", "y"}}
	expGenBoxDef = &StructDefValue{
		Name:       "Box",
		TypeParams: []ast.TypeParam{{Name: "T"}},
		FieldOrder: []string{"v"},
		FieldTypes: map[string]string{"v": "T"},
	}
)

func expTup(el ...Value) Value { return &TupleValue{Elements: el} }

// expChain builds depth levels of (inner, 0) around leaf.
func expChain(depth int, leaf Value) Value {
	v := leaf
	for i := 0; i < depth; i++ {
		v = expTup(v, NewIntValue(0))
	}
	return v
}

// expShared builds t(i+1) = (t(i), t(i)) with t0 = 0; both slots hold the same pointer.
func expShared(levels int) Value {
	var v Value = NewIntValue(0)
	for i := 0; i < levels; i++ {
		v = expTup(v, v)
	}
	return v
}

// expBox builds a chain of generic Box instances whose type arguments are not yet inferred.
func expBox(depth int) Value {
	var v Value = NewIntValue(1)
	for i := 0; i < depth; i++ {
		v = &StructInstance{Def: expGenBoxDef, Fields: map[string]Value{"v": v}}
	}
	return v
}

func expBenchKey(b *testing.B, v Value) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		expSinkKey = MakeDictKey(v)
	}
}

func BenchmarkExpShallow(b *testing.B) {
	k := NewStringValueForExp("a")
	d := NewEmptyDict().
		Set(MakeDictKey(k), k, NewIntValue(1)).
		Set(MakeDictKey(NewStringValueForExp("b")), NewStringValueForExp("b"), NewIntValue(2))
	cases := []struct {
		name string
		v    Value
	}{
		{"Int", NewIntValue(123456)},
		{"String", StringValue("hello, world")},
		{"Tuple2", expTup(NewIntValue(1), StringValue("a"))},
		{"Dict", d},
		{"Struct", &StructInstance{Def: expPointDef, Fields: map[string]Value{"x": NewIntValue(1), "y": NewIntValue(2)}}},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) { expBenchKey(b, c.v) })
	}
}

// NewStringValueForExp boxes a string as a Value.
func NewStringValueForExp(s string) Value { return StringValue(s) }

// One operation is 1000 Set calls into an empty dict followed by 1000 Get calls,
// each including MakeDictKey.
func BenchmarkExpDictSetGet1000(b *testing.B) {
	kinds := []struct {
		name string
		mk   func(i int) Value
	}{
		{"Int", func(i int) Value { return NewIntValue(int64(i)) }},
		{"String", func(i int) Value { return StringValue(fmt.Sprintf("key-%d", i)) }},
		{"Tuple2", func(i int) Value { return expTup(NewIntValue(int64(i)), StringValue("a")) }},
	}
	for _, kind := range kinds {
		b.Run(kind.name, func(b *testing.B) {
			keys := make([]Value, 1000)
			vals := make([]Value, 1000)
			for i := range keys {
				keys[i] = kind.mk(i)
				vals[i] = NewIntValue(int64(i))
			}
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				d := NewEmptyDict()
				for i, k := range keys {
					d = d.Set(MakeDictKey(k), k, vals[i])
				}
				for _, k := range keys {
					if _, ok := d.Get(MakeDictKey(k)); !ok {
						b.Fatal("missing key")
					}
				}
				expSinkDict = d
			}
		})
	}
}

func BenchmarkExpDepth(b *testing.B) {
	for _, depth := range []int{10, 50, 100, 200, 500, 1000, 4096} {
		b.Run(fmt.Sprintf("d%04d", depth), func(b *testing.B) {
			expBenchKey(b, expChain(depth, NewIntValue(1)))
		})
	}
}

func BenchmarkExpShared(b *testing.B) {
	for _, n := range []int{5, 10, 15} {
		b.Run(fmt.Sprintf("s%02d", n), func(b *testing.B) { expBenchKey(b, expShared(n)) })
	}
	b.Run("chain150_s15", func(b *testing.B) { expBenchKey(b, expChain(150, expShared(15))) })
}

func BenchmarkExpBigLeaf(b *testing.B) {
	expBenchKey(b, expChain(1000, StringValue(strings.Repeat("x", 100*1024))))
}

// "first": a fresh instance chain per iteration, so type arguments are inferred
// inside the measured call. "again": one chain whose type arguments are cached.
func BenchmarkExpGeneric(b *testing.B) {
	for _, depth := range []int{100, 400} {
		b.Run(fmt.Sprintf("first%03d", depth), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				v := expBox(depth)
				b.StartTimer()
				expSinkKey = MakeDictKey(v)
			}
		})
		b.Run(fmt.Sprintf("again%03d", depth), func(b *testing.B) {
			v := expBox(depth)
			expSinkKey = MakeDictKey(v)
			expBenchKey(b, v)
		})
	}
}
