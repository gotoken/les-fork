package inlinefuzz

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"les/pkg/ast"
)

var (
	flagRecN     = flag.Int("recn", 10000, "number of recovery cases")
	flagRecStart = flag.Int("recstart", 0, "first recovery case index (to resume after a hang)")
	flagRecModes = flag.String("recmodes", "mixed", "body forms for recovery inputs: mixed or expanded")
)

var garbage = []string{")", "]", "}", "else", "case Int:", "bad", ";", ":", "+;", "-;", "$", `"`, "if", "for", "def", "match x:", "=", ",", "do", "->"}

// parseWithDeadline parses src in a goroutine; it reports a hang or a panic.
func parseWithDeadline(src string, d time.Duration) (res ParseResult, hung bool, panicked interface{}) {
	type out struct {
		r ParseResult
		p interface{}
	}
	ch := make(chan out, 1)
	go func() {
		var o out
		defer func() {
			if r := recover(); r != nil {
				o.p = r
			}
			ch <- o
		}()
		o.r = Parse(src)
	}()
	select {
	case o := <-ch:
		return o.r, false, o.p
	case <-time.After(d):
		return ParseResult{}, true, nil
	}
}

func sentinelKept(res ParseResult) bool {
	if res.Prog == nil || len(res.Prog.Body) == 0 {
		return false
	}
	last := res.Prog.Body[len(res.Prog.Body)-1]
	return strings.Contains(Dump(last), `"END"`)
}

func insertGarbage(r *rand.Rand, src string) (string, int, string) {
	lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
	// Never touch the sentinel line (the last one).
	li := r.Intn(len(lines) - 1)
	line := lines[li]
	// Candidate columns: token boundaries (spaces) and the end of the line.
	var cols []int
	for i, ch := range line {
		if ch == ' ' && strings.TrimSpace(line[:i]) != "" {
			cols = append(cols, i)
		}
	}
	cols = append(cols, len(strings.TrimRight(strings.SplitN(line, " #", 2)[0], " ")))
	c := cols[r.Intn(len(cols))]
	g := garbage[r.Intn(len(garbage))]
	lines[li] = line[:c] + " " + g + line[c:]
	return strings.Join(lines, "\n") + "\n", li, g
}

// TestRecoveryRandomInsertion inserts a stray token into a valid program and
// checks that the parser stops, does not panic, and keeps the final statement.
func TestRecoveryRandomInsertion(t *testing.T) {
	if os.Getenv("INLINEFUZZ") == "" {
		t.Skip("set INLINEFUZZ=1")
	}
	start := time.Now()
	g := &Gen{R: rand.New(rand.NewSource(*flagSeed + 1))}
	var total, withErr, noErr, lost, panics, hangs int
	hist := map[string]int{}
	byGarbage := map[string][2]int{} // [cases, sentinel lost]
	var lostSamples []Failure
	var caseLog strings.Builder
	var srcLog []Failure
	for i := 0; i < *flagRecN+*flagRecStart; i++ {
		g.MaxDepth = 3 + g.R.Intn(3)
		prog := g.Program()
		g.RandomizeModes(prog, false)
		if *flagRecModes == "expanded" {
			walkBodies(prog, func(b *Body) { b.ModeA = ModeExpanded })
		}
		src := Render(prog, 'A', rand.New(rand.NewSource(g.R.Int63())))
		mut, _, gb := insertGarbage(g.R, src)
		if i < *flagRecStart {
			continue
		}
		total++
		res, hung, pan := parseWithDeadline(mut, 3*time.Second)
		if hung {
			hangs++
			_ = os.MkdirAll(*flagOut, 0o755)
			name := filepath.Join(*flagOut, fmt.Sprintf("recovery-HANG-%s-%d.les", *flagLabel, i))
			_ = os.WriteFile(name, []byte(mut), 0o644)
			t.Fatalf("parser did not terminate on case %d (saved %s); resume with -recstart=%d", i, name, i+1)
		}
		if pan != nil {
			panics++
			_ = os.MkdirAll(*flagOut, 0o755)
			_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("recovery-PANIC-%s-%d.les", *flagLabel, i)), []byte(mut), 0o644)
			continue
		}
		n := len(res.Errors)
		fmt.Fprintf(&caseLog, "%d,%d,%v\n", i, n, sentinelKept(res))
		srcLog = append(srcLog, Failure{Index: i, SrcA: mut, Signature: gb})
		stat := byGarbage[gb]
		stat[0]++
		if n == 0 {
			noErr++
			byGarbage[gb] = stat
			continue
		}
		withErr++
		switch {
		case n == 1:
			hist["1"]++
		case n <= 3:
			hist["2-3"]++
		case n <= 10:
			hist["4-10"]++
		default:
			hist[">10"]++
		}
		if !sentinelKept(res) {
			lost++
			stat[1]++
			if len(lostSamples) < 40 {
				lostSamples = append(lostSamples, Failure{Seed: *flagSeed + 1, Index: i, Outcome: "sentinel-lost", SrcA: mut, Signature: gb})
			}
		}
		byGarbage[gb] = stat
	}
	var gs []string
	for k := range byGarbage {
		gs = append(gs, k)
	}
	sort.Strings(gs)
	sum := fmt.Sprintf("seed=%d recovery-cases=%d elapsed=%s\nwith-diagnostics=%d without-diagnostics=%d panics=%d hangs=%d final-statement-lost-after-error=%d\ndiagnostic-count histogram: %v\n",
		*flagSeed+1, total, time.Since(start).Round(time.Second), withErr, noErr, panics, hangs, lost, hist)
	for _, k := range gs {
		sum += fmt.Sprintf("  inserted %-10q cases=%-5d final-lost=%d\n", k, byGarbage[k][0], byGarbage[k][1])
	}
	t.Log("\n" + sum)
	_ = os.MkdirAll(*flagOut, 0o755)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("recovery-random-%s-summary.txt", *flagLabel)), []byte(sum), 0o644)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("recovery-random-%s-lost.json", *flagLabel)), MarshalFailures(lostSamples), 0o644)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("recovery-random-%s-cases.csv", *flagLabel)), []byte("index,diagnostics,final-kept\n"+caseLog.String()), 0o644)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("recovery-random-%s-inputs.json", *flagLabel)), MarshalFailures(srcLog), 0o644)
}

// TestRecoveryCaseSiblings inserts stray text after a same-line case body and
// checks: one diagnostic, every well-formed case kept, final statement kept.
func TestRecoveryCaseSiblings(t *testing.T) {
	if os.Getenv("INLINEFUZZ") == "" {
		t.Skip("set INLINEFUZZ=1")
	}
	r := rand.New(rand.NewSource(*flagSeed + 2))
	extras := []struct{ name, text string }{
		{"semi-bad", "; bad"}, {"semi-paren", "; )"}, {"semi-print", `; print "x"`}, {"semi-bad-semi", "; bad;"},
		{"semi-case-kw-only", "; case"}, {"semi-else", "; else"}, {"semi-colon", "; :"},
	}
	layouts := []string{"lines", "oneline"}
	type tally struct{ cases, wrongDiag, casesLost, finalLost int }
	byKey := map[string]*tally{}
	var failures []Failure
	n, excluded := 0, 0
	for len(byKey) == 0 || n < *flagRecN {
		n++
		k := 2 + r.Intn(3)
		bad := r.Intn(k)
		ex := extras[r.Intn(len(extras))]
		lay := layouts[r.Intn(len(layouts))]
		var sb strings.Builder
		pats := []string{"Int", "String", "Float", "Nil", "_"}
		if lay == "lines" {
			sb.WriteString("match 1:\n")
			for i := 0; i < k; i++ {
				body := fmt.Sprintf("print \"c%d\"", i)
				if i == bad {
					body += " " + ex.text
				}
				sb.WriteString("    case " + pats[i] + ": " + body + "\n")
			}
		} else {
			sb.WriteString("match 1: +; ")
			for i := 0; i < k; i++ {
				body := fmt.Sprintf("print \"c%d\"", i)
				if i == bad {
					body += " " + ex.text
				}
				sb.WriteString("case " + pats[i] + ": " + body + "; ")
			}
			sb.WriteString(";;")
			sb.WriteString(" print \"END\"\n")
		}
		if lay == "lines" {
			sb.WriteString("print \"END\"\n")
		}
		src := sb.String()
		key := lay + "/" + ex.name
		if lay == "oneline" && ex.name == "semi-bad-semi" {
			// The text ends in ";;", which resets indentation: a generator
			// artifact, not a recovery case. Counted but not judged.
			excluded++
			continue
		}
		res, hung, pan := parseWithDeadline(src, 3*time.Second)
		tl := byKey[key]
		if tl == nil {
			tl = &tally{}
			byKey[key] = tl
		}
		tl.cases++
		if hung || pan != nil {
			tl.wrongDiag++
			failures = append(failures, Failure{Outcome: "hang-or-panic", SrcA: src, Signature: key})
			continue
		}
		cases := -1
		for _, s := range res.Prog.Body {
			if es, ok := s.(*ast.ExprStmt); ok {
				if m, ok := es.Value.(*ast.MatchExpr); ok {
					cases = len(m.Cases)
				}
			}
		}
		bad1 := false
		if len(res.Errors) != 1 {
			tl.wrongDiag++
			bad1 = true
		}
		if cases != k {
			tl.casesLost++
			bad1 = true
		}
		if !sentinelKept(res) {
			tl.finalLost++
			bad1 = true
		}
		if bad1 && len(failures) < 60 {
			failures = append(failures, Failure{Outcome: fmt.Sprintf("diags=%d cases=%d/%d final=%v", len(res.Errors), cases, k, sentinelKept(res)), SrcA: src, Signature: key})
		}
	}
	var keys []string
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	sum := fmt.Sprintf("seed=%d case-sibling-cases=%d (excluded as generator artifact: %d)\n", *flagSeed+2, n, excluded)
	for _, k := range keys {
		tl := byKey[k]
		sum += fmt.Sprintf("  %-26s cases=%-4d diag-count!=1: %-4d case-lost: %-4d final-lost: %d\n", k, tl.cases, tl.wrongDiag, tl.casesLost, tl.finalLost)
	}
	t.Log("\n" + sum)
	_ = os.MkdirAll(*flagOut, 0o755)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("recovery-case-siblings-%s-summary.txt", *flagLabel)), []byte(sum), 0o644)
	_ = os.WriteFile(filepath.Join(*flagOut, fmt.Sprintf("recovery-case-siblings-%s-failures.json", *flagLabel)), MarshalFailures(failures), 0o644)
}
