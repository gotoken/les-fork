package replapi

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Programs that depend on input, time, randomness, the terminal or the
// environment are not compared.
var excluded = regexp.MustCompile(`\b(gets|Stdin|Args|term|time|rand|signal|os|fs)\b`)

type splitRun struct {
	Out, Kind, Err string
	Code, Chunks   int
}

// splitHelper runs a file in a P session, one top-level statement per input or
// whole, and prints a splitRun. It runs in its own process so that a program
// that does not stop can be killed.
func splitHelper(path, baseDir string, whole bool) int {
	src, err := os.ReadFile(path)
	if err != nil {
		return 2
	}
	chunks := []string{string(src)}
	if !whole {
		chunks = Split(string(src))
	}
	p := NewPersistent(Options{BaseDir: baseDir})
	run := splitRun{Kind: StageOK, Chunks: len(chunks)}
	for _, c := range chunks {
		r := p.Eval(c)
		run.Out += r.Output
		if r.Stage == StageOK {
			continue
		}
		run.Kind, run.Err = r.Stage, r.Err.Error()
		if exit, isExit := exitError(r.Err); isExit {
			run.Code = exit
			if exit == 0 {
				run.Kind = StageOK // the CLI ends the same way as success
			}
		}
		break
	}
	if err := json.NewEncoder(os.Stdout).Encode(run); err != nil {
		return 2
	}
	return 0
}

func runSplit(t *testing.T, path, baseDir string, whole bool) splitRun {
	t.Helper()
	mode := "split"
	if whole {
		mode = "whole"
	}
	out, err := helperCommand(t, mode, "REPLAPI_PATH="+path, "REPLAPI_BASE="+baseDir)
	if err != nil {
		return splitRun{Kind: "helper failed", Err: err.Error()}
	}
	var r splitRun
	if err := json.Unmarshal(out, &r); err != nil {
		return splitRun{Kind: "helper failed", Err: err.Error()}
	}
	return r
}

// minimize drops statements while the difference keeps the same shape.
func minimize(src string, same func(string) bool) string {
	chunks := Split(src)
	for i := len(chunks) - 1; i >= 0; i-- {
		candidate := strings.Join(append(append([]string{}, chunks[:i]...), chunks[i+1:]...), "")
		if parses(candidate) && same(candidate) {
			chunks = append(chunks[:i], chunks[i+1:]...)
		}
	}
	return strings.Join(chunks, "")
}

// E15: statement by statement in P against the whole program in the CLI.
func TestE15SplitDifferential(t *testing.T) {
	programs, _ := exampleAndDocPrograms(t)
	docCount := len(programs)
	programs = append(programs, testSourcePrograms(t)...)
	t.Logf("programs: %d from examples and documents, %d from test sources", docCount, len(programs)-docCount)

	counts := map[string]int{}
	cause := map[string][]string{}
	compare := func(src, path string) (b cliResult, p splitRun, base string) {
		base = t.TempDir()
		if path != "" {
			base = dirOf(path)
		} else {
			path = writeFile(t, base, "main.les", src)
		}
		return cli(t, path), runSplit(t, path, base, false), base
	}
	differs := func(b cliResult, p splitRun) bool { return b.stdout != p.Out || b.kind != p.Kind }

	for _, prog := range programs {
		if excluded.MatchString(prog.src) {
			counts["excluded"]++
			continue
		}
		b, p, base := compare(prog.src, prog.path)
		if b.kind == "timeout" {
			counts["batch timeout"]++
			continue
		}
		counts["compared"]++
		counts["batch "+b.kind]++
		if b.stdout != "" {
			counts["compared with output"]++
		}
		if len(Split(prog.src)) > 1 {
			counts["split into 2 or more"]++
		}
		if !differs(b, p) {
			counts["same"]++
			if b.stdout != "" {
				counts["same with output"]++
			}
			continue
		}
		path := prog.path
		if path == "" {
			path = writeFile(t, base, "main.les", prog.src)
		}
		whole := runSplit(t, path, base, true)
		var c string
		switch {
		case b.kind == StageType:
			c = "batch rejects the whole program; split runs the leading statements"
		case whole.Out == b.stdout && whole.Kind == b.kind:
			c = "splitting"
		case whole.Out == p.Out && whole.Kind == p.Kind:
			c = "unchecked evaluation (same when unsplit)"
		default:
			c = "both"
		}
		cause[c] = append(cause[c], fmt.Sprintf("%s: batch %s %q / split %s %q (%s)", prog.name, b.kind, clip(b.stdout), p.Kind, clip(p.Out), clip(p.Err)))
	}

	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("%-24s %d", k, counts[k])
	}
	for c, list := range cause {
		t.Logf("difference: %s: %d", c, len(list))
		for i, s := range list {
			if i < 8 || full {
				t.Logf("  %s", s)
			}
		}
	}
	differences := map[string]int{}
	for c, list := range cause {
		differences[c] = len(list)
	}
	equal(t, "differences", differences, map[string]int{
		"splitting": 2,
		"unchecked evaluation (same when unsplit)":                           1,
		"batch rejects the whole program; split runs the leading statements": 3,
	})
	equal(t, "helper failures", strings.Contains(fmt.Sprint(cause), "helper failed"), false)
	if counts["compared with output"] < 100 {
		t.Errorf("only %d compared programs print anything", counts["compared with output"])
	}

	// Minimized representatives of each kind of difference.
	for _, c := range []struct{ name, src, batchOut, batchKind, splitOut, splitKind string }{
		{"gap_unchecked_identity", "def f():\n    struct L:\n        x: Int\n    L(x: 1)\nstruct L:\n    x: Int\nprint f() is L, \"\\n\"\n",
			"false\n", StageOK, "true\n", StageOK},
		{"gap_type_error_after_output", "print \"a\\n\"\nx: Int = \"s\"\n",
			"", StageType, "a\n", StageType},
		// Not a difference: a call to a function declared later is accepted.
		{"forward_reference", "def f() -> Int: g(1)\ndef g(n: Int) -> Int: n\nprint f(), \"\\n\"\n",
			"1\n", StageOK, "1\n", StageOK},
		// Line numbers restart in every input.
		{"gap_scriptLine", "a = scriptLine\nb = scriptLine\nprint a, \" \", b, \"\\n\"\n",
			"1 2\n", StageOK, "1 1\n", StageOK},
		// Each input ends by flushing every writer, so a write error appears
		// before the program gets to handle it.
		{"gap_flush_at_input_end", "import bufio\nstruct W:\n    def Write(self, b: Bytes) -> Int | Error:\n        Error(\"boom\")\n    def Flush(self) -> () | Error:\n        ()\nbw = bufio::Writer(W())\nbw.WriteString(\"x\")!\nprint bw.Flush()! is Error, \"\\n\"\n",
			"true\n", StageOK, "", StageRuntime},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, p, _ := compare(c.src, "")
			t.Logf("batch %s %q %q; split %s %q %q", b.kind, b.stdout, strings.TrimSpace(b.stderr), p.Kind, p.Out, p.Err)
			equal(t, "batch", []string{b.stdout, b.kind}, []string{c.batchOut, c.batchKind})
			equal(t, "split", []string{p.Out, p.Kind}, []string{c.splitOut, c.splitKind})
		})
	}
	// Minimize the first example of every cause.
	for c, list := range cause {
		name, _, _ := strings.Cut(list[0], ": batch ")
		for _, prog := range programs {
			if prog.name != name || prog.path != "" {
				continue
			}
			b, p, _ := compare(prog.src, "")
			if !differs(b, p) {
				break
			}
			small := minimize(prog.src, func(src string) bool {
				b2, p2, _ := compare(src, "")
				return differs(b2, p2) && b2.kind == b.kind && p2.Kind == p.Kind &&
					(b2.stdout == p2.Out) == (b.stdout == p.Out) && (b2.stdout != "") == (b.stdout != "")
			})
			t.Logf("minimized (%s):\n%s", c, small)
		}
	}
}

func clip(s string) string {
	if len(s) > 100 {
		return s[:100] + "..."
	}
	return s
}
