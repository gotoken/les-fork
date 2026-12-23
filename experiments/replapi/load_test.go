package replapi

import (
	"fmt"
	"runtime"
	"testing"
	"time"
)

type sample struct {
	n                                                         int
	heapKB                                                    uint64
	exprTypes, stmtTypes, callTypeArgs, patterns, skip, warns int
	perInput                                                  time.Duration // mean over the preceding window
}

func (s sample) String() string {
	return fmt.Sprintf("n=%-5d heap=%6dKiB ExprTypes=%-6d StmtTypes=%-6d CallTypeArgs=%d PatternTypes=%d SkipFieldScope=%d warnings=%d per-input=%v",
		s.n, s.heapKB, s.exprTypes, s.stmtTypes, s.callTypeArgs, s.patterns, s.skip, s.warns, s.perInput.Round(time.Microsecond))
}

func heapKB() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc / 1024
}

var workloads = []struct {
	name, setup string
	input       func(i int) string
}{
	{"reassign", "x = 0\n", func(i int) string { return "x = x + 1\n" }},
	{"new variables", "", func(i int) string { return fmt.Sprintf("v%d = %d\n", i, i) }},
	{"new functions", "", func(i int) string { return fmt.Sprintf("def f%d(a: Int) -> Int: a + %d\n", i, i) }},
	{"expressions", "", func(i int) string { return fmt.Sprintf("1 + %d\n", i) }},
}

func drive(t *testing.T, s Session, inf *Persistent, setup string, input func(int) string, n int) []sample {
	t.Helper()
	if setup != "" {
		ok(t, s, setup, "")
	}
	base := heapKB()
	var samples []sample
	start, last := time.Now(), 0
	for i := 1; i <= n; i++ {
		if r := s.Eval(input(i)); r.Stage != StageOK {
			t.Fatalf("input %d: %s %v", i, r.Stage, r.Err)
		}
		if i == n/10 || i == n/2 || i == n {
			sm := sample{n: i, perInput: time.Since(start) / time.Duration(i-last)}
			h := heapKB()
			sm.heapKB = h - min(base, h)
			if inf != nil {
				sm.exprTypes, sm.stmtTypes = len(inf.Inf.ExprTypes), len(inf.Inf.StmtTypes)
				sm.callTypeArgs, sm.patterns = len(inf.Inf.CallTypeArgs), len(inf.Inf.PatternTypes)
				sm.skip, sm.warns = len(inf.Inf.SkipFieldScope), len(inf.Inf.Warnings())
			}
			samples = append(samples, sm)
			start, last = time.Now(), i
		}
	}
	return samples
}

// E16: long sessions. REPLAPI_FULL=1 also runs 10,000 inputs.
func TestE16LongSession(t *testing.T) {
	sizes := []int{1000}
	if full {
		sizes = append(sizes, 10000)
	}
	for _, w := range workloads {
		t.Run(w.name, func(t *testing.T) {
			for _, n := range sizes {
				p := NewPersistent(Options{})
				samples := drive(t, p, p, w.setup, w.input, n)
				for _, s := range samples {
					t.Logf("P %v", s)
				}
				last := samples[len(samples)-1]
				// gap: nothing releases the per-node maps of past inputs.
				if last.exprTypes < n {
					t.Errorf("ExprTypes=%d after %d inputs", last.exprTypes, n)
				}
			}
			for _, s := range drive(t, NewReplay(Options{}), nil, w.setup, w.input, 300) {
				t.Logf("R %v", s)
			}
		})
	}
	t.Run("goroutines", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "1\n", "")
		before := settledGoroutines()
		for range 200 {
			ok := p.Eval("1\n").Stage == StageOK
			if !ok {
				t.Fatal("failed")
			}
		}
		if after := settledGoroutines(); after > before {
			t.Errorf("goroutines grew from %d to %d", before, after)
		}
	})
}
