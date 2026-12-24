// Package headless drives a session as a host without a terminal does: the
// streams of the program are buffers, and what the host learns is kept apart.
package headless

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"les/pkg/eval"
	"les/pkg/parser"
	"les/pkg/session"
)

type countingReader struct {
	r     io.Reader
	bytes int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.bytes += n
	return n, err
}

type host struct {
	t           *testing.T
	s           *session.Session
	in          *countingReader
	out, errOut bytes.Buffer
	log         []string // what the host side was told
	n           int
}

func newHost(t *testing.T, input string) *host {
	h := &host{t: t, in: &countingReader{r: strings.NewReader(input)}}
	h.s = session.New(session.Config{BaseDir: t.TempDir(), Stdin: h.in, Stdout: &h.out, Stderr: &h.errOut})
	return h
}

var stageNames = []string{"Syntax", "Type", "Runtime", "Exit", "OK"}

// input evaluates src as the input called name.
func (h *host) input(name, src string, stage session.Stage) session.Outcome {
	h.t.Helper()
	o := h.s.Eval(parser.ParseFileRanges(name, src+"\n"))
	h.log = append(h.log, stageNames[o.Stage])
	if o.Stage != stage {
		h.t.Fatalf("%q: %s, %v", src, stageNames[o.Stage], o.Err)
	}
	return o
}

func (h *host) eval(src string, stage session.Stage) session.Outcome {
	h.t.Helper()
	h.n++
	return h.input(fmt.Sprintf("<repl:%d>", h.n), src, stage)
}

func (h *host) observe(name string) session.Ref {
	h.t.Helper()
	r, ok := h.s.Observe(name)
	if !ok {
		h.t.Fatalf("%s is not bound", name)
	}
	if again, _ := h.s.Observe(name); again != r {
		h.t.Errorf("%s: another reference at the same stop", name)
	}
	return r
}

// inspect asks three times about r and expects the same answer each time.
func (h *host) inspect(r session.Ref, state eval.State, text string) session.View {
	h.t.Helper()
	var v session.View
	for range 3 {
		var err error
		v, err = h.s.Inspect(r, eval.PeekOptions{})
		if err != nil || v.State != state || v.Text != text || (v.Pending != nil) != (state == eval.Pending) {
			h.t.Errorf("inspect: %d %q %v, want %d %q", v.State, v.Text, err, state, text)
		}
		h.log = append(h.log, v.Text)
	}
	return v
}

func (h *host) stale(r session.Ref) {
	h.t.Helper()
	if v, err := h.s.Inspect(r, eval.PeekOptions{}); !errors.Is(err, session.ErrStale) || v != (session.View{}) {
		h.t.Errorf("stale reference: %+v %v", v, err)
	}
}

// program checks what the program wrote and how much it read.
func (h *host) program(out string, read int) {
	h.t.Helper()
	if h.out.String() != out || h.errOut.Len() != 0 || h.in.bytes != read {
		h.t.Errorf("program output %q, error output %q, read %d; want %q, \"\", %d", h.out.String(), h.errOut.String(), h.in.bytes, out, read)
	}
}

func TestObserveWaitingForInput(t *testing.T) {
	h := newHost(t, "A\nB\n")
	h.eval("s = gets()", session.OK)
	h.program("", 0)
	h.inspect(h.observe("s"), eval.Pending, "<thunk: gets()>")
	h.program("", 0)
	h.eval("print s", session.OK)
	h.program("A", 4) // the reader reads ahead
	h.inspect(h.observe("s"), eval.Evaluated, `"A"`)
	h.program("A", 4)
	h.eval("print gets()", session.OK)
	h.program("AB", 4)
	want := []string{"OK", "<thunk: gets()>", "<thunk: gets()>", "<thunk: gets()>", "OK", `"A"`, `"A"`, `"A"`, "OK"}
	if !slices.Equal(h.log, want) {
		t.Errorf("host side: %q", h.log)
	}
}

// A name alone is an expression that demands its value; it is not a way to
// observe.
func TestNameAloneIsNotObservation(t *testing.T) {
	h := newHost(t, "A\n")
	h.eval("s = gets()", session.OK)
	h.inspect(h.observe("s"), eval.Pending, "<thunk: gets()>")
	h.program("", 0)
	o := h.eval("s", session.OK)
	if got := eval.PeekString(o.Value, eval.PeekOptions{}); got != `"A"` {
		t.Errorf("value %s", got)
	}
	h.program("", 2)

	h.eval("x = (1, 1 / 0)", session.OK)
	h.inspect(h.observe("x"), eval.Pending, "<thunk: (1, 1 / 0)>")
	h.eval("x", session.OK)
	h.inspect(h.observe("x"), eval.Evaluated, "(1, <thunk: 1 / 0>)")
}

func TestStaleReference(t *testing.T) {
	h := newHost(t, "")
	h.stale(session.Ref{})
	h.eval("n = 1 + 1", session.OK)
	r := h.observe("n")
	h.inspect(r, eval.Pending, "<thunk: 1 + 1>")

	// Inputs that are not run are no new stop.
	h.eval(")", session.Syntax)
	h.inspect(r, eval.Pending, "<thunk: 1 + 1>")
	h.eval("q: Int = \"s\"", session.Type)
	h.inspect(r, eval.Pending, "<thunk: 1 + 1>")

	h.eval("n = 5", session.OK)
	h.stale(r)
	r = h.observe("n")
	h.inspect(r, eval.Evaluated, "5")
	h.eval("1/0!", session.Runtime)
	h.stale(r)

	other := newHost(t, "")
	other.eval("n = 1 + 1", session.OK)
	theirs := other.observe("n")
	h.stale(theirs)
	other.stale(h.observe("n"))
	if _, ok := h.s.Observe("nothing"); ok {
		t.Error("an unbound name was observed")
	}
}

func TestObserveAfterFile(t *testing.T) {
	h := newHost(t, "")
	h.input("a.les", "x = (1, 1 / 0)\nprint \"file\"", session.OK)
	h.program("file", 0)
	v := h.inspect(h.observe("x"), eval.Pending, "<thunk: (1, 1 / 0)>")
	if v.Pending == nil || v.Pending.File != "a.les" || v.Pending.Source != "(1, 1 / 0)" || v.Pending.Pos.Line != 1 || v.Pending.Pos.Col != 5 {
		t.Errorf("pending %+v", v.Pending)
	}
	h.eval("x", session.OK)
	v2 := h.inspect(h.observe("x"), eval.Evaluated, "(1, <thunk: 1 / 0>)")
	if v2.Pending != nil {
		t.Error("pending")
	}
	h.program("file", 0)
}
