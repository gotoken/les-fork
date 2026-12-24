package session

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"les/pkg/parser"
)

func heapAlloc() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// retained returns the heap that n inputs keep in one session.
func retained(t *testing.T, n int, parse func(name, src string) *parser.File, src func(i int) string) int64 {
	t.Helper()
	s := New(Config{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &strings.Builder{}})
	run := func(i int, src string) {
		if o := s.Eval(parse(fmt.Sprintf("<repl:%d>", i), src)); o.Stage != OK {
			t.Fatal(o.Err)
		}
	}
	run(0, "n = 1\nn\n")
	base := heapAlloc()
	for i := 1; i <= n; i++ {
		run(i, src(i))
	}
	run(n+1, "0\n") // the last input is held until the next one
	got := heapAlloc() - base
	runtime.KeepAlive(s)
	return got
}

// The text of an input stays only while something of the input can still be
// evaluated.
func TestSourceIsReleased(t *testing.T) {
	const inputs, comment = 100, 100_000
	long := "# " + strings.Repeat("x", comment) + "\n"
	for _, c := range []struct {
		name string
		src  func(i int) string
		kept bool
	}{
		{"evaluated", func(i int) string { return long + fmt.Sprintf("v%d = 1 + n\nv%d\n", i, i) }, false},
		{"pending", func(i int) string { return long + fmt.Sprintf("v%d = 1 + n\n", i) }, true},
	} {
		plain := retained(t, inputs, parser.ParseFile, c.src)
		ranged := retained(t, inputs, parser.ParseFileRanges, c.src)
		t.Logf("%s: without ranges %d KB, with ranges %d KB of %d KB of text", c.name, plain/1000, ranged/1000, inputs*comment/1000)
		if kept := ranged-plain > inputs*comment/2; kept != c.kept {
			t.Errorf("%s: text kept: %v", c.name, kept)
		}
	}
}

// Set LES_SESSION_MEMORY=1 to see what one input keeps.
func TestSessionMemoryPerInput(t *testing.T) {
	if os.Getenv("LES_SESSION_MEMORY") == "" {
		t.Skip("set LES_SESSION_MEMORY=1")
	}
	def := func(i int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "def f%d(a: Int, b: Int) -> Int:\n", i)
		for j := range 18 {
			fmt.Fprintf(&b, "    value_%s = a * %d + b * %d - a\n", strconv.Itoa(j), j, j)
		}
		b.WriteString("    return value_0 + value_17\n")
		return b.String()
	}
	for _, c := range []struct {
		name string
		n    int
		src  func(i int) string
	}{
		{"short lazy binding", 2000, func(i int) string { return fmt.Sprintf("v%d = 1 + n\n", i) }},
		{"def of 20 lines", 500, def},
	} {
		for range 3 {
			plain := retained(t, c.n, parser.ParseFile, c.src)
			ranged := retained(t, c.n, parser.ParseFileRanges, c.src)
			t.Logf("%-20s %4d inputs of %d bytes: %.2f KB/input without ranges, %.2f with (%+.2f)", c.name, c.n, len(c.src(1)), float64(plain)/float64(c.n)/1000, float64(ranged)/float64(c.n)/1000, float64(ranged-plain)/float64(c.n)/1000)
		}
	}
}
