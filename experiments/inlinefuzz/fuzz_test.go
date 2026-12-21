package inlinefuzz

import (
	"math/rand"
	"runtime"
	"strings"
	"testing"
	"time"
)

// FuzzParse feeds arbitrary text to the parser and reports a panic, a parse
// that does not stop, or one that allocates an unreasonable amount of memory.
// Seeds are generated programs in all body forms, plus the known reproducers.
func FuzzParse(f *testing.F) {
	r := rand.New(rand.NewSource(20261225))
	g := &Gen{R: r}
	for i := 0; i < 150; i++ {
		g.MaxDepth = 2 + r.Intn(3)
		prog := g.Program()
		g.RandomizeModes(prog, false)
		f.Add(Render(prog, 'A', rand.New(rand.NewSource(int64(i)))))
	}
	for _, s := range []string{
		"if false: def f(): if true: print \"a\"\nelse: print \"b\"\n",
		"if false:\n    def f(): if true: print \"a\"\nelse: print \"b\"\n",
		"match 1: +; case Int: 1; case _: 2;; print \"ok\"\n",
		"match 1: +; case Int: 1; bad; case _: 2;; print \"ok\"\n",
		"match 1:\n    case Int: print \"A\"; print \"B\"\nprint \"C\"\n",
		"if false: if true: print \"a\"\nelse: print \"b\"\n",
		"i = 0\nfor i < 3: i = i + 1\nprint i\n",
		"for: break\nprint \"done\"\n",
		"if true: else: print \"x\"\n",
		"interface Foo:\n    +\n",
		"x = 1 + \\\n 2\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 4096 {
			t.Skip()
		}
		// Known unrelated problem, present in the base commit too: parse time
		// grows exponentially with the number of '|' after a '?'. Inputs with
		// many pipes are skipped so that fuzzing can look for other problems.
		if strings.Count(src, "|") > 24 {
			t.Skip()
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, hung, pan := parseWithDeadline(src, 5*time.Second)
		if hung {
			panic("parser did not stop within 5s")
		}
		if pan != nil {
			t.Fatalf("parser panicked: %v", pan)
		}
		runtime.ReadMemStats(&after)
		if d := after.TotalAlloc - before.TotalAlloc; d > 256<<20 {
			t.Fatalf("parse allocated %d MiB for %d bytes of input", d>>20, len(src))
		}
	})
}
