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

// The columns of the tables below.
var policies = []eval.FailedStatement{eval.FailedKeeps, eval.FailedRestores, eval.FailedKeepsCaptured, eval.FailedIsolates}

// observe runs the inputs and describes the last one: its output, or the stage
// and message that it ended with. An error before the last input is reported
// only if it is a type error, because the failing statement is one of them.
func observe(p eval.FailedStatement, inputs ...string) string {
	var out strings.Builder
	s := New(Config{Stdin: strings.NewReader("line1\nline2\n"), Stdout: &out, Stderr: &out, Failed: p})
	for i, src := range inputs {
		out.Reset()
		o := s.Eval(parser.ParseFile("<a>", src))
		switch {
		case o.Stage == Type:
			return "type error"
		case o.Stage == Syntax:
			return "syntax error"
		case i < len(inputs)-1:
		case o.Stage == Runtime && strings.Contains(o.Err.Error(), "undefined identifier"):
			return "undefined"
		case o.Stage == Runtime:
			return out.String() + "!" + o.Err.Error()
		}
	}
	return out.String()
}

// What code that was made by a statement sees of a name that the same statement
// bound first, before and after an input binds the name again with another type.
// The columns are the policies in order. "s" means that the old code reads the
// new binding although it was checked against the old one.
func TestRebindMatrix(t *testing.T) {
	const (
		closure = "f = ||: r"
		thunk   = "x = (r, r + 1)"
	)
	for _, c := range []struct {
		block, holder, end, redefine string
		want                         [4]string
	}{
		{"if", closure, "ok", "", [4]string{"5", "5", "5", "5"}},
		{"if", closure, "ok", "s", [4]string{"s", "s", "s", "s"}},
		{"if", closure, "fail", "", [4]string{"undefined", "0", "5", "0"}},
		{"if", closure, "fail", "s", [4]string{"s", "0", "5", "0"}},
		{"if", thunk, "ok", "", [4]string{"6", "6", "6", "6"}},
		{"if", thunk, "ok", "s", [4]string{"6", "6", "6", "6"}},
		{"if", thunk, "fail", "", [4]string{"6", "0", "6", "0"}},
		{"if", thunk, "fail", "s", [4]string{"6", "0", "6", "0"}},
		{"for", closure, "ok", "", [4]string{"5", "5", "5", "5"}},
		{"for", closure, "ok", "s", [4]string{"type error", "type error", "type error", "type error"}},
		{"for", closure, "fail", "", [4]string{"undefined", "0", "5", "0"}},
		{"for", closure, "fail", "s", [4]string{"s", "0", "5", "0"}},
		{"for", thunk, "ok", "", [4]string{"6", "6", "6", "6"}},
		{"for", thunk, "ok", "s", [4]string{"type error", "type error", "type error", "type error"}},
		{"for", thunk, "fail", "", [4]string{"6", "0", "6", "0"}},
		{"for", thunk, "fail", "s", [4]string{"6", "0", "6", "0"}},
	} {
		end := map[string]string{"okif": "0", "okfor": "break", "failif": "1/0!", "failfor": "1/0!"}[c.end+c.block]
		inputs := []string{
			"f = ||: 0\nx = (0, 0)\n",
			fmt.Sprintf("%s true:\n    r = 5\n    %s\n    %s\n", c.block, c.holder, end),
		}
		if c.redefine != "" {
			inputs = append(inputs, "r = \"s\"\n")
		}
		read := "f()"
		if c.holder == thunk {
			read = "x[1]"
		}
		inputs = append(inputs, "n: Int = "+read+"\nprint(n)\n")
		var got [4]string
		for i, p := range policies {
			got[i] = observe(p, inputs...)
		}
		if got != c.want {
			t.Errorf("%s/%s/%s/%q:\n got %q\nwant %q", c.block, c.holder, c.end, c.redefine, got, c.want)
		}
	}
}

// Other ways in which a value outlives the statement that failed.
func TestFailedStatementEscapes(t *testing.T) {
	// Forcing t in a statement stores a closure made by that statement.
	const leak = "f = ||: (||: 0)\ndef g(): f()\nt = g()\n"
	for _, c := range []struct {
		name   string
		inputs []string
		want   [4]string
	}{
		{"an older thunk caches a closure of the statement", []string{
			"f = ||: (||: 0)\ndef g(): f()\nt = g()\n",
			"for true:\n    r = 5\n    f = ||: (||: r)\n    t!\n    1/0!\n",
			"r = \"s\"\n", "n: Int = t()\nprint(n)\n"}, [4]string{"s", "s", "5", "5"}},
		{"the statement narrowed an older name", []string{
			"x: Int | Nil = nil\nf = ||: 0\n",
			"for true:\n    x = 5\n    f = ||: x\n    1/0!\n",
			"x = nil\n", "n: Int = f()\nprint(n)\n"}, [4]string{"nil", "0", "nil", "0"}},
		{"a name whose binding was not reached", []string{leak,
			"for true:\n    for 1 > 2:\n        r = 5\n    f = ||: (||: r)\n    t!\n    (1/0)!\n",
			"r = \"s\"\n", "n: Int = t()\nprint(n)\n"}, [4]string{"s", "s", "s", "undefined"}},
		{"the same with if", []string{leak,
			"for true:\n    if false:\n        r = 5\n    f = ||: (||: r)\n    t!\n    (1/0)!\n",
			"r = \"s\"\n", "n: Int = t()\nprint(n)\n"}, [4]string{"s", "s", "s", "undefined"}},
		{"a binding after the failure", []string{leak,
			"for true:\n    f = ||: (||: r)\n    t!\n    (1/0)!\n    r = 5\n",
			"r = \"s\"\n", "n: Int = t()\nprint(n)\n"}, [4]string{"s", "s", "s", "undefined"}},
		{"a function that calls one defined after the failure", []string{leak,
			"for true:\n    def h() -> Int: k()\n    f = ||: (||: h())\n    t!\n    (1/0)!\n    def k() -> Int: 5\n",
			"def k() -> String: \"s\"\n", "n: Int = t()\nprint(n)\n"}, [4]string{"undefined", "undefined", "s", "undefined"}},
		{"a narrowed older name that is not assigned", []string{"x: Int | Nil = 5\n" + leak,
			"for true:\n    if x != nil:\n        f = ||: (||: x)\n        t!\n    (1/0)!\n",
			"x = nil\n", "n: Int = t()\nprint(n)\n"}, [4]string{"nil", "nil", "nil", "5"}},
		{"narrowed in a statement that completed", []string{"x: Int | Nil = 5\nf = ||: 0\n",
			"if x != nil:\n    f = ||: x\n",
			"x = nil\n", "n: Int = f()\nprint(n)\n"}, [4]string{"nil", "nil", "nil", "nil"}},
		{"later changes of an older name", []string{"c = 0\n" + leak,
			"for true:\n    f = ||: (||: c)\n    t!\n    (1/0)!\n",
			"c = 100\n", "print(t(), \",\", c)\n"}, [4]string{"100,100", "100,100", "100,100", "0,100"}},
		{"the same through an older function", []string{"c = 0\ndef get(): c\n" + leak,
			"for true:\n    f = ||: (||: get())\n    t!\n    (1/0)!\n",
			"c = 100\n", "print(t(), \",\", c)\n"}, [4]string{"100,100", "100,100", "100,100", "100,100"}},
		{"a name defined later with the expected type", []string{leak,
			"for true:\n    f = ||: (||: r)\n    t!\n    (1/0)!\n    r = 5\n",
			"r = 6\n", "print(t())\n"}, [4]string{"6", "6", "6", "undefined"}},
		{"both", []string{
			"x: Int | Nil = nil\nf = ||: (||: 0)\ndef g(): f()\nt = g()\n",
			"for true:\n    x = 5\n    f = ||: (||: x)\n    t!\n    1/0!\n",
			"x = nil\n", "n: Int = t()\nprint(n)\n"}, [4]string{"nil", "nil", "nil", "5"}},
		{"if gives an older name another type", []string{
			"x = 1\n", "if true:\n    x = \"s\"\n    1/0!\n", "n: Int = x\nprint(n)\n"}, [4]string{"s", "1", "s", "1"}},
		{"the same without failure", []string{
			"x = 1\n", "if true:\n    x = \"s\"\n", "n: Int = x\nprint(n)\n"}, [4]string{"s", "s", "s", "s"}},
		{"a method of a struct of the statement", []string{
			"interface I:\n    M(): Int\nstruct A:\n    def M() -> Int: 0\ni: I = A()\n",
			"for true:\n    r = 5\n    struct B:\n        def M() -> Int: r\n    i = B()\n    1/0!\n",
			"r = \"s\"\n", "n: Int = i.M()\nprint(n)\n"}, [4]string{"s", "0", "5", "0"}},
		{"a thunk made before the name is bound", []string{
			"x = (0, 0)\n", "for true:\n    x = (r, 0)\n    r = 5\n    1/0!\n",
			"r = \"s\"\n", "n: Int = x[0]\nprint(n)\n"}, [4]string{"s", "0", "5", "0"}},
		{"a forward reference, no failure", []string{
			"def g(): Int:\n    r\n", "r = \"s\"\n", "n: Int = g()\nprint(n)\n"}, [4]string{"s", "s", "s", "s"}},
		{"progress of a loop", []string{
			"i = 0\n", "for true:\n    i = i + 1\n    if i == 3:\n        1/0!\n", "print(i)\n"}, [4]string{"3", "0", "3", "0"}},
		{"output of the statement", []string{
			"for true:\n    print(\"out\")\n    1/0!\n"}, [4]string{"out!<a>:1: division by zero at col 1", "out!<a>:1: division by zero at col 1", "out!<a>:1: division by zero at col 1", "out!<a>:1: division by zero at col 1"}},
		{"input taken by an older thunk", []string{
			"a = gets()\nb = gets()\n", "for true:\n    a!\n    1/0!\n", "print(b, \",\", a)\n"}, [4]string{"line2,line1", "line2,line1", "line2,line1", "line2,line1"}},
		{"input assigned to an older name", []string{
			"a: String | Nil = \"old\"\n", "for true:\n    a = gets()\n    1/0!\n", "print(a, \",\", gets())\n"}, [4]string{"line1,line2", "old,line2", "line1,line2", "old,line2"}},
	} {
		var got [4]string
		for i, p := range policies {
			got[i] = observe(p, c.inputs...)
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// The same for module names.
func TestFailedStatementCapturedModule(t *testing.T) {
	dir := t.TempDir()
	for sub, src := range map[string]string{"a": "def V(): Int:\n    return 5\n", "b": "def V(): String:\n    return \"s\"\n"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, "x.les"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := [4]string{"s", "0", "5", "0"}
	for i, p := range policies {
		h := newHarness(t, dir)
		h.s = New(Config{BaseDir: dir, Stdout: &h.out, Stderr: &h.out, Failed: p})
		h.want("f = ||: 0\n", OK, "", "")
		h.want("for true:\n    import \"a/x\" as m\n    f = ||: m::V()\n    1/0!\n", Runtime, "", "division by zero")
		h.want("import \"b/x\" as m\n", OK, "", "")
		h.want("n: Int = f()\nprint(n)\n", OK, want[i], "")
	}
}

// BenchmarkFailedStatement is the cost of an input that fails as bindings grow.
func BenchmarkFailedStatement(b *testing.B) {
	for _, n := range []int{0, 100, 1000, 10000} {
		var src strings.Builder
		src.WriteString("x = 0\n")
		for i := range n {
			fmt.Fprintf(&src, "v%d = 1\n", i)
		}
		for i, p := range policies {
			if p != eval.FailedRestores && p != eval.FailedIsolates {
				continue
			}
			b.Run(fmt.Sprintf("%d/%s", n, []string{"", "restores", "", "isolates"}[i]), func(b *testing.B) {
				s := New(Config{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &strings.Builder{}, Failed: p})
				if o := s.Eval(parser.ParseFile("<a>", src.String())); o.Stage != OK {
					b.Fatal(o.Err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if o := s.Eval(parser.ParseFile("<b>", "for true:\n    x = 1\n    1/0!\n")); o.Stage != Runtime {
						b.Fatal(o.Stage)
					}
				}
			})
		}
	}
}
