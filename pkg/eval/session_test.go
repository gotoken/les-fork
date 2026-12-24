package eval

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

var noCompact = os.Getenv("LES_SESSION_NO_COMPACT") != ""

type testSession struct {
	t     testing.TB
	dir   string
	ev    *Evaluator
	good  *types.Inferencer // last inferencer whose program was run
	after int               // statements of it that completed
	out   bytes.Buffer
	n     int
	warns []string
}

func newTestSession(t testing.TB, dir string) *testSession {
	s := &testSession{t: t, dir: dir, ev: NewEvaluator()}
	s.ev.SetOutput(&s.out)
	s.ev.SetErrorOutput(&s.out)
	s.ev.SetFileModuleLoader(NewFileModuleLoader(dir))
	s.ev.SetFailedThunk(FailedThunkRetries)
	return s
}

func parseSession(t testing.TB, src, name string) *ast.Program {
	p := parser.NewParser(lexer.NewLexer(src))
	p.SetFilename(name)
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse %q: %v", src, p.Errors())
	}
	return prog
}

func (s *testSession) inferencer() *types.Inferencer {
	if s.good != nil {
		return s.good.NextAfter(s.after)
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.EnableStatementSnapshots()
	inf.SetModuleLoader(types.NewFileModuleLoader(s.dir).Load)
	return inf
}

// run evaluates one input and returns what it printed and its error.
func (s *testSession) run(prog *ast.Program) (string, EvalResult, error) {
	s.out.Reset()
	inf := s.inferencer()
	if inf == nil {
		s.t.Fatal("no inferencer")
	}
	if err := inf.InferProgram(prog); err != nil {
		return "", EvalResult{}, fmt.Errorf("type: %w", err)
	}
	for _, w := range inf.Warnings() {
		s.warns = append(s.warns, w.String())
	}
	res, err := s.ev.EvalNext(prog, inf)
	if s.good != nil && !noCompact {
		s.good.Compact()
	}
	s.good, s.after = inf, res.Executed
	return s.out.String(), res, err
}

func (s *testSession) eval(src string) (string, error) {
	s.n++
	out, _, err := s.run(parseSession(s.t, src, fmt.Sprintf("<repl:%d>", s.n)))
	return out, err
}

func (s *testSession) want(src, out string) {
	s.t.Helper()
	got, err := s.eval(src)
	if err != nil || got != out {
		s.t.Errorf("input %q: output %q, err %v; want %q", src, got, err, out)
	}
}

func (s *testSession) wantErr(src, part string) {
	s.t.Helper()
	_, err := s.eval(src)
	if err == nil || !strings.Contains(err.Error(), part) {
		s.t.Errorf("input %q: err %v; want containing %q", src, err, part)
	}
}

func TestSessionDefinitionsAndOrigins(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.want("x = 1\ny = x + 1\n", "")
	s.want("def f(): Int:\n    return y + g()\n", "")
	// f was checked before g existed, as in a single program.
	s.wantErr("print(f())\n", "undefined identifier: g")
	s.want("def g(): Int:\n    return 10\n", "")
	s.want("print(f())\n", "12")
	s.want("x = 5\nprint(x, y)\n", "52")
	s.want("def bad(a: Int): Int:\n    return a / 0\n", "")
	s.wantErr("z = 0\nprint(bad(1))\n", "<repl:7>:2: division by zero")
	// A thunk keeps the file name of the input that wrote it.
	s.want("t = (1, 1 / 0)\n", "")
	s.wantErr("print(t[1])\n", "<repl:9>:1: division by zero")
	s.wantErr("u: Int = \"s\"\n", "<repl:11>")
}

func TestSessionRejectsMixing(t *testing.T) {
	ev := NewEvaluator()
	ev.SetOutput(&bytes.Buffer{})
	if _, err := ev.EvalProgram(parseSession(t, "x = 1\n", "a")); err != nil {
		t.Fatal(err)
	}
	s := newTestSession(t, ".")
	s.ev = ev
	if _, err := s.eval("y = 1\n"); err == nil {
		t.Fatal("EvalNext after EvalProgram accepted")
	}
	s = newTestSession(t, ".")
	s.want("x = 1\n", "")
	prog := parseSession(t, "y = 1\n", "a")
	if _, err := s.ev.EvalProgram(prog); err == nil {
		t.Fatal("EvalProgram after EvalNext accepted")
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ev.EvalCheckedProgram(prog, inf); err == nil {
		t.Fatal("EvalCheckedProgram after EvalNext accepted")
	}
}

func TestSessionRuntimeErrorKeepsPrefix(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.wantErr("a = 1\nprint(1 / 0)\nb = 2\n", "division by zero")
	s.want("print(a)\n", "1")
	// b was never run: it is not known to the checker and can be declared with
	// another type.
	s.want("b = \"two\"\nprint(b)\n", "two")
}

func TestSessionFailedStatementIsUndone(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.want("n = 0\nm = 0\n", "")
	s.wantErr("if true:\n    n = 1\n    fresh = 5\n    m = 1 / 0\n", "division by zero")
	s.want("print(n, m)\n", "00")
	s.wantErr("a, c = (1, 1 / 0)\nprint(c)\n", "division by zero")
}

func TestSessionSameNameStructs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shapes.les"), []byte("struct P:\n    X: Int\ndef Make(): P:\n    return P(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inputs := []string{
		"import shapes\n",
		"struct P:\n    X: Int\n",
		"a = P(2)\nb = shapes::Make()\n",
		"def f(v: P | shapes::P):\n    match v:\n        case P:\n            print(\"main\")\n        case shapes::P:\n            print(\"module\")\n",
		"f(a)\nf(b)\n",
		"print(a is P, b is P, a is shapes::P, b is shapes::P)\n",
		// A local declaration with the same name in another input.
		"def local(v: P | String):\n    struct P:\n        X: Int\n    print(v is P, P(1) is P)\n",
		"local(a)\n",
	}
	whole := runChecked(t, dir, strings.Join(inputs, ""))
	s := newTestSession(t, dir)
	var split string
	for _, in := range inputs {
		out, err := s.eval(in)
		split += out
		if err != nil {
			split += "error: " + err.Error()
		}
	}
	if split != whole {
		t.Errorf("split %q, whole %q", split, whole)
	}
	t.Logf("%q", whole)
}

func runChecked(t testing.TB, dir, src string) string {
	prog := parseSession(t, src, "-e")
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
	if err := inf.InferProgram(prog); err != nil {
		return "error: " + err.Error()
	}
	var out bytes.Buffer
	ev := NewEvaluator()
	ev.SetOutput(&out)
	ev.SetFileModuleLoader(NewFileModuleLoader(dir))
	if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
		return out.String() + "error: " + err.Error()
	}
	return out.String()
}

// Redefinition of a struct in a later input is a distinct declaration.
func TestSessionStructRedefinition(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.want("struct P:\n    X: Int\nold = P(1)\ndef isP(v: P):\n    print(v is P)\n", "")
	_, err := s.eval("struct P:\n    Y: String\n")
	t.Logf("redefine: %v", err)
	out, err := s.eval("print(old is P)\nisP(old)\n")
	t.Logf("after: %q %v", out, err)
}

func TestSessionFailedInputsDoNotLeakIntoGenericCache(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.want("struct Box[T]:\n    v: T\n", "")
	s.wantErr("interface I:\n    A(): Int\ndef f(b: Box[I]):\n    b.v.A()\nbad: Int = \"s\"\n", "type:")
	s.want("interface I:\n    B(): Int\n", "")
	s.want("struct S:\n    def B(): Int:\n        return 7\ndef g(b: Box[I]):\n    print(b.v.B())\ng(Box[I](S()))\n", "7")
}

func TestThunkFailurePolicies(t *testing.T) {
	for _, tc := range []struct {
		name          string
		policy        FailedThunk
		second, third string // error of the second force; output after the fix
		effects       int    // times the side effect ran in two forces
	}{
		{"previous", FailedThunkKeepsMark, "blackhole", "blackhole", 1},
		{"retry", FailedThunkRetries, "undefined identifier: later", "41", 2},
		{"remember", FailedThunkRemembers, "undefined identifier: later", "undefined identifier: later", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestSession(t, t.TempDir())
			s.ev.SetFailedThunk(tc.policy)
			s.want("def noisy(): Int:\n    print(\"effect\")\n    return later()\nx = (noisy(), 0)\n", "")
			var printed string
			var errs []string
			for range 2 {
				out, err := s.eval("Stdout.Flush()\nv = x[0]!\n")
				printed += out
				errs = append(errs, fmt.Sprint(err))
			}
			t.Log(errs, printed)
			if !strings.Contains(errs[1], tc.second) {
				t.Errorf("second force: %s", errs[1])
			}
			s.want("def later(): Int:\n    return 41\n", "")
			out, err := s.eval("print(x[0])\n")
			got := out
			if err != nil {
				got = err.Error()
			}
			if !strings.Contains(got, strings.TrimSpace(tc.third)) {
				t.Errorf("after the fix: %q", got)
			}
		})
	}
}

func TestThunkFailureSideEffects(t *testing.T) {
	for _, tc := range []struct {
		policy FailedThunk
		want   int
	}{{FailedThunkKeepsMark, 1}, {FailedThunkRetries, 2}, {FailedThunkRemembers, 1}} {
		path := filepath.Join(t.TempDir(), "log")
		s := newTestSession(t, t.TempDir())
		s.ev.SetFailedThunk(tc.policy)
		s.want(fmt.Sprintf("import fs\ndef effect(): Int:\n    fs::WriteFile(%q + fs::Exists(%q).Inspect(), \"x\")\n    return 1 / 0\nx = (effect(), 0)\n", path, path+"false"), "")
		s.eval("v = x[0]!\n")
		s.eval("v = x[0]!\n")
		files, _ := filepath.Glob(path + "*")
		if len(files) != tc.want {
			t.Errorf("policy %d: side effect ran %d times, want %d", tc.policy, len(files), tc.want)
		}
	}
}

// A thunk runs at the call depth of the scope that wrote it, not of the caller,
// so forcing it deep in a recursion does not make it fail.
func TestThunkDepthIsNotTheCallersDepth(t *testing.T) {
	for _, p := range []FailedThunk{FailedThunkRetries, FailedThunkRemembers, FailedThunkKeepsMark} {
		s := newTestSession(t, t.TempDir())
		s.ev.SetFailedThunk(p)
		s.want(fmt.Sprintf("def two(n: Int): Int:\n    if n == 0:\n        return 0\n    return two(n - 1)\nx = (two(10), 0)\ndef deep(n: Int): Int:\n    if n == 0:\n        return x[0]!\n    return deep(n - 1)\nlimit = %d\n", maxCallDepth-5), "")
		s.want("v = deep(limit)\n", "")
	}
}

func TestPeekString(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.want("struct S:\n    a: Int\n    def Inspect(): String:\n        print(\"called\")\n        return \"S\"\n", "")
	peek := func(src string, opt PeekOptions) string {
		t.Helper()
		s.n++
		s.out.Reset()
		out, res, err := s.run(parseSession(t, src, "p"))
		if err != nil || out != "" {
			t.Fatal(out, err)
		}
		got := PeekString(res.Value, opt)
		s.ev.globalEnv.FlushAllBufioWriters()
		if s.out.Len() != 0 {
			t.Errorf("peek printed %q", s.out.String())
		}
		return got
	}
	check := func(src, want string, opt PeekOptions) {
		t.Helper()
		if got := peek(src, opt); got != want {
			t.Errorf("%q: %s, want %s", src, got, want)
		}
	}
	s.want("t = (1, 1 / 0, \"q\")\n", "")
	check("t\n", `(1, <thunk>, "q")`, PeekOptions{})
	s.eval("v = t[1]!\n")
	check("t\n", `(1, <thunk>, "q")`, PeekOptions{})
	s.want("s = S(1 + 2)\n", "")
	check("s\n", "S(a: <thunk>)", PeekOptions{})
	check("d = {\"k\": 1 + 1}\nd\n", `{"k": <thunk>}`, PeekOptions{})
	check("l = (1, 2, 3)\nl\n", "(1, 2, ...)", PeekOptions{MaxItems: 2})
	deep := &TupleValue{Elements: []Value{&TupleValue{Elements: []Value{&TupleValue{}}}}}
	if got := PeekString(deep, PeekOptions{MaxDepth: 2}); got != "((...))" {
		t.Errorf("depth: %s", got)
	}
	check("f = |x|: x\n(f, S, print)\n", "(<thunk>, <struct S>, <builtin print>)", PeekOptions{})
	check("i = (1, ...)\ni\n", "(1, ...)", PeekOptions{})

	cyc := &TupleValue{}
	cyc.Elements = []Value{cyc, &Thunk{Evaluated: true, Value: cyc}}
	if got := PeekString(cyc, PeekOptions{}); got != "(..., ...)" {
		t.Errorf("cycle: %s", got)
	}
	self := &Thunk{Evaluated: true}
	self.Value = self
	if got := PeekString(self, PeekOptions{}); got != "..." {
		t.Errorf("thunk cycle: %s", got)
	}

	s.ev.SetFailedThunk(FailedThunkRemembers)
	s.want("e = (1 / 0, 0)\n", "")
	s.eval("w = e[0]!\n")
	if got := peek("e\n", PeekOptions{}); !strings.Contains(got, "(<error: <repl:12>:1: division by zero at col 8>, 0)") {
		t.Errorf("failed thunk: %s", got)
	}
}

func globalNameCacheSize() (n int) {
	referencedNamesCache.Range(func(_, _ any) bool { n++; return true })
	return n
}

func TestSessionDoesNotGrowNameCache(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.want("a = 1\n", "")
	before := globalNameCacheSize()
	for i := range 100 {
		s.want(fmt.Sprintf("v%d = a + %d\ndef f%d(): Int:\n    z = a + v%d\n    return z\nprint(f%d())\n", i, i, i, i, i), fmt.Sprint(i+2))
	}
	if after := globalNameCacheSize(); after != before {
		t.Errorf("process-wide cache grew from %d to %d", before, after)
	}
}

func TestInterrupt(t *testing.T) {
	for name, src := range map[string]string{
		"for":     "for:\n    n = 1\n",
		"thunk":   "def spin(): Int:\n    for:\n        n = 1\n    return 1\nx = (spin(), 0)\nv = x[0]!\n",
		"sleep":   "import time\ntime::Sleep(60)\n",
		"catches": "import signal\nsignal::Catch()\nfor:\n    n = 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			s := newTestSession(t, t.TempDir())
			s.ev.disableOSSignals = true
			s.want("k = 1\n", "")
			done := make(chan struct{})
			go func() {
				for {
					select {
					case <-done:
						return
					case <-time.After(20 * time.Millisecond):
						s.ev.Interrupt()
					}
				}
			}()
			_, err := s.eval(src)
			done <- struct{}{}
			var exit *ExitError
			if !errors.As(err, &exit) || exit.Code != 130 {
				t.Fatalf("err %v", err)
			}
			s.want("print(k)\n", "1")
			if name == "thunk" {
				th := s.ev.globalEnv.store["x"]
				v, ok := PeekEvaluated(th)
				if !ok {
					t.Fatal("tuple not evaluated")
				}
				if e := v.(*TupleValue).Elements[0].(*Thunk); e.Evaluating || e.Value != nil {
					t.Errorf("interrupted thunk left marked: %+v", e)
				}
			}
		})
	}
}

func TestInterruptThenSignal(t *testing.T) {
	ev := NewEvaluator()
	ev.Interrupt()
	if emergency, _ := ev.ctrl.deliverSignal(sigKindInterrupt); emergency {
		t.Error("first signal after Interrupt took the emergency path")
	}
	if emergency, _ := ev.ctrl.deliverSignal(sigKindInterrupt); !emergency {
		t.Error("second signal did not")
	}
}

// The import path is registered too, which a program cannot name.
func TestSessionFailedImportTable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a", "x.les"), []byte("def V(): 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestSession(t, dir)
	s.wantErr("if true:\n    import \"a/x\" as m\n    print(1/0)\n", "division by zero")
	if n := len(s.ev.globalEnv.modules); n != 0 {
		t.Errorf("%d modules stay registered: %v", n, s.ev.globalEnv.modules)
	}
}
