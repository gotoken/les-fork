package eval

import (
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// TestExpExtreme runs one oversized input selected by EXP_EXTREME=kind and EXP_N.
// It is meant to run alone in a process with memory and time limits.
func TestExpExtreme(t *testing.T) {
	kind := os.Getenv("EXP_EXTREME")
	if kind == "" {
		t.Skip("EXP_EXTREME not set")
	}
	n, err := strconv.Atoi(os.Getenv("EXP_N"))
	if err != nil {
		t.Fatal(err)
	}
	var v Value
	switch kind {
	case "shared":
		v = expShared(n)
	case "generic":
		v = expBox(n)
	case "chain":
		v = expChain(n, NewIntValue(1))
	default:
		t.Fatalf("unknown kind %q", kind)
	}
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	start := time.Now()
	var k DictKey
	var panicked any
	func() {
		defer func() { panicked = recover() }()
		k = MakeDictKey(v)
	}()
	el := time.Since(start)
	runtime.ReadMemStats(&m1)
	t.Logf("kind=%s n=%d elapsed=%v alloc_bytes=%d allocs=%d sys_bytes=%d keylen=%d panic=%v",
		kind, n, el, m1.TotalAlloc-m0.TotalAlloc, m1.Mallocs-m0.Mallocs, m1.Sys, len(k.Key), panicked)
}

// TestExpMinimalCollision reports the smallest chain depth at which two chains
// differing only in the innermost leaf get the same key, for each container kind.
func TestExpMinimalCollision(t *testing.T) {
	wraps := []struct {
		name string
		f    func(Value) Value
	}{
		{"tuple1", func(v Value) Value { return expTup(v) }},
		{"dict", func(v Value) Value {
			k := NewIntValue(0)
			return NewEmptyDict().Set(MakeDictKey(k), k, v)
		}},
		{"struct", func(v Value) Value {
			return &StructInstance{Def: &expDefs[1], Fields: map[string]Value{"v": v}}
		}},
	}
	for _, w := range wraps {
		a, b := Value(NewIntValue(1)), Value(NewIntValue(2))
		found := 0
		for depth := 1; depth <= 300 && found == 0; depth++ {
			a, b = w.f(a), w.f(b)
			if MakeDictKey(a) == MakeDictKey(b) {
				found = depth
			}
		}
		t.Logf("RESULT minimal %s firstCollidingDepth=%d (0 = none up to 300)", w.name, found)
	}
}
