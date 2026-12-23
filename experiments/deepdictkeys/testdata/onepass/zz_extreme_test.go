package eval

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestExtreme runs one oversized input (KIND, N, LEAF bytes) in its own process.
func TestExtreme(t *testing.T) {
	kind := os.Getenv("KIND")
	if kind == "" {
		t.Skip("KIND not set")
	}
	n, _ := strconv.Atoi(os.Getenv("N"))
	lb, _ := strconv.Atoi(os.Getenv("LEAF"))
	var leaf Value = NewIntValue(1)
	if lb > 0 {
		leaf = StringValue(strings.Repeat("x", lb))
	}
	var v Value
	switch kind {
	case "chain":
		v = chainV(n, leaf)
	case "shared":
		v = sharedV(n)
	case "generic":
		v = boxV(n)
	case "struct":
		v = leaf
		for i := 0; i < n; i++ {
			v = &StructInstance{Def: pointDef, Fields: map[string]Value{"x": v, "y": NewIntValue(0)}}
		}
	}
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	res := ""
	start := time.Now()
	func() {
		defer func() {
			if r := recover(); r != nil {
				res = fmt.Sprintf("panic: %v", r)
			}
		}()
		sinkKey = MakeDictKey(v)
	}()
	el := time.Since(start)
	runtime.ReadMemStats(&m1)
	hwm := ""
	b, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "VmHWM") {
			hwm = strings.TrimSpace(l[6:])
		}
	}
	fmt.Printf("%s n=%d leaf=%d time=%v alloc=%.1fMB rss_peak=%s stack=%.1fMB keylen=%d %s\n", kind, n, lb, el.Round(10*time.Microsecond), float64(m1.TotalAlloc-m0.TotalAlloc)/1e6, hwm, float64(int64(m1.StackSys)-int64(m0.StackSys))/1e6, len(sinkKey.Key), res)
	runtime.KeepAlive(v)
}
