package eval

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// The error of the default depth limit passes through calls and loops without
// being recovered in them. These tests fix what must not differ because of that,
// so they use nothing but what programs and host functions can see.

// hostEvaluator has host functions beside the builtins: attempt stops whatever
// panic its argument raises and returns its text, boom fails with a panic of the
// Go runtime, and interrupt delivers a signal that the program does not catch.
func hostEvaluator(out *strings.Builder) *Evaluator {
	ev := NewEvaluator()
	ev.SetOutput(out)
	host := func(name string, fn func(args []Value) (Value, error)) {
		ev.globalEnv.Set(name, &BuiltinFunc{Name: name, Fn: fn})
	}
	host("attempt", func(args []Value) (res Value, err error) {
		defer func() {
			if r := recover(); r != nil {
				res = StringValue(fmt.Sprint(r))
			}
		}()
		return Force(args[0]), nil
	})
	host("boom", func([]Value) (Value, error) {
		var m map[int]int
		m[0] = 1
		return nil, nil
	})
	host("interrupt", func([]Value) (Value, error) {
		ev.ctrl.deliverSignal(sigKindInterrupt)
		return NewIntValue(0), nil
	})
	return ev
}

func runOn(ev *Evaluator, code string) error {
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		return errors.New(p.Errors()[0])
	}
	_, err := ev.EvalProgram(prog)
	return err
}

// tooDeep raises the depth error through a call and a loop in each level.
const tooDeep = `def down() -> Int:
    for true:
        break N().d + 1
struct N:
    d: Int = down()
`

const tooDeepError = "5: maximum call depth exceeded (10000) at col 18"

func TestDefaultDepthErrorIsStoppedByHostFunction(t *testing.T) {
	// The error is stopped inside a loop in a function called from a block.
	// Each of them is then left by a signal of its own.
	const code = tooDeep + `def work():
    i = 0
    for i < 3:
        i = i + 1
        print attempt(N().d)
        print "."
        if i < 2:
            continue
        break
    return "r"
block = |x|:
    print work()
    if x == 1:
        break "b"
    "-"
print block(1)
`
	var out strings.Builder
	err := runOn(hostEvaluator(&out), code)
	got := out.String()
	if err != nil || !strings.HasSuffix(got, ".rb") || !strings.Contains(got, tooDeepError) {
		t.Errorf("got %.600q, error %.300v", got, err)
	}
}

// A writer that is flushed only as the program ends meets the error there.
func TestDefaultDepthErrorDuringFinalFlush(t *testing.T) {
	for _, end := range []string{"", "exit(3)\n"} {
		var out strings.Builder
		err := runOn(hostEvaluator(&out), `import bufio
`+tooDeep+`struct W:
    def Write(self, b: Bytes) -> Int: N().d
w = bufio::Writer(W())
print w.WriteString("x")
`+end)
		var exit *ExitError
		if end != "" && (!errors.As(err, &exit) || exit.Code != 3) {
			t.Errorf("exit: got error %.300v, want status 3", err)
		}
		if end == "" && (err == nil || !strings.Contains(err.Error(), "runtime error in Writer.Write") ||
			!strings.Contains(err.Error(), "maximum call depth exceeded")) {
			t.Errorf("got error %.300v, want the depth error from Writer.Write", err)
		}
	}
}

// Panics other than the depth error reach the top as before, before, after and
// between depth errors that were stopped, on one Evaluator.
func TestOtherPanicsAfterDefaultDepthError(t *testing.T) {
	fail := func(stmt string) string {
		return tooDeep + `def f():
    for true:
        ` + stmt + `
        break
    0
print f()
`
	}
	var out strings.Builder
	ev := hostEvaluator(&out)
	check := func(when string) {
		t.Helper()
		for _, tt := range []struct{ stmt, want string }{
			{"print boom()", "assignment to entry in nil map"},
			{"print 1 % 0", "8: division by zero at col 17"},
			{"exit(4)", "exit with code 4"},
			{"return nothing", "undefined identifier: nothing"},
			{"print interrupt()\n        for true:\n            0", "exit with code 130"},
		} {
			// With the error stopped first, in the same program and loop.
			for _, first := range []string{"", "x = attempt(N().d)\n        print x\n        "} {
				want := tt.want
				if first != "" {
					want = strings.Replace(want, "8: ", "10: ", 1)
				}
				err := runOn(ev, fail(first+tt.stmt))
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s, %q after %q: got error %.300v, want %q", when, tt.stmt, first, err, want)
				}
			}
		}
	}
	check("new evaluator")
	if err := runOn(ev, tooDeep+"print N().d\n"); err == nil || !strings.Contains(err.Error(), tooDeepError) {
		t.Errorf("got error %.300v, want %q", err, tooDeepError)
	}
	check("after a depth error")
	out.Reset()
	if err := runOn(ev, signalsAfterError); err != nil || out.String() != "rb3" {
		t.Errorf("got %q, error %.300v, want rb3", out.String(), err)
	}
}
