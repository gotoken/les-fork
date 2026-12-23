package replapi

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"testing"

	"les/pkg/eval"
)

func peek(t *testing.T, p *Persistent, name string) eval.Value {
	t.Helper()
	v, res := p.Peek(name)
	if v == nil {
		t.Fatalf("peek %s: %s %v", name, res.Stage, res.Err)
	}
	return v
}

func pending(v eval.Value) bool {
	_, done := eval.PeekEvaluated(v)
	return !done
}

// recovered returns what f panicked with, or "".
func recovered(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

func shows(t *testing.T, v eval.Value, want string) {
	t.Helper()
	got := Display(v, Limits{})
	t.Logf("Display: %s", got)
	if got != want {
		t.Errorf("Display = %q, want %q", got, want)
	}
}

// E9: showing lazy values.
func TestE9Display(t *testing.T) {
	t.Run("tuple", func(t *testing.T) {
		p := NewPersistent(Options{})
		// gap: a declaration yields () and there is no accessor for bindings.
		r := ok(t, p, "x = (1, 1 / 0)\n", "")
		shows(t, r.Value, "()")
		x := peek(t, p, "x")
		equal(t, "pending", pending(x), true)
		shows(t, x, "<thunk (Int, Int) at 1:5>")
		equal(t, "String does not force a thunk", x.(*eval.Thunk).Value.String(), "<thunk>")

		r = ok(t, p, "x[0]\n", "")
		shows(t, r.Value, "1")
		// Indexing is a demand on the binding, not on the other element.
		shows(t, x, "(1, <thunk Int at 1:11>)")
		// A bare x[1] hands back the element without forcing it.
		r = ok(t, p, "x[1]\n", "")
		shows(t, r.Value, "<thunk Int at 1:11>")
		step(t, p, `print x[1], "\n"`+"\n", StageRuntime, "", "division by zero")
		ok(t, p, `print x[0], "\n"`+"\n", "1\n")
		// gap: see E12.
		step(t, p, `print x[1], "\n"`+"\n", StageRuntime, "", "blackhole")
		shows(t, peek(t, p, "x"), "(1, <thunk evaluating Int at 1:11>)")
	})
	t.Run("gap_bare_name_forces", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "def eff():\n    print \"EFF;\"\n    7\n", "")
		ok(t, p, "v = eff()\n", "")
		equal(t, "pending", pending(peek(t, p, "v")), true)
		ok(t, p, "v\n", "EFF;") // typing the name is a demand
		equal(t, "pending", pending(peek(t, p, "v")), false)
		ok(t, p, "def zero(): print \"CALLED;\"\n", "")
		ok(t, p, "zero\n", "CALLED;") // and calls a function
		ok(t, p, "(zero,)\n", "")
	})
	t.Run("gap_String_and_InspectValue_force", func(t *testing.T) {
		for name, show := range map[string]func(eval.Value) string{
			"String":       func(v eval.Value) string { return v.String() },
			"InspectValue": eval.InspectValue,
		} {
			p := NewPersistent(Options{})
			ok(t, p, "x = (1, 1 / 0)\n", "")
			r := ok(t, p, "x\n", "")
			tuple, done := eval.PeekEvaluated(r.Value)
			equal(t, "evaluated", done, true)
			msg := recovered(func() { _ = show(tuple) })
			t.Logf("%s panics: %s", name, msg)
			equal(t, name, strings.Contains(msg, "division by zero"), true)
			// The display poisoned the element for the program.
			step(t, p, `print x[1], "\n"`+"\n", StageRuntime, "", "blackhole")
		}
	})
	t.Run("containers", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "a = 1 + 2\n", "")
		ok(t, p, "d = {\"k\": 1 + 2, \"b\": \"s\"}\n", "")
		r := ok(t, p, "d\n", "")
		shows(t, r.Value, `{"b": "s", "k": <thunk Int at 1:13>}`)
		ok(t, p, "ns = (1, 2, ...)\n", "")
		r = ok(t, p, "ns\n", "")
		shows(t, r.Value, "(1, 2, ...)")
		ok(t, p, "t = (1, (2, 1 + 2))\n", "")
		r = ok(t, p, "t\n", "")
		shows(t, r.Value, "(1, <thunk (Int, Int) at 1:9>)")
		ok(t, p, "f = |v: Int|: v\n", "")
		shows(t, peek(t, p, "f"), "<thunk (Int) -> Int at 1:5>")
		ok(t, p, "f(1)\n", "")
		shows(t, peek(t, p, "f"), "<function>")

		wide := &eval.TupleValue{}
		for i := range 20 {
			wide.Elements = append(wide.Elements, eval.NewIntValue(int64(i)))
		}
		equal(t, "width", Display(wide, Limits{Width: 3}), "(0, 1, 2, <more>)")
		self := &eval.TupleValue{}
		self.Elements = []eval.Value{self}
		shows(t, self, "(<cycle>,)")
		equal(t, "depth", Display(&eval.TupleValue{Elements: []eval.Value{wide}}, Limits{Depth: 1}), "(<deep>,)")
	})
	t.Run("self_reference", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "struct N:\n    next: N | Nil\n", "")
		ok(t, p, "n = N(n)\n", "")
		r := ok(t, p, "n\n", "")
		shows(t, r.Value, "N(next: <cycle>)")
		// gap: a self-referential stream cannot be built at all, so there is
		// nothing to show (batch mode fails the same way).
		ok(t, p, "cyc: (Int, ...) = (1, ...cyc)\n", "")
		step(t, p, "cyc\n", StageRuntime, "", "blackhole")
		step(t, p, "def nat(n: Int) -> (Int, ...): (n, ...nat(n + 1))\nnat(0)[1]!\n", StageRuntime, "", "maximum call depth exceeded")
	})
	t.Run("gap_user_Inspect", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "struct Sh:\n    v: Int\n    def Inspect():\n        print \"INSPECT;\"\n        \"custom\"\n", "")
		ok(t, p, "o = Sh(1 + 1)\n", "")
		r := ok(t, p, "o\n", "")
		shows(t, r.Value, "Sh(v: <thunk Int at 1:10>)")
		equal(t, "Display runs nothing", p.PendingOutput(), "")
		obj, _ := eval.PeekEvaluated(r.Value)
		// String and InspectValue run user code, and its output lands in the
		// session's stdout outside any input, where the next input drops it.
		equal(t, "String", obj.String(), "custom")
		equal(t, "side effect", p.PendingOutput(), "INSPECT;")
		equal(t, "InspectValue", eval.InspectValue(obj), "custom")
		equal(t, "side effects", p.PendingOutput(), "INSPECT;INSPECT;")
		ok(t, p, "1\n", "")
	})
	t.Run("display_changes_nothing", func(t *testing.T) {
		inputs := []string{
			"def eff(n: Int):\n    print \"eff\", n, \";\"\n    n\n",
			"x = (eff(1), 1 / 0)\n",
			"d = {\"k\": eff(2)}\n",
			"y = eff(3)\n",
			"print x[0], \"\\n\"\n",
			"print x[1], \"\\n\"\n",
			"print d[\"k\"], y, \"\\n\"\n",
			"print x[0], y, \"\\n\"\n",
		}
		run := func(display bool) (trace []string) {
			p := NewPersistent(Options{})
			for _, in := range inputs {
				r := p.Eval(in)
				trace = append(trace, r.Stage+":"+r.Output)
				if display {
					_ = Display(r.Value, Limits{})
					for _, name := range []string{"x", "d", "y"} {
						if v, pr := p.Peek(name); pr.Stage == StageOK {
							_ = Display(v, Limits{})
						}
					}
				}
			}
			return trace
		}
		plain := run(false)
		t.Log(plain)
		equal(t, "traces", run(true), plain)
		equal(t, "has output", strings.Contains(strings.Join(plain, ""), "eff2;eff3;23"), true)
	})
}

// E10: explicit demand.
func TestE10Force(t *testing.T) {
	p := NewPersistent(Options{})
	ok(t, p, "def eff():\n    print \"EFF;\"\n    7\n", "")
	ok(t, p, "v = eff()\n", "")
	ok(t, p, "w = (v, v)\n", "")
	ok(t, p, `print v!, "\n"`+"\n", "EFF;7\n")
	// One shared thunk, evaluated once.
	ok(t, p, `print w, " ", force v, "\n"`+"\n", "(7, 7) 7\n")
	ok(t, p, "a = eff()!\n", "EFF;")
	ok(t, p, "b = force eff()\n", "EFF;")
	ok(t, p, "c = eff()\n", "")
	r := ok(t, p, "c!\n", "EFF;")
	equal(t, "value", r.Value.String(), "7")
	ok(t, p, "force c\n", "")

	// R forgets that anything was forced and repeats the effects.
	rp := NewReplay(Options{})
	ok(t, rp, "def eff():\n    print \"EFF;\"\n    7\nv = eff()\n", "")
	ok(t, rp, `print v!, "\n"`+"\n", "EFF;7\n")
	ok(t, rp, `print "next\n"`+"\n", "EFF;7\nnext\n")
}

type countingReader struct {
	r     io.Reader
	one   bool // hand out at most one byte per call
	bytes int
}

func (c *countingReader) Read(b []byte) (int, error) {
	if c.one && len(b) > 1 {
		b = b[:1]
	}
	n, err := c.r.Read(b)
	c.bytes += n
	return n, err
}

// E11: I/O thunks and when input is consumed.
func TestE11InputThunks(t *testing.T) {
	const input = "alpha\nbeta\n"
	src := func() *countingReader { return &countingReader{r: strings.NewReader(input)} }

	t.Run("demand", func(t *testing.T) {
		in := src()
		p := NewPersistent(Options{Input: in})
		ok(t, p, "line = gets()\n", "")
		shows(t, peek(t, p, "line"), "<thunk String | Nil at 1:12>")
		equal(t, "consumed after bind and display", in.bytes, 0)
		ok(t, p, "pair = (line, gets())\n", "")
		equal(t, "consumed", in.bytes, 0)
		ok(t, p, "line\n", "") // the bare name reads
		equal(t, "consumed", in.bytes, len(input))
		ok(t, p, `print line, "|", line, "\n"`+"\n", "alpha|alpha\n")
		shows(t, peek(t, p, "line"), `"alpha"`)
		r := ok(t, p, "pair\n", "")
		shows(t, r.Value, `("alpha", <thunk String | Nil at 1:19>)`)
		ok(t, p, "print pair[1]\n", "beta")
	})
	t.Run("print_is_lazy_too", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "p = print \"P!\"\n", "")
		ok(t, p, "q = (print(\"Q!\"),)\n", "")
		ok(t, p, "p\n", "P!")
		ok(t, p, "p\n", "")
	})
	t.Run("shared_reader", func(t *testing.T) {
		for _, c := range []struct {
			name string
			wrap func(*countingReader) io.Reader
			rest string // what the host can still read after one gets()
		}{
			// gap: read-ahead swallows the host's own input.
			{"gap_plain_reader", func(r *countingReader) io.Reader { return r }, ""},
			{"gap_small_bufio", func(r *countingReader) io.Reader { return bufio.NewReaderSize(r, 64) }, ""},
			// bufio.NewReader returns a large enough *bufio.Reader as is.
			{"bufio", func(r *countingReader) io.Reader { return bufio.NewReader(r) }, "beta\n"},
			{"one_byte_reads", func(r *countingReader) io.Reader { r.one = true; return r }, "beta\n"},
		} {
			t.Run(c.name, func(t *testing.T) {
				in := c.wrap(src())
				p := NewPersistent(Options{Input: in})
				ok(t, p, "line = gets()\nprint line\n", "alpha")
				rest, err := io.ReadAll(in)
				if err != nil {
					t.Fatal(err)
				}
				equal(t, "left for the host", string(rest), c.rest)
			})
		}
	})
	t.Run("gap_replay_rereads", func(t *testing.T) {
		r := NewReplay(Options{})
		r.NewInput = func() io.Reader { return strings.NewReader(input) }
		ok(t, r, "a = gets()\nprint a, \";\"\n", "alpha;")
		ok(t, r, "b = gets()\nprint b, \";\"\n", "alpha;beta;")
		// With one stream shared by all re-runs, earlier inputs eat new data.
		shared := &countingReader{r: strings.NewReader(input), one: true}
		r = NewReplay(Options{})
		r.NewInput = func() io.Reader { return shared }
		ok(t, r, "a = gets()\nprint a, \";\"\n", "alpha;")
		ok(t, r, `print "x;"`+"\n", "beta;x;")
	})
	t.Run("gap_replay_nondeterminism", func(t *testing.T) {
		r := NewReplay(Options{})
		first := r.Eval("import rand\nimport time\nprint rand::Number(1000000000), \" \", time::UnixNano(), \"\\n\"\n")
		second := r.Eval("print \"\"\n")
		t.Logf("%q then %q", first.Output, second.Output)
		equal(t, "stages", []string{first.Stage, second.Stage}, []string{StageOK, StageOK})
		equal(t, "same values", first.Output == second.Output, false)
	})
}

// E12: forcing a thunk again after it failed.
func TestE12FailedThunk(t *testing.T) {
	t.Run("gap_second_force_reports_blackhole", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "x = 1 / 0\n", "")
		th := peek(t, p, "x").(*eval.Thunk).Value.(*eval.Thunk)
		equal(t, "before", th.Evaluating, false)
		step(t, p, `print x, "\n"`+"\n", StageRuntime, "", "division by zero")
		equal(t, "after failure", []bool{th.Evaluating, th.Evaluated}, []bool{true, false})
		step(t, p, `print x, "\n"`+"\n", StageRuntime, "", "blackhole: circular reference detected")
		// Resetting the public field brings the first message back.
		th.Evaluating = false
		step(t, p, `print x, "\n"`+"\n", StageRuntime, "", "division by zero")
	})
	t.Run("gap_resetting_the_bound_thunk_is_not_enough", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "def mk(v: Int) -> () -> Int: ||: v\n", "")
		ok(t, p, "h = mk(1 / 0)\nx = h() + 1\n", "")
		th := peek(t, p, "x").(*eval.Thunk).Value.(*eval.Thunk)
		step(t, p, "print x\n", StageRuntime, "", "division by zero")
		th.Evaluating = false
		step(t, p, "print x\n", StageRuntime, "", "blackhole")
		// The argument thunk is inside the closure. It can be reached through
		// exported fields only by knowing the name "v"; bindings cannot be
		// enumerated.
		fn, _ := eval.PeekEvaluated(peek(t, p, "h"))
		v, found := fn.(*eval.Closure).Env.Get("v")
		equal(t, "found v", found, true)
		inner := v.(*eval.Thunk)
		equal(t, "inner evaluating", inner.Evaluating, true)
		inner.Evaluating, th.Evaluating = false, false
		step(t, p, "print x\n", StageRuntime, "", "division by zero")
	})
	t.Run("gap_reset_repeats_effects", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "def bad() -> Int:\n    print \"EFF;\"\n    1 / 0\n", "")
		ok(t, p, "x = bad()\n", "")
		th := peek(t, p, "x").(*eval.Thunk).Value.(*eval.Thunk)
		step(t, p, "print x\n", StageRuntime, "EFF;", "division by zero")
		th.Evaluating = false
		step(t, p, "print x\n", StageRuntime, "EFF;", "division by zero")
	})
}

// E13: positions of failures that originate in earlier inputs.
func TestE13Positions(t *testing.T) {
	dir := t.TempDir()
	lib := writeFile(t, dir, "lib.les", "module lib\n\ndef Div(a: Int) -> Int:\n    a / 0\n\ndef Lazy(a: Int) -> (Int, Int): (a, a / 0)\n")
	p := NewPersistent(Options{BaseDir: dir})
	ok(t, p, "import lib\ndef f(a: Int) -> Int:\n    a / 0\n", "")
	ok(t, p, "t = (1, 2 / 0)\n", "")
	ok(t, p, "struct S:\n    v: Int\n    def M() -> Int:\n        @v / 0\n", "")
	ok(t, p, "pad = 1\nlazy = 10 / 0\n", "")
	fail := func(src, want string) {
		t.Helper()
		r := p.Eval(src)
		got := fmt.Sprint(r.Err)
		t.Logf("%q -> %s", src, got)
		equal(t, src, got, want)
	}
	// gap: line and column are those of the defining input, but the file name
	// is that of the input being run.
	fail("print f(1)\n", "<repl:5>:3: division by zero at col 5")     // defined in <repl:1>
	fail("print t[1]\n", "<repl:6>:1: division by zero at col 11")    // <repl:2>
	fail("print S(1).M()\n", "<repl:7>:4: division by zero at col 9") // <repl:3>
	fail("print lazy\n", "<repl:8>:2: division by zero at col 11")    // <repl:4>
	fail("def app(g: (Int) -> Int): g(1)\nprint app(f)\n", "<repl:9>:3: division by zero at col 5")
	// Module functions keep their own file.
	fail("print lib::Div(1)\n", lib+":4: division by zero at col 5")
	fail("print lib::Lazy(1)[1]\n", lib+":6: division by zero at col 39")
	// Type errors are always reported in the input being checked, even when
	// they concern an earlier definition.
	fail(`f("s")`+"\n", "<repl:12>:1: type mismatch in argument 1: expected Int, got String at col 3")
}
