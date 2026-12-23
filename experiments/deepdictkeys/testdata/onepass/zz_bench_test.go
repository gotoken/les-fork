package eval

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"les/pkg/ast"
)

var (
	sinkKey  DictKey
	pointDef = &StructDefValue{Name: "Point", FieldOrder: []string{"x", "y"}}
	boxDef   = &StructDefValue{Name: "Box", TypeParams: []ast.TypeParam{{Name: "T"}}, FieldOrder: []string{"v"}, FieldTypes: map[string]string{"v": "T"}}
)

func tupV(el ...Value) Value { return &TupleValue{Elements: el} }
func chainV(d int, leaf Value) Value {
	for i := 0; i < d; i++ {
		leaf = tupV(leaf, NewIntValue(0))
	}
	return leaf
}
func sharedV(n int) Value {
	var v Value = NewIntValue(0)
	for i := 0; i < n; i++ {
		v = tupV(v, v)
	}
	return v
}
func boxV(d int) Value {
	var v Value = NewIntValue(1)
	for i := 0; i < d; i++ {
		v = &StructInstance{Def: boxDef, Fields: map[string]Value{"v": v}}
	}
	return v
}

type bcase struct {
	name  string
	v     Value
	fresh func() Value
}

func benchCases() []bcase {
	d := NewEmptyDict()
	for i, s := range []string{"a", "b"} {
		d = d.Set(DictKey{Type: "String", Key: s}, StringValue(s), NewIntValue(int64(i+1)))
	}
	pt := &StructInstance{Def: pointDef, Fields: map[string]Value{"x": NewIntValue(1), "y": NewIntValue(2)}}
	cs := []bcase{
		{name: "Int", v: NewIntValue(123456)}, {name: "String", v: StringValue("hello, world")},
		{name: "Tuple2", v: tupV(NewIntValue(1), StringValue("a"))}, {name: "Dict", v: d}, {name: "Struct", v: pt},
		{name: "TupleOfStructs", v: tupV(pt, pt)},
		{name: "Tuple1x1MiB", v: tupV(StringValue(strings.Repeat("x", 1<<20)), NewIntValue(0))},
	}
	for _, n := range []int{2, 3, 5, 10, 50, 100, 200, 500, 1000, 2000, 4096} {
		cs = append(cs, bcase{name: fmt.Sprintf("Chain%04d", n), v: chainV(n, NewIntValue(1))})
	}
	cs = append(cs, bcase{name: "Chain1000_64KiB", v: chainV(1000, StringValue(strings.Repeat("x", 65536)))},
		bcase{name: "Shared10", v: sharedV(10)}, bcase{name: "Shared15", v: sharedV(15)},
		bcase{name: "Chain150_Shared15", v: chainV(150, sharedV(15))})
	for _, n := range []int{100, 400} {
		n := n
		g := boxV(n)
		cs = append(cs, bcase{name: fmt.Sprintf("Generic%d_first", n), fresh: func() Value { return boxV(n) }},
			bcase{name: fmt.Sprintf("Generic%d_again", n), v: g})
	}
	return cs
}

func BenchmarkKey(b *testing.B) {
	want := os.Getenv("VARIANTS")
	for _, c := range benchCases() {
		for _, vr := range variants {
			if want != "" && !strings.Contains(","+want+",", ","+vr.name+",") {
				continue
			}
			b.Run(c.name+"/"+vr.name, func(b *testing.B) {
				v := c.v
				if v != nil {
					vr.f(v)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if c.fresh != nil {
						b.StopTimer()
						v = c.fresh()
						b.StartTimer()
					}
					sinkKey, _ = vr.f(v)
				}
				b.ReportMetric(float64(len(sinkKey.Key)), "keylen")
			})
		}
	}
}
