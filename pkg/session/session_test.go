package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"les/pkg/eval"
	"les/pkg/parser"
)

type harness struct {
	t   *testing.T
	s   *Session
	out strings.Builder
	n   int
}

func newHarness(t *testing.T, dir string) *harness {
	h := &harness{t: t}
	h.s = New(Config{BaseDir: dir, Stdin: strings.NewReader("line\n"), Stdout: &h.out, Stderr: &h.out})
	return h
}

func (h *harness) eval(src string) (Outcome, string) {
	h.n++
	h.out.Reset()
	o := h.s.Eval(parser.ParseFile("<test:"+string(rune('a'+h.n))+">", src))
	return o, h.out.String()
}

func (h *harness) want(src string, stage Stage, out, errPart string) Outcome {
	h.t.Helper()
	o, got := h.eval(src)
	msg := ""
	if o.Err != nil {
		msg = o.Err.Error()
	}
	if o.Stage != stage || got != out || !strings.Contains(msg, errPart) || (errPart == "") != (msg == "") {
		h.t.Errorf("%q: stage %d, output %q, error %q; want %d, %q, %q", src, o.Stage, got, msg, stage, out, errPart)
	}
	return o
}

func TestStages(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.want("x = 1\n", OK, "", "")
	h.want("x = )\n", Syntax, "", "")
	h.want("y = 2\nz: Int = \"s\"\n", Type, "", "type mismatch")
	// An undefined name is a runtime error, as in the command line interpreter.
	h.want("print(y)\n", Runtime, "", "y")
	o := h.want("a = 1\nb = 1 / 0\nprint(b)\nc = 3\n", Runtime, "", "division by zero")
	if o.Executed != 2 {
		t.Errorf("executed %d", o.Executed)
	}
	h.want("print(a)\n", OK, "1", "")
	h.want("print(c)\n", Runtime, "", "c")
	o = h.want("d = 4\nprint(d)\nexit(3)\ne = 5\n", Exit, "4", "exit with code 3")
	var exit *eval.ExitError
	if !errors.As(o.Err, &exit) || exit.Code != 3 || o.Executed != 2 || !o.Stage.Ran() {
		t.Errorf("exit outcome %+v", o)
	}
	h.want("print(d, x)\n", OK, "41", "")
	h.want("print(e)\n", Runtime, "", "e")
	h.want("print(gets())\n", OK, "line", "")
}

func TestLookupDoesNotForce(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.want("def f(): Int:\n    print(\"run\")\n    return 1\nv = f()\n", OK, "", "")
	v, ok := h.s.Lookup("v")
	if !ok || h.out.Len() != 0 {
		t.Fatalf("lookup %v, output %q", ok, h.out.String())
	}
	if got := eval.PeekString(v, eval.PeekOptions{}); got != "<thunk>" {
		t.Errorf("peek %q", got)
	}
	if _, ok := h.s.Lookup("print"); ok {
		t.Error("builtin found")
	}
	h.want("w = f()\n", OK, "", "")
	// An expression statement is demanded, as in a single program.
	h.want("v\n", OK, "run", "")
}

func TestStructDefinitionAfterFailure(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.want("struct S:\n    A: Int\n    B: Nope\n", Type, "", "Nope")
	h.want("struct S:\n    A: Int\n    B: Int\n", OK, "", "")
	h.want("s = S(1, 2)\nprint(s.B)\n", OK, "2", "")
}

func TestModuleReload(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name+".les"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, dir)

	// A module that failed when run is read again.
	write("m", "x = 1 / 0\nprint(x)\ndef V(): Int:\n    return 1\n")
	h.want("import m\n", Runtime, "", "division by zero")
	write("m", "def V(): String:\n    return \"new\"\n")
	h.want("import m\nprint(m::V())\n", OK, "new", "")

	// A module imported by a rejected input is read again.
	write("late", "def Val(): Int:\n    return 1\n")
	h.want("import late\nbad: Int = \"s\"\n", Type, "", "type mismatch")
	write("late", "def Val(): String:\n    return \"two\"\n")
	h.want("import late\nn: Int = late::Val()\n", Type, "", "type mismatch")
	h.want("import late\nprint(late::Val())\n", OK, "two", "")

	// An evaluated module is not read again.
	write("late", "def Val(): Int:\n    return 3\n")
	h.want("import late\nprint(late::Val())\n", OK, "two", "")

	// An import after the failing statement was checked but not run.
	write("later", "def Val(): Int:\n    return 1\n")
	h.want("z = 1 / 0\nprint(z)\nimport later\n", Runtime, "", "division by zero")
	write("later", "def Val(): String:\n    return \"three\"\n")
	h.want("import later\ns: String = later::Val()\nprint(s)\n", OK, "three", "")
}

func TestInterrupt(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.want("x = 1\n", OK, "", "")
	go func() {
		time.Sleep(200 * time.Millisecond)
		h.s.Interrupt()
	}()
	h.want("import time\ny = 2\nprint(y)\ntime::Sleep(20)\n", Exit, "2", "exit with code 130")
	h.want("print(x + y)\n", OK, "3", "")
}
