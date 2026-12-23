package eval

import (
	"bytes"
	"errors"
	"fmt"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// Set LES_SESSION_DIFF=1 to compare split sessions with whole-program checked
// evaluation over the examples and the source strings of the existing tests.

type corpusCase struct{ name, dir, src string }

func sessionCorpus(t *testing.T) []corpusCase {
	var cases []corpusCase
	seen := map[string]bool{}
	add := func(name, dir, src string) {
		if !seen[src] {
			seen[src] = true
			cases = append(cases, corpusCase{name, dir, src})
		}
	}
	examples, _ := filepath.Glob("../../examples/*.les")
	yaml, _ := filepath.Glob("../../examples/yaml/*.les")
	for _, f := range append(examples, yaml...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		add(f, filepath.Dir(f), string(b))
	}
	files, _ := filepath.Glob("../*/*_test.go")
	empty := t.TempDir()
	for _, f := range files {
		// Leave out the tests added with sessions.
		if strings.Contains(f, "session") || strings.HasSuffix(f, "file_test.go") || strings.HasSuffix(f, "instcache_test.go") || strings.HasSuffix(f, "force_bench_test.go") {
			continue
		}
		fset := token.NewFileSet()
		tree, err := goparser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		goast.Inspect(tree, func(n goast.Node) bool {
			if lit, ok := n.(*goast.BasicLit); ok && lit.Kind == token.STRING {
				s, err := strconv.Unquote(lit.Value)
				if err == nil && (strings.Contains(s, "\n") || strings.Contains(s, "print")) {
					add(fmt.Sprintf("%s:%d", f, fset.Position(lit.Pos()).Line), empty, s)
				}
			}
			return true
		})
	}
	return cases
}

var excludedInCorpus = []string{"gets", "Stdin", "time", "rand", "term", "os::", "signal", "fs::", "import os", "import fs"}

func tryParse(src, name string) *ast.Program {
	ch := make(chan *ast.Program, 1)
	go func() {
		defer func() {
			if recover() != nil {
				ch <- nil
			}
		}()
		p := parser.NewParser(lexer.NewLexer(src))
		p.SetFilename(name)
		prog := p.ParseProgram()
		if len(p.Errors()) != 0 {
			prog = nil
		}
		ch <- prog
	}()
	select {
	case p := <-ch:
		return p
	case <-time.After(2 * time.Second):
		return nil
	}
}

type capped struct {
	bytes.Buffer
	ev *Evaluator
}

func (c *capped) Write(p []byte) (int, error) {
	if c.Len() > 1<<20 {
		c.ev.Interrupt()
		return len(p), nil
	}
	return c.Buffer.Write(p)
}

type outcome struct {
	stdout, stderr, stage, msg string
	ran                        int // inputs or statements that completed
}

// guard stops a run that takes too long.
func guard(ev *Evaluator) func() {
	ev.disableOSSignals = true
	done := make(chan struct{})
	go func() {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			ev.Interrupt()
		}
	}()
	return func() { close(done) }
}

func classify(err error) (string, string) {
	var exit *ExitError
	if errors.As(err, &exit) {
		return "exit", fmt.Sprint(exit.Code)
	}
	if err != nil {
		return "runtime", err.Error()
	}
	return "ok", ""
}

func newDiffEvaluator(dir string) (*Evaluator, *capped, *capped) {
	ev := NewEvaluator()
	out, errOut := &capped{ev: ev}, &capped{ev: ev}
	ev.SetOutput(out)
	ev.SetErrorOutput(errOut)
	ev.SetInput(strings.NewReader(""))
	ev.SetProgramName("-e")
	ev.SetScriptName("-e")
	ev.SetFileModuleLoader(NewFileModuleLoader(dir))
	return ev, out, errOut
}

func newDiffInferencer(dir string) *types.Inferencer {
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
	return inf
}

func runWhole(dir string, prog *ast.Program) (o outcome) {
	defer func() {
		if r := recover(); r != nil {
			o.stage, o.msg = "panic", fmt.Sprint(r)
		}
	}()
	inf := newDiffInferencer(dir)
	if err := inf.InferProgram(prog); err != nil {
		return outcome{stage: "type", msg: err.Error()}
	}
	ev, out, errOut := newDiffEvaluator(dir)
	defer guard(ev)()
	_, err := ev.EvalCheckedProgram(prog, inf)
	stage, msg := classify(err)
	return outcome{stdout: out.String(), stderr: errOut.String(), stage: stage, msg: msg}
}

func runSplit(dir string, inputs []*ast.Program) (o outcome) {
	defer func() {
		if r := recover(); r != nil {
			o.stage, o.msg = "panic", fmt.Sprint(r)
		}
	}()
	ev, out, errOut := newDiffEvaluator(dir)
	defer guard(ev)()
	inf := newDiffInferencer(dir)
	o.stage = "ok"
	for i, prog := range inputs {
		if i > 0 {
			prev := inf
			inf = inf.Next()
			if !noCompact {
				prev.Compact()
			}
		}
		if err := inf.InferProgram(prog); err != nil {
			o.stage, o.msg = "type", err.Error()
			break
		}
		_, err := ev.EvalNext(prog, inf)
		if o.stage, o.msg = classify(err); err != nil {
			break
		}
		o.ran++
	}
	o.stdout, o.stderr = out.String(), errOut.String()
	return o
}

func splitAST(prog *ast.Program) []*ast.Program {
	var res []*ast.Program
	for _, stmt := range prog.Body {
		p := *prog
		p.Body = []ast.Stmt{stmt}
		res = append(res, &p)
	}
	return res
}

// splitText cuts the source before each top-level statement and pads every
// piece with blank lines so that positions are unchanged. It returns nil when
// statements share a line or a piece does not parse to one statement.
func splitText(src string, prog *ast.Program) []*ast.Program {
	lines := strings.SplitAfter(src, "\n")
	var starts []int
	for _, s := range prog.Body {
		line := s.Pos().Line
		if line < 1 || line > len(lines) || len(starts) > 0 && line <= starts[len(starts)-1] {
			return nil
		}
		starts = append(starts, line)
	}
	var res []*ast.Program
	for i, line := range starts {
		from, to := line-1, len(lines)
		if i == 0 {
			from = 0
		}
		if i+1 < len(starts) {
			to = starts[i+1] - 1
		}
		p := tryParse(strings.Repeat("\n", from)+strings.Join(lines[from:to], ""), prog.Filename)
		if p == nil || len(p.Body) != 1 {
			return nil
		}
		res = append(res, p)
	}
	return res
}

func TestSessionDiff(t *testing.T) {
	if os.Getenv("LES_SESSION_DIFF") == "" {
		t.Skip("set LES_SESSION_DIFF=1")
	}
	count := map[string]int{}
	details := map[string][]string{}
	for _, c := range sessionCorpus(t) {
		count["candidates"]++
		if slices.ContainsFunc(excludedInCorpus, func(s string) bool { return strings.Contains(c.src, s) }) {
			count["excluded: input, time, random, terminal, OS"]++
			continue
		}
		prog := tryParse(c.src, "-e")
		if prog == nil || len(prog.Body) == 0 {
			count["excluded: does not parse"]++
			continue
		}
		start := time.Now()
		whole := runWhole(c.dir, prog)
		if time.Since(start) > 2*time.Second {
			count["slow whole run (guard may fire)"]++
			t.Logf("slow: %s %s %q", c.name, whole.stage, whole.msg)
		}
		for _, mode := range []string{"ast", "text"} {
			var inputs []*ast.Program
			if mode == "ast" {
				inputs = splitAST(tryParse(c.src, "-e"))
			} else if inputs = splitText(c.src, prog); inputs == nil {
				count["text: not splittable"]++
				continue
			}
			split := runSplit(c.dir, inputs)
			count[mode+": compared"]++
			count[mode+": whole stage "+whole.stage]++
			if len(inputs) > 1 {
				count[mode+": two or more inputs"]++
			}
			if whole.stdout != "" {
				count[mode+": whole printed something"]++
			}
			same := whole.stage == split.stage && whole.msg == split.msg
			var kind string
			switch {
			case same && whole.stdout == split.stdout && whole.stderr == split.stderr:
				count[mode+": identical"]++
				continue
			case whole.stage == "type" && split.stage == "type" && same:
				kind = "type error: earlier inputs already ran"
			case whole.stage == "type":
				kind = "type error in whole, split differs: " + split.stage
				if split.stage == "type" {
					kind = "type error: different message"
				}
			case same && whole.stage == "runtime" && strings.HasPrefix(split.stdout, whole.stdout):
				kind = "runtime error: same message, split kept earlier output"
			case same:
				kind = "same result, different output"
			default:
				kind = "DIFFERENT " + whole.stage + "/" + split.stage
			}
			count[mode+": "+kind]++
			details[kind] = append(details[kind], fmt.Sprintf("[%s] %s ran=%d\n  whole: %q %q\n  split: %q %q", mode, c.name, split.ran, clip(whole.stdout), clip(whole.msg), clip(split.stdout), clip(split.msg)))
		}
	}
	var keys []string
	for k := range count {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		t.Logf("%-70s %d", k, count[k])
	}
	for k, v := range details {
		if k == "type error: earlier inputs already ran" || strings.HasPrefix(k, "runtime error: same") {
			v = v[:min(len(v), 4)]
		}
		t.Logf("== %s ==\n%s", k, strings.Join(v, "\n"))
	}
}

func clip(s string) string {
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}
