package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"les/pkg/eval"
	"les/pkg/parser"
)

// Set LES_CLI to the path of a les binary to compare one-input sessions with it
// over the examples and the source strings of the other tests.

type cliCase struct {
	name, dir, src string
	example        bool
}

func cliCorpus(t *testing.T) []cliCase {
	var cases []cliCase
	seen := map[string]bool{}
	add := func(c cliCase) {
		if !seen[c.src] {
			seen[c.src] = true
			cases = append(cases, c)
		}
	}
	examples, _ := filepath.Glob("../../examples/*.les")
	yaml, _ := filepath.Glob("../../examples/yaml/*.les")
	for _, f := range append(examples, yaml...) {
		abs, _ := filepath.Abs(f)
		b, err := os.ReadFile(abs)
		if err != nil {
			t.Fatal(err)
		}
		add(cliCase{abs, filepath.Dir(abs), string(b), true})
	}
	files, _ := filepath.Glob("../*/*_test.go")
	empty := t.TempDir()
	for _, f := range files {
		// Leave out the tests added with sessions. instcache_test.go holds programs
		// that the build without this change rejects.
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
					add(cliCase{fmt.Sprintf("%s:%d", f, fset.Position(lit.Pos()).Line), empty, s, false})
				}
			}
			return true
		})
	}
	return cases
}

type result struct {
	stdout, stderr string
	status         int
}

const limit = 3 * time.Second

func runCLI(t *testing.T, bin string, c cliCase) (result, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	args := []string{"-e", c.src}
	if c.example {
		args = []string{c.name}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = c.dir
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.Stdin = &out, &errOut, strings.NewReader("")
	err := cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() != nil || out.Len() > 1<<20 {
		return result{}, false
	}
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return result{out.String(), errOut.String(), cmd.ProcessState.ExitCode()}, true
}

// runSession does what runPipeline in cmd/les does, using one Eval.
func runSession(c cliCase) (r result, finished bool) {
	var out, errOut bytes.Buffer
	defer func() {
		if p := recover(); p != nil {
			r, finished = result{out.String(), "panic: " + fmt.Sprint(p), 2}, true
		}
	}()
	name, dir := "-e", c.dir
	if c.example {
		name = c.name
	}
	f := parser.ParseFile(name, c.src)
	s := New(Config{BaseDir: dir, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, RunIncomplete: true})
	stopped := false
	timer := time.AfterFunc(limit, func() { stopped = true; s.Interrupt() })
	o := s.Eval(f)
	if !timer.Stop() || stopped || out.Len() > 1<<20 {
		return result{}, false
	}
	for _, w := range o.Warnings {
		fmt.Fprintf(&errOut, "Type Warning: %s\n", w)
	}
	status := 0
	switch o.Stage {
	case Syntax:
		for _, d := range f.Diagnostics {
			fmt.Fprintf(&errOut, "Syntax Error: %s:%d: %s at col %d\n", f.Name, d.Pos.Line, d.Message, d.Pos.Col)
		}
		status = 1
	case Type:
		fmt.Fprintf(&errOut, "Type Error: %v\n", o.Err)
		status = 1
	case Runtime:
		fmt.Fprintf(&errOut, "Runtime Error: %v\n", o.Err)
		status = 1
	case Exit:
		var exit *eval.ExitError
		errors.As(o.Err, &exit)
		status = exit.Code & 0xff
	}
	return result{out.String(), errOut.String(), status}, true
}

func TestCLICompare(t *testing.T) {
	bin := os.Getenv("LES_CLI")
	if bin == "" {
		t.Skip("set LES_CLI to a les binary")
	}
	count := map[string]int{}
	var diffs []string
	for _, c := range cliCorpus(t) {
		if c.src == "" {
			continue
		}
		kind := "corpus"
		if c.example {
			kind = "example"
		} else if slices.ContainsFunc([]string{"gets", "Stdin", "time", "rand", "term", "os::", "signal", "fs::", "import os", "import fs"},
			func(s string) bool { return strings.Contains(c.src, s) }) {
			count["corpus: excluded (input, time, random, terminal, OS)"]++
			continue
		}
		want, ok := runCLI(t, bin, c)
		if !ok {
			count[kind+": CLI over the time or output limit"]++
			t.Logf("over limit: %s", c.name)
			continue
		}
		got, ok := runSession(c)
		if !ok {
			count[kind+": session over the limit"]++
			t.Logf("session over limit: %s", c.name)
			continue
		}
		count[kind+": compared"]++
		count[fmt.Sprintf("%s: CLI status %d", kind, want.status)]++
		if want == got {
			count[kind+": identical"]++
			continue
		}
		if again, ok := runCLI(t, bin, c); ok && again != want {
			count[kind+": CLI output differs between two runs, not compared"]++
			continue
		}
		var why []string
		if want.stdout != got.stdout {
			why = append(why, "stdout")
		}
		if want.stderr != got.stderr {
			why = append(why, "stderr")
		}
		if want.status != got.status {
			why = append(why, "status")
		}
		for _, name := range []string{"ProgramName", "scriptName", "Args"} {
			if strings.Contains(c.src, name) {
				why = append(why, "uses "+name)
			}
		}
		k := kind + ": differ in " + strings.Join(why, ", ")
		count[k]++
		diffs = append(diffs, fmt.Sprintf("%s: %s\n  CLI:     %d %.200q %.200q\n  session: %d %.200q %.200q", k, c.name,
			want.status, want.stdout, want.stderr, got.status, got.stdout, got.stderr))
	}
	var keys []string
	for k := range count {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		t.Logf("%-60s %d", k, count[k])
	}
	t.Log(strings.Join(diffs, "\n"))

	// Values that the command line sets and a session has no way to set.
	probe := cliCase{"probe", t.TempDir(), "print(ProgramName, \",\", scriptName, \",\", Args)\n", false}
	want, _ := runCLI(t, bin, probe)
	got, _ := runSession(probe)
	t.Logf("probe: CLI %q, session %q", want.stdout, got.stdout)
}
