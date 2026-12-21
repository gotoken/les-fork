package inlinefuzz

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

var (
	flagSeed  = flag.Int64("seed", 20261222, "random seed")
	flagN     = flag.Int("n", 50000, "number of pairs")
	flagOut   = flag.String("out", "results", "output directory")
	flagLabel = flag.String("label", "head", "label for result files")
)

// pairBad reports whether the two renderings of prog differ in outcome (with
// fixed noise seeds so that the check is deterministic while shrinking).
func pairBad(prog []*Node, noiseSeed int64) (Outcome, string, string) {
	a := Render(prog, 'A', rand.New(rand.NewSource(noiseSeed)))
	b := Render(prog, 'B', rand.New(rand.NewSource(noiseSeed+1)))
	o, _, _ := Compare(a, b)
	return o, a, b
}

func trivialPair(prog []*Node) bool {
	same := true
	walkBodies(prog, func(b *Body) {
		if effMode(b, b.ModeA) != effMode(b, b.ModeB) {
			same = false
		}
	})
	return same
}

// TestDifferential generates tree pairs whose two renderings differ in how
// bodies are written and checks that the parsed ASTs are identical.
func TestDifferential(t *testing.T) {
	if os.Getenv("INLINEFUZZ") == "" {
		t.Skip("set INLINEFUZZ=1 to run the experiment")
	}
	start := time.Now()
	g := &Gen{R: rand.New(rand.NewSource(*flagSeed))}
	counts := map[Outcome]int{}
	trivial := 0
	groups := map[string]*Failure{}
	groupCount := map[string]int{}
	var depthHist = map[int]int{}
	compared := 0
	for i := 0; compared < *flagN; i++ {
		g.MaxDepth = 4 + g.R.Intn(3)
		if g.R.Intn(20) == 0 {
			g.MaxDepth = 10
		}
		depthHist[g.MaxDepth]++
		prog := g.Program()
		// Mostly "flip one body"; some fully independent mode assignments.
		g.RandomizeModes(prog, g.R.Intn(5) != 0)
		if g.R.Intn(5) == 0 {
			// Whole-tree comparison against all-expanded.
			walkBodies(prog, func(b *Body) { b.ModeB = ModeExpanded })
		}
		if trivialPair(prog) {
			trivial++
			continue
		}
		compared++
		noise := g.R.Int63()
		o, a, b := pairBad(prog, noise)
		counts[o]++
		if o == BothEqual || o == BothRejected {
			continue
		}
		min := Minimize(prog, func(p []*Node) bool {
			if trivialPair(p) {
				return false
			}
			oo, _, _ := pairBad(p, noise)
			return oo == o
		})
		_, ma, mb := pairBad(min, noise)
		sig := o.String() + " " + Signature(min)
		groupCount[sig]++
		if _, ok := groups[sig]; !ok {
			groups[sig] = &Failure{Seed: *flagSeed, Index: i, Outcome: o.String(), SrcA: ma, SrcB: mb, Signature: sig, Minimized: true}
			_ = a
			_ = b
		}
	}
	elapsed := time.Since(start)
	var sigs []string
	for s := range groups {
		sigs = append(sigs, s)
	}
	sort.Strings(sigs)
	var fails []Failure
	for _, s := range sigs {
		f := *groups[s]
		fails = append(fails, f)
	}
	_ = os.MkdirAll(*flagOut, 0o755)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("differential-%s-failures.json", *flagLabel)), MarshalFailures(fails), 0o644)
	summary := fmt.Sprintf("seed=%d non-trivial-pairs=%d (trivial pairs skipped while generating: %d) elapsed=%s\nboth-accepted-equal=%d both-rejected=%d ast-differs=%d one-rejected=%d\ndistinct minimized signatures=%d\n",
		*flagSeed, *flagN, trivial, elapsed.Round(time.Second), counts[BothEqual], counts[BothRejected], counts[AstDiffers], counts[OneRejected], len(sigs))
	for _, s := range sigs {
		summary += fmt.Sprintf("  %5d  %s\n", groupCount[s], s)
	}
	t.Log("\n" + summary)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("differential-%s-summary.txt", *flagLabel)), []byte(summary), 0o644)
}
