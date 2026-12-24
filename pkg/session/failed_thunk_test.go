package session

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"les/pkg/eval"
	"les/pkg/parser"
)

type thunkHost struct {
	t   *testing.T
	s   *Session
	out strings.Builder
	n   int
}

func newThunkHost(t *testing.T, p FailedThunk, input string) *thunkHost {
	h := &thunkHost{t: t}
	h.s = New(Config{Stdin: strings.NewReader(input), Stdout: &h.out, Stderr: &h.out, FailedThunk: p})
	return h
}

// run evaluates the next input and returns its outcome and what it printed.
func (h *thunkHost) run(src string) (Outcome, string) {
	h.n++
	h.out.Reset()
	o := h.s.Eval(parser.ParseFileRanges(fmt.Sprintf("<repl:%d>", h.n), src+"\n"))
	return o, h.out.String()
}

// shows is what a run gives: the output, and the error or the value.
func (h *thunkHost) shows(src string) string {
	h.t.Helper()
	o, out := h.run(src)
	switch {
	case o.Err != nil:
		return out + " ! " + strings.TrimPrefix(o.Err.Error(), "runtime error in thunk: ")
	case o.Value != nil:
		return out + " = " + eval.PeekString(o.Value, eval.PeekOptions{Exprs: true})
	}
	return out
}

func (h *thunkHost) want(src, want string) {
	h.t.Helper()
	if got := h.shows(src); got != want {
		h.t.Errorf("%q: %q, want %q", src, got, want)
	}
}

func (h *thunkHost) observe(name string) string {
	h.t.Helper()
	r, ok := h.s.Observe(name)
	if !ok {
		h.t.Fatalf("%s is not bound", name)
	}
	v, err := h.s.Inspect(r, eval.PeekOptions{})
	if err != nil {
		h.t.Fatal(err)
	}
	return v.Text
}

// How often the effects of a failing value happen, per policy.
func TestFailedThunkEffects(t *testing.T) {
	const program = "def eff() -> Int:\n    a = gets()!\n    print a\n    1 / 0\nx = (eff(), 0)\ny = x[0] + 1"
	const (
		zero  = " ! <repl:1>:4: division by zero at col 5"
		cycle = " ! <repl:1>:5: blackhole: circular reference detected in lazy thunk at col 9"
	)
	for _, c := range []struct {
		name                string
		policy              FailedThunk
		observed, second, y string
		last                string
	}{
		{"keeps mark", FailedThunkKeepsMark, "(<thunk: eff()>, 0)", cycle, cycle, "B"},
		{"remembers", FailedThunkRemembers, "(<error: <repl:1>:4: division by zero at col 5>, 0)", zero, zero, "B"},
		{"retries", FailedThunkRetries, "(<thunk: eff()>, 0)", "B" + zero, "C" + zero, "D"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newThunkHost(t, c.policy, "A\nB\nC\nD\n")
			if o, _ := h.run(program); o.Stage != OK {
				t.Fatal(o.Err)
			}
			h.want("x", " = (<thunk: eff()>, 0)")
			h.want("x[0]!", "A"+zero)
			if got := h.observe("x"); got != c.observed {
				t.Errorf("observed %s, want %s", got, c.observed)
			}
			h.want("x[0]!", c.second)
			h.want("y", c.y)
			h.want("print gets()", c.last+" = ()")
		})
	}
}

func TestRememberedCycle(t *testing.T) {
	h := newThunkHost(t, FailedThunkRemembers, "")
	h.run("a = b + 1\nb = a + 1")
	const cycle = " ! <repl:1>:1: blackhole: circular reference detected in lazy thunk at col 7"
	h.want("a", cycle)
	h.want("a", cycle)
	h.run("b = 5")
	h.want("a", cycle)
	h.run("a = b + 1")
	h.want("a", " = 6")

	h = newThunkHost(t, FailedThunkRemembers, "")
	h.run("a = b + 1")
	h.run("b = 2")
	h.want("a", " = 3")
}

func TestRememberedDepth(t *testing.T) {
	h := newThunkHost(t, FailedThunkRemembers, "")
	h.run("def deep(n: Int) -> Int:\n    if n == 0:\n        return 0\n    return deep(n - 1)\nx = (deep(5000), 0)")
	first := h.shows("x[0]!")
	if !strings.Contains(first, "maximum call depth exceeded (4096)") {
		t.Errorf("%.200s", first)
	}
	h.want("x[0]!", first)
}

// A line that is not UTF-8 is consumed and its failure remembered.
func TestRememberedInputFailure(t *testing.T) {
	h := newThunkHost(t, FailedThunkRemembers, "\xff\nB\n")
	h.run("s = gets()")
	first := h.shows("s")
	if first != " ! invalid UTF-8 byte sequence in bufio.Reader.ReadLine()" {
		t.Errorf("%q", first)
	}
	h.want("s", first)
	h.want("print gets()", "B = ()")
}

func TestExitIsNotRemembered(t *testing.T) {
	h := newThunkHost(t, FailedThunkRemembers, "")
	h.run("def quit() -> Int:\n    exit(3)\n    1\nx = (quit(), 0)")
	h.run("x")
	for range 2 {
		o, _ := h.run("x[0]!")
		var exit *eval.ExitError
		if o.Stage != Exit || !errors.As(o.Err, &exit) || exit.Code != 3 {
			t.Errorf("stage %d, %v", o.Stage, o.Err)
		}
		if got := h.observe("x"); got != "(<thunk: quit()>, 0)" {
			t.Error(got)
		}
	}
}

func TestInterruptIsNotRemembered(t *testing.T) {
	h := newThunkHost(t, FailedThunkRemembers, "")
	h.run("def spin() -> Int:\n    for true:\n        0\n    return 1\nx = (spin(), 0)")
	h.run("x")
	for range 2 {
		timer := time.AfterFunc(100*time.Millisecond, h.s.Interrupt)
		o, _ := h.run("x[0]!")
		timer.Stop()
		if o.Stage != Exit {
			t.Fatalf("stage %d, %v", o.Stage, o.Err)
		}
		if got := h.observe("x"); got != "(<thunk: spin()>, 0)" {
			t.Error(got)
		}
	}
}

// A failure for a name that was not defined yet stays after it is defined.
func TestRememberedUndefinedName(t *testing.T) {
	h := newThunkHost(t, FailedThunkRemembers, "")
	h.run("def noisy() -> Int:\n    print \"effect\"\n    return later()\nx = (noisy(), 0)")
	first := h.shows("x[0]!")
	if !strings.HasPrefix(first, "effect ! ") || !strings.Contains(first, "undefined identifier: later") {
		t.Fatalf("%q", first)
	}
	h.run("def later() -> Int:\n    return 41")
	h.want("x[0]!", strings.TrimPrefix(first, "effect"))
	h.run("x = (noisy(), 0)")
	h.want("x[0]!", "effect = 41")
}

// A failure that passes a long chain of thunks is remembered by each of them.
func TestRememberedLongChain(t *testing.T) {
	const n = 10_000
	var src strings.Builder
	src.WriteString("v0 = 1 / 0\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&src, "v%d = v%d + 1\n", i, i-1)
	}
	h := newThunkHost(t, FailedThunkRemembers, "")
	if o, _ := h.run(strings.TrimSuffix(src.String(), "\n")); o.Stage != OK {
		t.Fatal(o.Err)
	}
	first := h.shows(fmt.Sprintf("v%d", n-1))
	if first != " ! <repl:1>:1: division by zero at col 8" {
		t.Fatalf("%.300q", first)
	}
	for i := range n {
		if got := h.observe(fmt.Sprintf("v%d", i)); got != "<error: <repl:1>:1: division by zero at col 8>" {
			t.Fatalf("v%d: %.300q", i, got)
		}
	}
}

// return and break that pass through a thunk are not failures of the thunk.
// Panics of the interpreter itself cannot be caused by a program; see the tests
// of package eval.
func TestSignalsPassingThunksAreNotRemembered(t *testing.T) {
	const mk = "def mk(&blk):\n    blk\n"

	h := newThunkHost(t, FailedThunkRemembers, "")
	h.want(mk+"def g() -> Int:\n    k = mk() do |a|:\n        return 7\n    t = (k(1), 0)\n    v = t[0]!\n    return 1\nprint(g())", "7 = ()")

	h = newThunkHost(t, FailedThunkRemembers, "")
	h.want(mk+"t = (0, 0)\nfor true:\n    k = mk() do |a|:\n        break\n    t = (k(1), 0)\n    v = t[0]!\n    print(\"not reached\")\nprint(\"after\")", "after = ()")
	// The thunk outlives the loop. Demanding it again runs the block again,
	// which now has no loop to leave.
	for range 2 {
		if got := h.observe("t"); got != "(<thunk: k(1)>, 0)" {
			t.Error(got)
		}
		h.want("t[0]!", " ! <repl:1>:6: break outside of closure at col 9")
	}
}

// A cycle that a user Writer turns into an Error value is remembered even though
// the thunk that it went through gets a value afterwards.
func TestRememberedCycleOutlivesItsCause(t *testing.T) {
	h := newThunkHost(t, FailedThunkRemembers, "")
	o, out := h.run(`import bufio
struct W:
    def Write(self, b: Bytes) -> Int | Error:
        q = later + 1
        q!
    def Flush(self) -> () | Error:
        ()
def seven() -> Int:
    w = bufio::Writer(W())
    _ = w.WriteString("abc")!
    print w.Flush()!
    7
a = (seven(), 0)
later = a[0] + 1`)
	if o.Stage != OK {
		t.Fatal(o.Err, out)
	}
	o, out = h.run("v = a[0]!\nv")
	if o.Stage != OK || !strings.Contains(out, "blackhole") {
		t.Fatalf("stage %d, %v, %q", o.Stage, o.Err, out)
	}
	h.want("a[0]!", " = 7")
	got := h.shows("later")
	if !strings.Contains(got, "blackhole") {
		t.Errorf("%q", got)
	}
	h.run("later = a[0] + 1")
	h.want("later", " = 8")
}
