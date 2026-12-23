package session

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"les/pkg/ast"
	"les/pkg/eval"
	"les/pkg/parser"
)

// step is what one input of a program did.
type step struct {
	stage       Stage
	out, errMsg string
}

// failing wraps stmt so that it runs and the statement then fails:
//
//	for true:
//	    stmt
//	    1 / 0!
func failing(stmt ast.Stmt, name string) *parser.File {
	f := parser.ParseFile(name, "for true:\n    1/0!\n")
	loop := f.Program.Body[0].(*ast.ForStmt)
	loop.Body = append([]ast.Stmt{stmt}, loop.Body...)
	return f
}

// runSteps gives each top-level statement of src to one session and goes on
// after errors. With inject, a failing input that contains the statement is
// tried before it, unless it is an expression, which mostly prints; then the
// failing input binds a new name instead. why is not empty if the run cannot be
// compared.
func runSteps(c cliCase, p eval.FailedStatement, inject bool) (steps []step, injected map[Stage]int, why string) {
	defer func() {
		if r := recover(); r != nil {
			why = "panic: " + fmt.Sprint(r)
		}
	}()
	injected = map[Stage]int{}
	var out strings.Builder
	s := New(Config{BaseDir: c.dir, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out, Failed: p})
	stopped := false
	timer := time.AfterFunc(limit, func() { stopped = true; s.Interrupt() })
	defer timer.Stop()
	body := parser.ParseFile("<p>", c.src).Program.Body
	again := parser.ParseFile("<p>", c.src).Program.Body
	for i := range body {
		if inject {
			stmt := again[i]
			if _, ok := stmt.(*ast.ExprStmt); ok {
				stmt = parser.ParseFile("<new>", "zz = 1\n").Program.Body[0]
			}
			o := s.Eval(failing(stmt, fmt.Sprintf("<fail%d>", i)))
			injected[o.Stage]++
			switch {
			case stopped:
				return nil, injected, "time limit"
			case o.Stage == OK:
				return nil, injected, "the wrapped statement left the loop"
			case out.Len() > 0:
				return nil, injected, "the failing input had output"
			}
		}
		f := parser.ParseFile("<p>", "0\n")
		f.Program.Body = body[i : i+1]
		o := s.Eval(f)
		if stopped || out.Len() > 1<<20 {
			return nil, injected, "time limit"
		}
		st := step{stage: o.Stage, out: out.String()}
		if o.Err != nil {
			st.errMsg = o.Err.Error()
		}
		steps = append(steps, st)
		out.Reset()
	}
	return steps, injected, ""
}

// TestContinueAfterFailure checks that a session goes on after a failing input
// as if that input had not been given. Set LES_SESSION_CONTINUE=1.
func TestContinueAfterFailure(t *testing.T) {
	if os.Getenv("LES_SESSION_CONTINUE") == "" {
		t.Skip("set LES_SESSION_CONTINUE=1")
	}
	for i, p := range policies {
		count := map[string]int{}
		var diffs []string
		for _, c := range cliCorpus(t) {
			f := parser.ParseFile("<p>", c.src)
			if len(f.Diagnostics) > 0 || len(f.Program.Body) == 0 || slices.ContainsFunc(
				[]string{"gets", "Stdin", "time", "rand", "term", "os::", "signal", "fs::", "import os", "import fs"},
				func(s string) bool { return strings.Contains(c.src, s) }) {
				count["excluded: syntax error, input, time, random, terminal, OS"]++
				continue
			}
			want, _, why := runSteps(c, p, false)
			if why != "" {
				count["not compared, plain run: "+clipWhy(why)]++
				continue
			}
			got, injected, why := runSteps(c, p, true)
			if why != "" {
				count["not compared: "+clipWhy(why)]++
				continue
			}
			count["compared"]++
			if slices.ContainsFunc(want, func(s step) bool { return s.out != "" }) {
				count["compared, with output"]++
			}
			if slices.ContainsFunc(want[:len(want)-1], func(s step) bool { return s.stage != OK }) {
				count["compared, and an input before the last one fails by itself"]++
			}
			for st, n := range injected {
				count[fmt.Sprintf("failing inputs, stage %d", st)] += n
			}
			if slices.Equal(got, want) {
				count["identical"]++
				continue
			}
			n := 0
			for got[n] == want[n] {
				n++
			}
			diffs = append(diffs, fmt.Sprintf("%s: input %d\n  plain:    %.200q\n  injected: %.200q", c.name, n+1, fmt.Sprint(want[n]), fmt.Sprint(got[n])))
		}
		var keys []string
		for k := range count {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		t.Logf("== policy %s", []string{"keeps", "restores", "keeps captured", "isolates"}[i])
		for _, k := range keys {
			t.Logf("%-70s %d", k, count[k])
		}
		t.Logf("%d differ\n%s", len(diffs), strings.Join(diffs[:min(len(diffs), 12)], "\n"))
	}
}

func clipWhy(s string) string { return s[:min(len(s), 60)] }
