package eval

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// inExpansionChild runs the calling test in its own process, so that a program
// that never ends can be killed, whether it loops or uses up memory. It returns
// true in the child, which makes the assertions.
func inExpansionChild(t *testing.T) bool {
	t.Helper()
	const childEnv = "LES_TEST_EXPANSION_CHILD"
	if os.Getenv(childEnv) == t.Name() {
		debug.SetMaxStack(64 << 20)
		go func() {
			var m runtime.MemStats
			for range time.Tick(10 * time.Millisecond) {
				if runtime.ReadMemStats(&m); m.HeapAlloc > 512<<20 {
					fmt.Println("memory limit exceeded")
					os.Exit(3)
				}
			}
		}()
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	parts := strings.Split(t.Name(), "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", strings.Join(parts, "/"), "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	passed := strings.Contains(string(out), "--- PASS: "+t.Name()+" (")
	if len(out) > 2000 {
		out = out[:2000]
	}
	if ctx.Err() != nil {
		t.Fatalf("did not terminate before the deadline:\n%s", out)
	}
	if err != nil || !passed {
		t.Fatalf("child process failed: %v\n%s", err, out)
	}
	return false
}

// runExpansion type checks and runs code, which can import the given modules.
func runExpansion(t *testing.T, modules map[string]string, code string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, src := range modules {
		if err := os.WriteFile(filepath.Join(dir, name+".les"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	inf := types.NewInferencer()
	inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
	if err := inf.InferProgram(prog); err != nil {
		return "", err
	}
	ev := NewEvaluator()
	ev.SetInferencer(inf)
	ev.SetFileModuleLoader(NewFileModuleLoader(dir))
	var out strings.Builder
	ev.SetOutput(&out)
	_, err := ev.EvalProgram(prog)
	return strings.TrimSpace(out.String()), err
}

const selfWrap = `struct S[T]:
    v: T
    def cp(): S(self)
`

func TestGrowingMethodTypesExpandOnUse(t *testing.T) {
	cases := []struct {
		name, code, want string
	}{
		{"one level", selfWrap + `print S(50).cp().v.v`, "50"},
		{"several levels", selfWrap + `x = S(50).cp().cp().cp().cp()
print (x.v.v.v.v.v, x.cp().v.v.v.v.v.v)`, "(50, 50)"},
		{"construct from a wrapped value", selfWrap + `x = S(1).cp()
y = S[S[Int]](x, v: S(2))
print y.v.v`, "2"},
		{"annotated return", `struct Box[T]:
    v: T
    def Wrap() -> Box[Box[T]]: Box[Box[T]](self)
print Box(1).Wrap().Wrap().v.v.v`, "1"},
		{"optional field", `struct Option[T]:
    v: (T, ...)
    def Nest() -> Option[Option[T]]: Option[Option[T]]((self,))
print Option[Int]((3,)).Nest().Nest().v[0].v[0].v[0]`, "3"},
		{"list of lists", `struct List[T]:
    xs: (T, ...)
    def Chunks() -> List[List[T]]: List[List[T]]((self,))
    def Zip[U](o: List[U]) -> List[(T, U)]: List[(T, U)](((self.xs[0], o.xs[0]),))
a = List[Int]((1, 2))
print (a.Chunks().Chunks().xs[0].xs[0].xs[1], a.Zip(List[String](("a", "b"))).xs[0])`, "(2, (1, a))"},
		{"parameter and block types", `struct B[T]:
    v: T
    def H(a: B[B[T]]) -> T: self.v
    def G(&b: (B[(T, T)]) -> Int) -> Int: 1
print B[Int](1).H(B(B(2)))`, "1"},
		{"method with its own name on the result", `struct B[T]:
    v: T
    def both(): (B((self.v, self.v)), 1)
    def get() -> T: self.v
print B(1).both()[0].both()[0].get()`, "((1, 1), (1, 1))"},
		{"promoted through an embedded struct", `struct Base[T]:
    b: T
    def base() -> T: self.b
struct E[T]:
    Base[T]
    def Wrap(): E(Base: Base(self))
x = E(Base: Base(7)).Wrap().Wrap()
print (x.b.b.b, x.b.Base.b.Base.b)`, "(7, 7)"},
		{"local struct using the outer struct", `struct O[T]:
    v: T
    def m():
        struct In[U]:
            w: U
            o: O[(U, U)] | Nil
        In(self.v, nil)
print O(1).m().w`, "1"},
		{"local struct method building the outer struct", `struct O[T]:
    v: T
    def m():
        struct In[U]:
            w: U
            def o(): O((self.w, self.w))
        In(self.v)
print O(1).m().o().v`, "(1, 1)"},
		// B written without arguments takes the T of A, so that A[T] holds an
		// A[B[T]], which holds an A[B[B[T]]], and so on.
		{"generic argument written without arguments", `struct B[T]:
    v: T
struct A[T]:
    v: T
    n: A[B] | Nil = nil
def f(x: A[Int]) -> Int: x.v
print f(A(1))`, "1"},
		{"type pattern", selfWrap + `x = S(1).cp()
print (x is S[S[Int]], x is S[Int])`, "(true, false)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !inExpansionChild(t) {
				return
			}
			got, err := runExpansion(t, nil, c.code)
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestGrowingMethodTypesFromModule(t *testing.T) {
	if !inExpansionChild(t) {
		return
	}
	modules := map[string]string{"m": `module m
struct Box[T]:
    v: T
    def Wrap(): Box(self)
struct Use[T]:
    b: Box[Box[T]]
`}
	got, err := runExpansion(t, modules, `import m
struct Mine[T]:
    b: m::Box[m::Box[T]]
    n: Mine[T] | Nil
print m::Box(5).Wrap().Wrap().v.v.v`)
	if err != nil || got != "5" {
		t.Fatalf("got %q, %v; want 5", got, err)
	}
}

// A member that only exists on an expanded instance must still be checked.
func TestGrowingMethodTypesAreStillChecked(t *testing.T) {
	cases := []struct {
		name, code, want string
	}{
		{"missing member", selfWrap + `print S(1).cp().cp().w`, "w"},
		{"field type", selfWrap + `x = S(1).cp().cp()
x.v = 2`, "cannot assign type Int to field 'v' of type S[S[Int]]"},
		{"member type", selfWrap + `x: String = S(1).cp().cp().v.v.v`, "expected String, got Int"},
		{"argument type", selfWrap + `x = S(1).cp()
y = S[S[Int]](v: "a")`, "got String"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !inExpansionChild(t) {
				return
			}
			_, err := runExpansion(t, nil, c.code)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v; want an error containing %q", err, c.want)
			}
		})
	}
}
