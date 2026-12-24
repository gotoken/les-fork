package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/eval"
	"les/pkg/parser"
)

const exprModule = "V = (1, 2 +   3)\nstruct P:\n    a: Int\n    b: Int = 40 + 2\n"

// exprStep is one input. want is what Exprs shows for the value of the input, or
// for the binding named by observe.
type exprStep struct {
	input, observe, want string
}

var exprSteps = []exprStep{
	{"x = (1, 1 / 0)", "x", "<thunk: (1, 1 / 0)>"},
	{"x", "", "(1, <thunk: 1 / 0>)"},
	{"y = x", "y", "(1, <thunk: 1 / 0>)"},
	{"y2 = x[1]", "y2", "<thunk: x[1]>"},
	{"d = {\"k\": 1 + 2}", "", ""},
	{"d", "", "{\"k\": <thunk: 1 + 2>}"},
	{"d[\"k\"]!", "", "3"},
	{"", "d", "{\"k\": 3}"},
	{"a = 3", "", ""},
	{"z = (a + 1, (a * 2), -a, a, -5)", "", ""},
	{"a = 10", "", ""},
	{"z", "", "(<thunk: a + 1>, <thunk: a * 2>, <thunk: -a>, 3, -5)"},
	{"z[0]!", "", "4"},
	{"f = |v|: (v + 1, v)", "", ""},
	{"g = f(20 + 1)", "", ""},
	{"g", "", "(<thunk: v + 1>, <thunk: 20 + 1>)"},
	{"def h(n: Int, m: Int = 6 * 7): (n, m)", "", ""},
	{"h(1)", "", "(1, <thunk: 6 * 7>)"},
	{"import m", "", ""},
	{"m::V", "", "(1, <thunk: 2 +   3>)"},
	{"p = m::P(1 + 1)", "", ""},
	{"p", "", "P(a: <thunk: 1 + 1>, b: <thunk: 40 + 2>)"},
	{"ml = (1 +\n  2, 3)", "", ""},
	{"ml", "", "(<thunk: 1 + ...>, 3)"},
	{"日 = (\"あ\" + \"い\", 1)", "", ""},
	{"日", "", "(<thunk: \"あ\" + \"い\">, 1)"},
	{"s = gets()", "s", "<thunk: gets()>"},
	{"gets()", "", "<thunk: I/O gets>"},
	{"import bufio", "", ""},
	{"r = bufio::Reader(Stdin)", "", ""},
	{"r.ReadLine()", "", "<thunk: I/O bufio::Reader.ReadLine>"},
}

// runExprSteps runs exprSteps in one session and calls see with each value that
// a step shows.
func runExprSteps(t *testing.T, parse func(name, src string) *parser.File, see func(step exprStep, v eval.Value)) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte(exprModule), 0o600); err != nil {
		t.Fatal(err)
	}
	in := &countingReader{r: strings.NewReader("line\n")}
	var out strings.Builder
	s := New(Config{BaseDir: dir, Stdin: in, Stdout: &out, Stderr: &out})
	n := 0
	for _, step := range exprSteps {
		var v eval.Value
		var ref Ref
		if step.input != "" {
			n++
			o := s.Eval(parse(fmt.Sprintf("<repl:%d>", n), step.input+"\n"))
			if o.Stage != OK {
				t.Fatalf("%q: stage %d, %v", step.input, o.Stage, o.Err)
			}
			v = o.Value
		}
		if step.observe != "" {
			var ok bool
			if ref, ok = s.Observe(step.observe); !ok {
				t.Fatalf("%s is not bound", step.observe)
			}
			v, _ = s.Lookup(step.observe)
			view, err := s.Inspect(ref, eval.PeekOptions{})
			if want := eval.PeekString(v, eval.PeekOptions{Exprs: true}); err != nil || view.Text != want {
				t.Errorf("%s: %q %v, want %q", step.observe, view.Text, err, want)
			}
		}
		if step.want != "" {
			see(step, v)
		}
		if in.bytes != 0 || out.Len() != 0 {
			t.Fatalf("%q: read %d bytes, output %q", step.input, in.bytes, out.String())
		}
	}
}

func TestPendingExpressions(t *testing.T) {
	runExprSteps(t, parser.ParseFileRanges, func(step exprStep, v eval.Value) {
		t.Helper()
		for range 3 {
			if got := eval.PeekString(v, eval.PeekOptions{Exprs: true}); got != step.want {
				t.Errorf("%q %s: %s, want %s", step.input, step.observe, got, step.want)
			}
		}
	})
}

// Without ranges no expression is known, and without Exprs nothing changes.
func TestPendingWithoutRanges(t *testing.T) {
	// Every description of an expression becomes <thunk>. The I/O kinds stay.
	strip := func(s string) string {
		for {
			i := strings.Index(s, "<thunk: ")
			if i < 0 || strings.HasPrefix(s[i:], "<thunk: I/O ") {
				return s
			}
			j := i + strings.IndexByte(s[i:], '>')
			s = s[:i] + "\x00" + s[j+1:]
		}
	}
	plain := func(s string) string { return strings.ReplaceAll(strip(s), "\x00", "<thunk>") }
	runExprSteps(t, parser.ParseFile, func(step exprStep, v eval.Value) {
		t.Helper()
		if got := eval.PeekString(v, eval.PeekOptions{Exprs: true}); got != plain(step.want) {
			t.Errorf("%q: %s, want %s", step.input, got, plain(step.want))
		}
	})
	runExprSteps(t, parser.ParseFileRanges, func(step exprStep, v eval.Value) {
		t.Helper()
		want := plain(strings.ReplaceAll(step.want, "<thunk: I/O ", "<thunk: "))
		if got := eval.PeekString(v, eval.PeekOptions{}); got != want {
			t.Errorf("%q without Exprs: %s, want %s", step.input, got, want)
		}
	})
}

func TestPend(t *testing.T) {
	s := New(Config{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}})
	eval1 := func(name, src string) eval.Value {
		t.Helper()
		o := s.Eval(parser.ParseFileRanges(name, src))
		if o.Stage != OK {
			t.Fatal(o.Err)
		}
		return o.Value
	}
	eval1("<repl:1>", "x = (1, 1 / 0)\n")
	v := eval1("<repl:2>", "x\n")
	second := eval.Force(v).(*eval.TupleValue).Elements[1]
	info, ok := eval.Pend(second)
	if !ok || info.Source != "1 / 0" || info.File != "<repl:1>" || info.Pos.Line != 1 || info.Pos.Col != 9 || info.Op != "" {
		t.Errorf("%+v %v", info, ok)
	}
	if _, ok := eval.Pend(v); ok || eval.StateOf(v) != eval.Evaluated || eval.StateOf(second) != eval.Pending {
		t.Error("state")
	}

	// The source of an expression is not cut; only the display is.
	eval1("<repl:3>", "long = (\"ああああ\" + \"b\",  \n 0)\nm = (1 + \r\n 2, 0)\n")
	v = eval1("<repl:4>", "long\n")
	if got := eval.PeekString(v, eval.PeekOptions{Exprs: true, MaxExpr: 5}); got != "(<thunk: \"あ ...>, 0)" {
		t.Error(got)
	}
	v = eval1("<repl:5>", "m\n")
	info, _ = eval.Pend(eval.Force(v).(*eval.TupleValue).Elements[0])
	if info.Source != "1 + \r\n 2" || eval.PeekString(v, eval.PeekOptions{Exprs: true}) != "(<thunk: 1 + ...>, 0)" {
		t.Errorf("%q %s", info.Source, eval.PeekString(v, eval.PeekOptions{Exprs: true}))
	}
	if got := eval.PeekString(v, eval.PeekOptions{Exprs: true, MaxBytes: 6}); got != "(<thun<truncated>" {
		t.Error(got)
	}
}
