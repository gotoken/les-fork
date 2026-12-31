package eval

import (
	"fmt"
	"testing"
)

func BenchmarkBuiltinMethodCall(b *testing.B) {
	for _, code := range []string{"d[1]", "d.Has(1)", "d.Get(1)", "d.Set(1, 0)", "t.Contains(0)"} {
		for _, n := range []int{10, 1000, 10000} {
			b.Run(fmt.Sprintf("%s/%d", code, n), func(b *testing.B) {
				call := builtinMethodCall(b, code, n)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					call()
				}
			})
		}
	}
}
