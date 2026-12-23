package eval

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"les/pkg/types"
)

// Set LES_SESSION_PERF=<number of inputs> to measure long sessions.
func TestSessionLong(t *testing.T) {
	total, _ := strconv.Atoi(os.Getenv("LES_SESSION_PERF"))
	if total == 0 {
		t.Skip("set LES_SESSION_PERF")
	}
	for _, kind := range []struct {
		name, first string
		input       func(i int) string
	}{
		{"expression", "x = 0\n", func(i int) string { return "x + 1\n" }},
		{"reassign", "x = 0\n", func(i int) string { return "x = x + 1\n" }},
		{"new literal", "x = 0\n", func(i int) string { return fmt.Sprintf("v%d = 1\n", i) }},
		{"new lazy", "x = 0\n", func(i int) string { return fmt.Sprintf("v%d = x + %d\n", i, i) }},
		{"new def", "x = 0\n", func(i int) string { return fmt.Sprintf("def f%d(): Int:\n    return x\n", i) }},
	} {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		base := m.HeapAlloc
		s := newTestSession(t, t.TempDir())
		s.want(kind.first, "")
		start, mark, done := time.Now(), time.Now(), 0
		for i := 1; i <= total; i++ {
			if _, err := s.eval(kind.input(i)); err != nil {
				t.Fatal(err)
			}
			if i == 100 || i == 1000 || i == 3000 || i == total {
				since := time.Since(mark)
				runtime.GC()
				runtime.ReadMemStats(&m)
				heap := int64(m.HeapAlloc) - int64(base)
				t.Logf("%-12s n=%-6d heap %7.1f MB  last %d inputs %8.1f us/input", kind.name, i, float64(heap)/1e6, i-done, float64(since.Microseconds())/float64(i-done))
				done, mark = i, time.Now()
				if heap > 2.5e9 || time.Since(start) > 150*time.Second {
					t.Logf("%-12s stopped at n=%d", kind.name, i)
					break
				}
			}
		}
		runtime.KeepAlive(s)
	}
}

// BenchmarkSessionNext is the cost of deriving an inferencer as bindings grow.
func BenchmarkSessionNext(b *testing.B) {
	for _, n := range []int{0, 100, 1000, 10000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			src := "x = 0\n"
			for i := range n {
				src += fmt.Sprintf("v%d = 1\n", i)
			}
			inf := types.NewInferencer()
			inf.EnableTypeEvidence()
			inf.EnableStatementSnapshots()
			if err := inf.InferProgram(parseSession(b, src, "p")); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if inf.Next() == nil {
					b.Fatal("nil")
				}
			}
		})
	}
}
