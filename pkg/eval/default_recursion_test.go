package eval

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

const childEnv = "LES_TEST_CHILD"

// inChildProcess reports whether t runs in a process of its own, which it
// starts if not. Without the depth limit these programs never end or exhaust
// memory, so the child has a deadline and gives up when it holds too much.
func inChildProcess(t *testing.T) bool {
	if os.Getenv(childEnv) == t.Name() {
		go func() {
			var m runtime.MemStats
			for range time.Tick(50 * time.Millisecond) {
				if runtime.ReadMemStats(&m); m.Sys > 2<<30 {
					fmt.Println("child process holds more than 2 GiB")
					os.Exit(1)
				}
			}
		}()
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child process: %v\n%s", err, out[max(0, len(out)-4000):])
	}
	return false
}

// runDefaults runs code with input as standard input, through the type checker
// first if check is set.
func runDefaults(code, input string, check bool) (string, error) {
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		return "", fmt.Errorf("%s", p.Errors()[0])
	}
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)
	ev.SetInput(strings.NewReader(input))
	var err error
	if check {
		inf := types.NewInferencer()
		inf.EnableTypeEvidence()
		if err := inf.InferProgram(prog); err != nil {
			return "", err
		}
		_, err = ev.EvalCheckedProgram(prog, inf)
	} else {
		_, err = ev.EvalProgram(prog)
	}
	return strings.TrimSpace(out.String()), err
}

func TestDefaultRecursionReportsCallDepth(t *testing.T) {
	if !inChildProcess(t) {
		return
	}
	// line is where the default that goes too deep starts.
	tests := []struct {
		name string
		line int
		code string
	}{
		{"init parameter", 4, `struct N:
    d: Int
    # the default makes another N
    def init(self, d: Int = N().d):
        self.d = d
print N().d
`},
		{"init parameter in an operation", 3, `struct N:
    d: Int
    def init(self, d: Int = N().d + 1):
        self.d = d
print N().d
`},
		{"field", 2, `struct N:
    d: Int = N().d
print N().d
`},
		{"field of a struct with init", 2, `struct N:
    d: Int = N().d
    def init(self):
        self
print N().d
`},
		{"block passed to a method value bound before", 3, `m = (1, 2).Map
struct N:
    d: Int = m(|x|: N().d)[0]!
print N().d
`},
		{"field through a function", 3, `def mk(): N().d
struct N:
    d: Int = mk()
print N().d
`},
		{"function defined after the instance is made", 2, `struct N:
    d: Int = mk()
p = N()
def mk() -> Int: N().d
print p.d
`},
		{"two structs", 2, `struct A:
    x: Int = B().y + 1
struct B:
    y: Int = A().x
print A().x
`},
		{"embedded struct", 2, `struct A:
    x: Int = B().x + 1
struct B:
    A
print B().x
`},
		{"embedded in a struct with init", 2, `struct A:
    x: Int = B().x + 1
struct B:
    A
    q: Int
    def init(self):
        self.q = 1
print B().x
`},
		{"embedded struct with an init default", 3, `struct A:
    x: Int
    def init(self, x: Int = B().x + 1):
        self.x = x
struct B:
    A
print B().x
`},
		{"constructor argument", 4, `struct M:
    n: Int
struct N:
    d: Int = M(N().d).n
print N().d
`},
		{"copy-update", 3, `struct N:
    a: Int = 0
    d: Int = N(N(a: 1), a: 2).d + 1
print N().d
`},
		{"block", 2, `struct N:
    d: Int = (1, 2).Map(|x|: N().d)[0]!
print N().d
`},
		{"generic struct", 3, `struct N[T]:
    v: T
    d: Int = N[Int](1).d + 1
print N("s").d
`},
		{"local struct", 3, `def f() -> Int:
    struct N:
        d: Int = N().d + 1
    N().d
print f()
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, check := range []bool{true, false} {
				_, err := runDefaults(tt.code, "", check)
				want := fmt.Sprintf("%d: maximum call depth exceeded (%d) at col ", tt.line, maxDefaultDepth)
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("check=%v: got error %.300v, want one with %q", check, err, want)
				}
			}
		})
	}
}

// A default that ends the recursion by itself can go as deep as the limit.
func TestDefaultRecursionUpToCallDepth(t *testing.T) {
	if !inChildProcess(t) {
		return
	}
	tests := []struct{ name, code string }{
		{"field", `struct N:
    d: Int = gets() is Nil ? 0 : N().d + 1
print N().d
`},
		{"init parameter", `struct N:
    d: Int
    def init(self, d: Int = gets() is Nil ? 0 : N().d + 1):
        self.d = d
print N().d
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, check := range []bool{true, false} {
				// n lines of input make n+1 levels.
				out, err := runDefaults(tt.code, strings.Repeat("x\n", maxDefaultDepth-1), check)
				if want := fmt.Sprint(maxDefaultDepth - 1); err != nil || out != want {
					t.Errorf("check=%v: got %q, error %.300v, want %q", check, out, err, want)
				}
				_, err = runDefaults(tt.code, strings.Repeat("x\n", maxDefaultDepth), check)
				if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("maximum call depth exceeded (%d)", maxDefaultDepth)) {
					t.Errorf("check=%v: got error %.300v, want the call depth limit", check, err)
				}
			}
		})
	}
}

// Defaults used in each call of a recursive function nest as deeply as the
// calls do, several times over.
func TestDefaultsInRecursiveFunctions(t *testing.T) {
	if !inChildProcess(t) {
		return
	}
	// The calls go as deep as the limit on calls lets them, with two defaults in
	// each. An init is a call of its own, so one call fewer fits there.
	tests := []struct{ name, code, want string }{
		{"field", `def f(k: Int) -> Int:
    struct B:
        y: Int = k == 0 ? 0 : f(k - 1) + 1
    struct A:
        x: Int = B().y
    A().x
print f(4095)
`, "4095"},
		{"init parameter", `struct B:
    y: Int
    def init(self, k: Int, y: Int = k == 0 ? 0 : f(k - 1) + 1):
        self.y = y
struct A:
    x: Int
    def init(self, k: Int, x: Int = B(k).y):
        self.x = x
def f(k: Int) -> Int: A(k).x
print f(4094)
`, "4094"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, check := range []bool{true, false} {
				out, err := runDefaults(tt.code, "", check)
				if err != nil || out != tt.want {
					t.Errorf("check=%v: got %q, error %.300v, want %s", check, out, err, tt.want)
				}
			}
		})
	}
}

// An instance made before, or by an evaluation that has ended, is no recursion.
func TestDefaultsWithoutRecursionHaveNoDepthLimit(t *testing.T) {
	const loop = `i = 0
for i < 5000:
    p = STEP
    i = i + 1
print p.d
`
	tests := []struct{ name, decl, step, want string }{
		{"list by a field", `struct N:
    d: Int = 1
    next: N = N()
p = N()
`, "p.next", "1"},
		{"list by a function", `def mk(): N()
struct N:
    d: Int = 1
    next = mk()
p = N()
`, "p.next", "1"},
		{"list by a tuple", `struct N:
    d: Int = 1
    next: (N, Int) = (N(), 1)
p = N()
`, "p.next[0]", "1"},
		{"list by an embedded struct", `def mk(): B()
struct A:
    d: Int = 1
    next = mk()
struct B:
    A
p = B()
`, "p.next", "1"},
		{"list by init", `struct N:
    d: Int
    next: N
    def init(self, d: Int = 1, next: N = N()):
        self.d = d
        self.next = next
p = N()
`, "p.next!", "1"},
		{"each reads the one before", `struct N:
    d: Int = p.d + 1
p = N(0)
`, "N()", "5000"},
		{"each has the value of the one before", `struct N:
    d: Int = p.d
p = N(7)
`, "N()", "7"},
		{"init parameter reads the one before", `struct N:
    d: Int
    def init(self, d: Int = p.d + 1):
        self.d = d
p = N(0)
`, "N()", "5000"},
		{"list whose elements read the one before", `struct N:
    d: Int = p.d + 1
    next: N = N()
p = N(0)
`, "p.next", "5000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, check := range []bool{true, false} {
				out, err := runDefaults(tt.decl+strings.Replace(loop, "STEP", tt.step, 1), "", check)
				if err != nil || out != tt.want {
					t.Errorf("check=%v: got %q, error %.300v, want %q", check, out, err, tt.want)
				}
			}
		})
	}
}

// A level that makes calls or runs loops is reported in time too: they do not
// each recover the error and panic again, which is quadratic with Go 1.26 and
// would miss the deadline of the child process.
func TestDefaultRecursionThroughManyCallsReportsQuickly(t *testing.T) {
	if !inChildProcess(t) {
		return
	}
	tests := []struct{ name, code string }{
		{"three calls in each level", `def f1() -> Int: N().d + 1
def f2() -> Int: f1() + 1
def f3() -> Int: f2() + 1
struct N:
    d: Int = f3()
print N().d
`},
		{"a loop in each level", `def f() -> Int:
    s = 0
    for s < 1:
        s = N().d + 1
    s
struct N:
    d: Int = f()
print N().d
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runDefaults(tt.code, "", false)
			want := fmt.Sprintf("maximum call depth exceeded (%d)", maxDefaultDepth)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("got error %.300v, want one with %q", err, want)
			}
		})
	}
}

// signalsAfterError uses return, break and continue, which calls and loops must
// still catch once an error of the depth limit has been stopped.
const signalsAfterError = `def early():
    return "r"
    "-"
block = |x|:
    if x == 1:
        break "b"
    "-"
def loops():
    i = 0
    for i < 3:
        i = i + 1
        if i < 3:
            continue
        break
    i
print early()
print block(1)
print loops()
`

func TestSignalsAreCaughtAfterDefaultDepthError(t *testing.T) {
	const decl = `import bufio
struct N:
    d: Int = N().d + 1
`
	tests := []struct{ name, code string }{
		{"stopped by a reader", `struct R:
    def Read(self, n: Int) -> Bytes: N().d > 0 ? "x".Bytes() : "y".Bytes()
print bufio::Reader(R()).ReadLine()
`},
		{"stopped by a writer", `struct W:
    def Write(self, b: Bytes) -> Int: N().d
w = bufio::Writer(W())
print w.WriteString("x")
print w.Flush()
`},
		// Formatting the operand for the message of another error calls Inspect,
		// and fmt recovers what that panics with. The reader then gets an
		// ordinary error and recovers nothing.
		{"stopped while formatting a message", `def add(v): v + 1
struct X:
    def Inspect(self) -> String: N().d > 0 ? "x" : "y"
struct R:
    def Read(self, n: Int) -> Bytes:
        add(X())
print bufio::Reader(R()).ReadLine()
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runDefaults(decl+tt.code+signalsAfterError, "", false)
			if err != nil || !strings.Contains(out, "maximum call depth exceeded") || !strings.HasSuffix(out, "rb3") {
				t.Errorf("got %.600q, error %.300v, want the depth error and then rb3", out, err)
			}
		})
	}

	t.Run("next program of the evaluator", func(t *testing.T) {
		ev := NewEvaluator()
		var out strings.Builder
		ev.SetOutput(&out)
		run := func(code string) error {
			_, err := ev.EvalProgram(parser.NewParser(lexer.NewLexer(code)).ParseProgram())
			return err
		}
		if err := run("struct N:\n    d: Int = N().d + 1\nprint N().d\n"); err == nil {
			t.Fatal("no depth error")
		}
		if err := run(signalsAfterError); err != nil || out.String() != "rb3" {
			t.Errorf("got %q, error %.300v, want rb3", out.String(), err)
		}
	})
}
