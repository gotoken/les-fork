package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"les/pkg/eval"
	"les/pkg/parser"
)

// Cases found by review.

const (
	indexableA = "interface I:\n    A(): Int\ndef h(d: Indexable[Int, I]): Int:\n    1\n"
	indexableB = "interface I:\n    B(): Int\ndef h(d: Indexable[Int, I]): Int:\n    d[0].B()\n"
	boxA       = "def f():\n    interface I:\n        A(): Int\n    x: Box[I] | Nil = nil\n    1\n"
	boxB       = "def g():\n    interface I:\n        B(): Int\n    struct S:\n        def B() -> Int: 2\n    x: Box[I] = Box[I](S())\n    x.v.B()\nprint(g())\n"
)

// An interface of a rejected input is not found again by a later input.
func TestRejectedInterfaceDoesNotStay(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir)
	h.want(indexableA+"bad: Int = \"s\"\n", Type, "", "type mismatch")
	h.want(indexableB, OK, "", "")
	h.want("struct Box[T]:\n    v: T\n", OK, "", "")
	h.want(boxA+"bad: Int = \"s\"\n", Type, "", "type mismatch")
	h.want(boxB, OK, "2", "")

	// Built-in generic interfaces are shared by all sessions.
	newHarness(t, dir).want(indexableA, OK, "", "")
	newHarness(t, dir).want(indexableB, OK, "", "")
}

func TestConcurrentSessions(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := New(Config{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &strings.Builder{}})
			for i := range 20 {
				src := indexableA
				if g%2 == 1 {
					src = indexableB
				}
				src += fmt.Sprintf("x%d = (1, 2)\nprint(x%d.Map(|a|: a + 1))\nr%d: Comparable | Nil = nil\n", i, i, i)
				if o := s.Eval(parser.ParseFile("<a>", src)); i == 0 && o.Stage != OK {
					t.Errorf("stage %d: %v", o.Stage, o.Err)
				}
			}
		}()
	}
	wg.Wait()
}

// countingReader records how much program input was taken.
type countingReader struct {
	r     *strings.Reader
	bytes int
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.bytes += n
	return n, err
}

// A name first bound by the statement that failed is not bound afterwards, so a
// later binding of it is lazy again.
func TestFailedStatementLeavesNoName(t *testing.T) {
	for _, first := range []string{
		"if true:\n    q = 5\n    1/0!\n",
		"if true:\n    1/0!\n",
	} {
		in := &countingReader{r: strings.NewReader("answer\n")}
		var out strings.Builder
		s := New(Config{Stdin: in, Stdout: &out, Stderr: &out})
		eval := func(src string, stage Stage) {
			t.Helper()
			if o := s.Eval(parser.ParseFile("<a>", src)); o.Stage != stage {
				t.Errorf("%q: stage %d, %v", src, o.Stage, o.Err)
			}
		}
		eval(first, Runtime)
		if _, ok := s.Lookup("q"); ok {
			t.Errorf("%q: q stays bound", first)
		}
		eval("q = gets()\n", OK)
		eval("print \"prompt> \"\n", OK)
		if in.bytes != 0 {
			t.Errorf("%q: input read before it was needed", first)
		}
		eval("print q\n", OK)
		if out.String() != "prompt> answer" {
			t.Errorf("%q: output %q", first, out.String())
		}
	}
}

func TestFailedStatementKeepsOtherNames(t *testing.T) {
	h := newHarness(t, t.TempDir())
	// Earlier statements and assignments to existing names stay; new names of
	// the failed statement go, whether it failed or called exit.
	h.want("a = 1\nb = 2\nif true:\n    a = 10\n    c = 3\n    1/0!\n", Runtime, "", "division by zero")
	h.want("print(a, b)\n", OK, "102", "")
	h.want("print(c)\n", Runtime, "", "undefined identifier: c")
	h.want("if true:\n    d = 4\n    exit(0)\n", Exit, "", "exit")
	h.want("print(d)\n", Runtime, "", "undefined identifier: d")

	// A value keeps what it took from a name that is gone.
	h.want("x = (0, 0)\nif true:\n    q = 5\n    x = (q, q + 1)\n    1/0!\n", Runtime, "", "division by zero")
	h.want("print(x)\n", OK, "(5, 6)", "")
	// Gap: a closure looks the name up when it is called.
	h.want("f = ||: 0\nif true:\n    r = 5\n    f = ||: r\n    1/0!\n", Runtime, "", "division by zero")
	h.want("print(f())\n", Runtime, "", "undefined identifier: r")
	h.want("r = \"s\"\nprint(f())\n", OK, "s", "")
}

func TestFailedStatementLeavesNoModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte("print(\"load;\")\ndef V(): 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, dir)
	h.want("if true:\n    import m\n    1/0!\n", Runtime, "load;", "division by zero")
	h.want("print(m::V())\n", Type, "", "not imported")
	// The module was run; importing it again does not run it again.
	h.want("import m\nprint(m::V())\n", OK, "1", "")
	// An import that completed stays.
	h.want("import m as n\nprint(1/0)\n", Runtime, "", "division by zero")
	h.want("print(n::V())\n", OK, "1", "")
}

func TestPeekStringIsBounded(t *testing.T) {
	var v eval.Value = eval.StringValue("x")
	for range 7 {
		tup := &eval.TupleValue{}
		for range 10 {
			tup.Elements = append(tup.Elements, v)
		}
		v = tup
	}
	for _, c := range []struct {
		v   eval.Value
		max int
	}{
		{v, 0},
		{eval.StringValue(strings.Repeat("é", 1<<22)), 0},
		{eval.BytesValue(strings.Repeat("a", 1<<22)), 0},
		{v, 5},
	} {
		got := eval.PeekString(c.v, eval.PeekOptions{MaxBytes: c.max})
		max := c.max
		if max == 0 {
			max = 4096
		}
		if len(got) > max+len("<truncated>") || !strings.HasSuffix(got, "<truncated>") || !utf8.ValidString(got) {
			t.Errorf("max %d: %d bytes: %.40q ... %q", c.max, len(got), got, got[len(got)-20:])
		}
	}
	if got := eval.PeekString(eval.StringValue("ab"), eval.PeekOptions{MaxBytes: 4}); got != `"ab"` {
		t.Errorf("got %q", got)
	}
}

// Gap: an import in a function body runs after checking, so a rewritten module
// is checked in one version and run in another.
func TestImportInFunctionDiverges(t *testing.T) {
	dir := t.TempDir()
	write := func(src string) {
		if err := os.WriteFile(filepath.Join(dir, "lz.les"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("def Val(): Int:\n    return 1\n")
	h := newHarness(t, dir)
	h.want("def f(): Int:\n    import lz\n    return lz::Val()\n", OK, "", "")
	write("def Val(): String:\n    return \"str\"\n")
	h.want("n: Int = f()\n", OK, "", "")
	h.want("n\n", OK, "", "")
	h.want("print(n + 1)\n", Runtime, "", "unsupported binary operation str + 1")
}

// A runtime error that a user Writer turns into an Error value lets the program
// go on to force the same thunk again. The command line reports a blackhole the
// second time and does not repeat the effect; a session runs it again.
func TestFailedThunkForcedTwice(t *testing.T) {
	h := newHarness(t, t.TempDir())
	o, out := h.eval(`import bufio
def eff(): Int:
    print "EFF;"
    1 / 0
x = eff()
struct W:
    def Write(self, b: Bytes) -> Int | Error:
        q = x + 1
        q!
    def Flush(self) -> () | Error:
        ()
w = bufio::Writer(W())
_ = w.WriteString("abc")!
r = w.Flush()!
w2 = bufio::Writer(W())
_ = w2.WriteString("abc")!
print w2.Flush()!
`)
	if o.Stage != OK || strings.Count(out, "EFF;") != 2 || strings.Contains(out, "blackhole") {
		t.Errorf("stage %d, output %q", o.Stage, out)
	}
}

// A failed statement that imports over existing module names leaves them as
// they were: the alias and the module's own name, after an error or exit.
func TestFailedStatementRestoresModules(t *testing.T) {
	for _, c := range []struct {
		end   string
		stage Stage
		msg   string
	}{
		{"1/0!", Runtime, "division by zero"},
		{"exit(0)", Exit, "exit"},
	} {
		dir := t.TempDir()
		for sub, src := range map[string]string{"a": "def V(): Int:\n    return 1\n", "b": "def V(): String:\n    return \"b\"\n"} {
			if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, sub, "x.les"), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		h := newHarness(t, dir)
		h.want("import \"a/x\" as m\nk = 1\n", OK, "", "")
		// The second import registers "m" and "x" again within the statement.
		h.want("if true:\n    k = 2\n    import \"b/x\" as m\n    import \"b/x\" as m\n    "+c.end+"\n", c.stage, "", c.msg)
		h.want("n: Int = m::V()\nprint(n + 1, x::V(), k)\n", OK, "212", "")
		// A completed statement keeps what it replaced.
		h.want("import \"b/x\" as m\n", OK, "", "")
		h.want("print(m::V(), x::V())\n", OK, "bb", "")
	}
}
