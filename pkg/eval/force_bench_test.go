package eval

import (
	"io"
	"runtime"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func benchChecked(b *testing.B, src string) {
	prog := parser.NewParser(lexer.NewLexer(src)).ParseProgram()
	for b.Loop() {
		inf := types.NewInferencer()
		inf.EnableTypeEvidence()
		if err := inf.InferProgram(prog); err != nil {
			b.Fatal(err)
		}
		ev := NewEvaluator()
		ev.SetOutput(io.Discard)
		if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
			b.Fatal(err)
		}
	}
}

// Function calls with lazy arguments that are each forced once.
func BenchmarkForceCalls(b *testing.B) {
	benchChecked(b, "def fib(n: Int): Int:\n    if n < 2:\n        return n\n    return fib(n - 1) + fib(n - 2)\nprint(fib(18))\n")
}

// A loop that creates lazy tuple elements and forces them.
func BenchmarkForceLoop(b *testing.B) {
	benchChecked(b, "i = 0\ns = 0\nfor i < 20000:\n    t = (i + 1, i * 2)\n    s = s + t[0] + t[1]\n    i = i + 1\nprint(s)\n")
}

// Forcing alone: fresh thunks whose evaluation does almost nothing.
func BenchmarkForceBare(b *testing.B) {
	value := Value(BoolValue(true))
	produce := func() (Value, error) { return value, nil }
	th := &Thunk{}
	for b.Loop() {
		*th = Thunk{Producer: produce}
		Force(th)
	}
}

// Stack used by a chain of thunks forcing each other.
func TestForceChainStack(t *testing.T) {
	const depth = 200000
	var chain Value = BoolValue(true)
	var peak uint64
	bottom := &Thunk{Producer: func() (Value, error) {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		peak = m.StackInuse
		return chain, nil
	}}
	var th Value = bottom
	for range depth {
		inner := th
		th = &Thunk{Producer: func() (Value, error) { return Force(inner), nil }}
	}
	done := make(chan struct{})
	go func() { defer close(done); Force(th) }()
	<-done
	t.Logf("stack in use at depth %d: %.1f MB", depth, float64(peak)/1e6)
}
