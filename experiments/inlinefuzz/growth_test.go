package inlinefuzz

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestGrowth measures parse time and allocation against input length for
// repeated-operator inputs found by the fuzzer.
func TestGrowth(t *testing.T) {
	if os.Getenv("INLINEFUZZ") == "" {
		t.Skip()
	}
	shapes := map[string]func(n int) string{
		"0?|^n":          func(n int) string { return "0?" + strings.Repeat("|", n) },
		"x ?[^n":         func(n int) string { return "x" + strings.Repeat("?[", n) },
		"(^n":            func(n int) string { return strings.Repeat("(", n) },
		"[^n":            func(n int) string { return strings.Repeat("[", n) },
		"a ? ^n":         func(n int) string { return "a" + strings.Repeat(" ?", n) },
	}
	for name, f := range shapes {
		var line []string
		for _, n := range []int{8, 12, 16, 20, 24, 28, 32, 36} {
			st := time.Now()
			_, hung, _ := parseWithDeadline(f(n), 20*time.Second)
			d := time.Since(st)
			if hung {
				line = append(line, fmt.Sprintf("n=%d HUNG(>20s)", n))
				break
			}
			line = append(line, fmt.Sprintf("n=%d %s", n, d.Round(time.Microsecond)))
		}
		fmt.Printf("%-8s %s\n", name, strings.Join(line, "  "))
	}
}
