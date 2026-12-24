package session

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/eval"
	"les/pkg/parser"
	"les/pkg/types"
)

// Observing bindings by Lookup and PeekString. An unevaluated thunk is seen and
// left alone, but nothing here tells what it would compute.
func TestObserveWithoutForcing(t *testing.T) {
	in := &countingReader{r: strings.NewReader("line\n")}
	var out strings.Builder
	s := New(Config{Stdin: in, Stdout: &out, Stderr: &out})
	n := 0
	run := func(src string, stage Stage) Outcome {
		t.Helper()
		n++
		o := s.Eval(parser.ParseFile(fmt.Sprintf("<repl:%d>", n), src))
		if o.Stage != stage {
			t.Errorf("%q: stage %d, %v", src, o.Stage, o.Err)
		}
		return o
	}
	peek := func(name, want string) {
		t.Helper()
		for range 3 {
			v, _ := s.Lookup(name)
			if got := eval.PeekString(v, eval.PeekOptions{}); got != want {
				t.Errorf("%s: %s, want %s", name, got, want)
			}
		}
	}

	run("x = (1, 1 / 0)\n", OK)
	peek("x", "<thunk>") // the tuple itself is not evaluated yet
	run("x\n", OK)       // a name alone demands it, but not its elements
	peek("x", "(1, <thunk>)")
	if o := run("x[0]\n", OK); eval.PeekString(o.Value, eval.PeekOptions{}) != "1" {
		t.Error("x[0]")
	}
	if o := run("x[1]\n", OK); eval.PeekString(o.Value, eval.PeekOptions{}) != "<thunk>" {
		t.Error("x[1]")
	}
	if o := run("x[1]!\n", Runtime); !strings.Contains(o.Err.Error(), "<repl:1>:1: division by zero") {
		t.Error(o.Err)
	}
	peek("x", "(1, <error: <repl:1>:1: division by zero at col 11>)")

	run("d = {\"k\": 1 + 2}\n", OK)
	peek("d", "<thunk>")
	run("d\n", OK)
	peek("d", "{\"k\": <thunk>}")
	run("d[\"k\"]!\n", OK)
	peek("d", "{\"k\": 3}")

	run("s = gets()\n", OK)
	peek("s", "<thunk>")
	if in.bytes != 0 {
		t.Error("input read by observing")
	}
	run("s\n", OK) // the name alone demands it: not a way to observe
	if in.bytes == 0 {
		t.Error("the name alone did not demand the value")
	}
	peek("s", "\"line\"")
	if out.Len() != 0 {
		t.Errorf("output %q", out.String())
	}
}

// What an expression statement gives, without a further demand.
func TestExpressionResults(t *testing.T) {
	for _, c := range [][2]string{
		{"x[0]", "1"}, {"x[1]", "<thunk>"}, {"(x[1])", "<thunk>"}, {"x[1]!", "5"}, {"x[1] + 0", "5"},
		{"p.a", "1"}, {"p.b", "<thunk>"}, {"d[\"j\"]", "3"}, {"d[\"k\"]", "<thunk>"},
		{"x", "(1, <thunk>)"}, {"p", "P(a: 1, b: <thunk>)"}, {"d", "{\"k\": <thunk>, \"j\": 3}"},
		{"y", "5"}, {"1 + 2", "3"}, {"f(1)", "2"}, {"(1 + 2, 3)", "(<thunk>, 3)"}, {"(1, 1 + 1)[1]", "<thunk>"},
	} {
		h := newHarness(t, t.TempDir())
		h.want("def f(n: Int): n + 1\nstruct P:\n    a: Int\n    b: Int\nx = (1, 2 + 3)\ny = x[1]\np = P(1, 2 + 3)\nd = {\"k\": 1 + 2, \"j\": 3}\n", OK, "", "")
		o := h.want(c[0]+"\n", OK, "", "")
		if got := eval.PeekString(o.Value, eval.PeekOptions{}); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}

// Gap: the parts below Session can be combined wrongly without an error. Here
// the checker keeps a declaration that was not run.
func TestPartsDoNotRejectWrongOrder(t *testing.T) {
	ev := eval.NewEvaluator()
	ev.SetOutput(&strings.Builder{})
	first := types.NewInferencer()
	first.EnableTypeEvidence()
	first.EnableStatementSnapshots()
	p1 := parser.ParseFile("<1>", "a = 1\n1/0!\nb = 2\n").Program
	if err := first.InferProgram(p1); err != nil {
		t.Fatal(err)
	}
	if res, err := ev.EvalNext(p1, first); err == nil || res.Executed != 1 {
		t.Fatal(res, err)
	}
	next := first.Next() // should be NextAfter(1)
	p2 := parser.ParseFile("<2>", "b = \"s\"\n").Program
	if err := next.InferProgram(p2); err == nil {
		t.Error("the checker does not keep b")
	}
	other := types.NewInferencer() // knows nothing of the first input
	other.EnableTypeEvidence()
	p3 := parser.ParseFile("<3>", "a = \"s\"\n").Program
	if err := other.InferProgram(p3); err != nil {
		t.Fatal(err)
	}
	if _, err := ev.EvalNext(p3, other); err != nil {
		t.Error("an unrelated inferencer is now rejected:", err)
	}
}

// The checker writes parameter types into blocks of the tree that it is given.
func TestCheckerWritesToTree(t *testing.T) {
	const src = "def g(n: Int, &b: (Int) -> Int) -> Int:\n    b(n)\ng(1) do |v|:\n    v + 1\n"
	f := parser.ParseFile("<a>", src)
	before := fmt.Sprintf("%#v", blockParams(f))
	h := newHarness(t, t.TempDir())
	if o := h.s.Eval(f); o.Stage != OK {
		t.Fatal(o.Err)
	}
	t.Logf("before %s, after %#v", before, blockParams(f))
	if before == fmt.Sprintf("%#v", blockParams(f)) {
		t.Error("the tree is unchanged")
	}
}

// Set LES_SESSION_REGISTRY=<n> to see whether types of replaced functions stay.
func TestSessionRegistryGrowth(t *testing.T) {
	total, _ := strconv.Atoi(os.Getenv("LES_SESSION_REGISTRY"))
	if total == 0 {
		t.Skip("set LES_SESSION_REGISTRY")
	}
	for _, c := range [][2]string{
		{"plain", "def f() -> Int:\n    a = (1, 2)\n    a[0]!\nf()\n"},
		{"local struct", "def f() -> Int:\n    struct S:\n        a: Int\n    s = S(1)\n    s.a!\nf()\n"},
		{"local struct, rejected", "def f() -> Int:\n    struct S:\n        a: Int\n    s = S(1)\n    s.a!\nbad: Int = \"s\"\n"},
	} {
		var m runtime.MemStats
		s := New(Config{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &strings.Builder{}})
		var base uint64
		for i := 0; i <= total; i++ {
			if o := s.Eval(parser.ParseFile(fmt.Sprintf("<repl:%d>", i), c[1])); o.Stage != OK && c[0] != "local struct, rejected" {
				t.Fatal(o.Err)
			}
			if i == 100 || i == total/2 || i == total {
				runtime.GC()
				runtime.ReadMemStats(&m)
				if i == 100 {
					base = m.HeapAlloc
				}
				t.Logf("%-24s n=%-6d heap since n=100 %8.1f KB", c[0], i, float64(int64(m.HeapAlloc)-int64(base))/1e3)
			}
		}
		runtime.KeepAlive(s)
	}
}

func blockParams(f *parser.File) []ast.FuncParam {
	for _, s := range f.Program.Body {
		if e, ok := s.(*ast.ExprStmt); ok {
			if c, ok := e.Value.(*ast.CallExpr); ok && c.Block != nil {
				return c.Block.Params
			}
		}
	}
	return nil
}
