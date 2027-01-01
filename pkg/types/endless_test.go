package types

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
)

// inEndlessChild runs the calling test in its own process, so that a check
// that never ends can be killed, whether it loops or uses up memory. It returns
// true in the child, which makes the assertions.
func inEndlessChild(t *testing.T) bool {
	t.Helper()
	const childEnv = "LES_TEST_ENDLESS_CHILD"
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

func checkEndless(t *testing.T, modules map[string]string, code string) error {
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
	inf := NewInferencer()
	inf.SetModuleLoader(NewFileModuleLoader(dir).Load)
	return inf.InferProgram(prog)
}

func TestEndlessTypeArgumentsRejected(t *testing.T) {
	cases := []struct {
		name, code, want string
	}{
		{"field", `struct N[T]:
    v: T
    n: N[N[T]] | Nil`, "3: type arguments of struct 'N[T]' grow without end: field 'n' uses 'N[N[T]]' at col 5"},
		{"tuple", `struct N[T]:
    v: T
    n: N[(T, T)] | Nil`, "3: type arguments of struct 'N[T]' grow without end: field 'n' uses 'N[(T, T)]' at col 5"},
		{"dict", `struct N[T]:
    n: {String: N[{String: T}]}`, "2: type arguments of struct 'N[T]' grow without end: field 'n' uses 'N[{String: T}]' at col 5"},
		{"function", `struct N[T]:
    f: (N[(T) -> T]) -> Int`, "2: type arguments of struct 'N[T]' grow without end: field 'f' uses 'N[(T) -> T]' at col 5"},
		{"union inside a tuple", `struct N[T]:
    n: N[(T | Int, T)] | Nil`, "2: type arguments of struct 'N[T]' grow without end: field 'n'"},
		{"inside another struct", `struct Box[T]:
    v: T
struct N[T]:
    n: Box[N[Box[T]]] | Nil`, "4: type arguments of struct 'N[T]' grow without end: field 'n' uses 'N[Box[T]]' at col 5"},
		{"swapped and grown", `struct P[A, B]:
    a: A
    n: P[B, (A, A)] | Nil`, "3: type arguments of struct 'P[A, B]' grow without end: field 'n' uses 'P[B, (A, A)]' at col 5"},
		{"grown through two fields", `struct P[A, B]:
    m: P[B, Int] | Nil
    n: P[Int, (A, A)] | Nil`, "3: type arguments of struct 'P[A, B]' grow without end: field 'n' uses 'P[Int, (A, A)]' at col 5"},
		{"later fields of a growing struct", `struct N[T]:
    a: N[N[T]] | Nil
    b: N[(T, T)] | Nil
    c: N[N[N[T]]] | Nil`, "2: type arguments of struct 'N[T]' grow without end: field 'a'"},
		{"default", `struct D[T = Int]:
    n: D[(T, T)] | Nil`, "2: type arguments of struct 'D[T]' grow without end: field 'n' uses 'D[(T, T)]' at col 5"},
		{"dependent default", `struct D[T, U = (T, T)]:
    n: D[U] | Nil`, "2: type arguments of struct 'D[T, U]' grow without end: field 'n' uses 'D[U, (U, U)]' at col 5"},
		{"Self", `struct N[T]:
    n: N[Self] | Nil`, "2: type arguments of struct 'N[T]' grow without end: field 'n'"},
		{"embedded", `struct Base[T]:
    b: T
struct E[T]:
    Base[E[(T, T)]]`, "4: type arguments of struct 'E[T]' grow without end: embedded struct 'Base' uses 'E[(T, T)]' at col 5"},
		{"local struct", `struct O[T]:
    v: T
    def m():
        struct In[U]:
            o: O[In[(U, U)]] | Nil
        1`, "5: type arguments of struct 'In[U]' grow without end: field 'o' uses 'In[(U, U)]' at col 13"},
		{"interface method", `interface L[T]:
    Next(): L[L[T]]`, "2: type arguments of interface 'L[T]' grow without end: method 'Next' uses 'L[L[T]]' at col 5"},
		{"interface parameter", `interface L[T]:
    Val(): T
    Eq(o: L[(T, T)]): Bool`, "3: type arguments of interface 'L[T]' grow without end: method 'Eq' uses 'L[(T, T)]' at col 5"},
		{"interface with Self as default", `interface J[T = Self]:
    F(x: J[(T, T)]): Int`, "2: type arguments of interface 'J[T]' grow without end: method 'F' uses 'J[(T, T)]' at col 5"},
		{"itself without arguments", `struct N[T]:
    n: N[N] | Nil`, "2: type arguments of struct 'N[T]' grow without end: field 'n' uses 'N[N]' at col 5"},
		{"rotated and grown", `struct P[A, B, C]:
    n: P[B, C, (A, A)] | Nil`, "2: type arguments of struct 'P[A, B, C]' grow without end: field 'n'"},
		{"interface block parameter", `interface I[T]:
    m(&b: (I[(T, T)]) -> Int): Int`, "2: type arguments of interface 'I[T]' grow without end: method 'm' uses 'I[(T, T)]' at col 5"},
		{"interface method constraint", `interface I[T]:
    m[U: I[(T, T)]](x: U): Int`, "2: type arguments of interface 'I[T]' grow without end: method 'm' uses 'I[(T, T)]' at col 5"},
		{"beside a method type parameter of another name", `interface I[T]:
    m[U](x: U): I[(T, U)]`, "2: type arguments of interface 'I[T]' grow without end: method 'm' uses 'I[(T, U)]' at col 5"},
		// Parsing the later methods must not instantiate the growing ones.
		{"several interface methods", `interface Seq[T]:
    Len(): Int
    Zip[U](o: Seq[U]): Seq[(T, U)]
    Chunks(n: Int): Seq[(T, ...)]`, "3: type arguments of interface 'Seq[T]' grow without end: method 'Zip' uses 'Seq[(T, U)]' at col 5"},
		// F[F, Int] is the same type in both methods.
		{"seen under a method type parameter first", `interface F[T, U]:
    a[T](x: F[F, Int]): Int
    b(): F[F, Int]`, "3: type arguments of interface 'F[T, U]' grow without end: method 'b' uses 'F[F, Int]' at col 5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !inEndlessChild(t) {
				return
			}
			err := checkEndless(t, nil, c.code)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v; want an error containing %q", err, c.want)
			}
		})
	}
}

func TestEndlessTypeArgumentsInModule(t *testing.T) {
	if !inEndlessChild(t) {
		return
	}
	err := checkEndless(t, map[string]string{"m": `module m
struct N[T]:
    v: T
    n: N[N[T]] | Nil
`}, "import m")
	want := "m.les:4: type arguments of struct 'N[T]' grow without end: field 'n' uses 'N[N[T]]' at col 5"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v; want an error containing %q", err, want)
	}
}

func TestFiniteTypeArgumentsAccepted(t *testing.T) {
	cases := []struct{ name, code string }{
		{"same arguments", `struct Node[T]:
    v: T
    next: Node[T] | Nil`},
		{"swapped", `struct P[A, B]:
    a: A
    n: P[B, A] | Nil
x = P[Int, String](1, nil)`},
		{"constant", `struct N[T]:
    v: T
    n: N[Int] | Nil
    m: N[(Int, Int)] | Nil
x = N[String]("a", nil, nil)`},
		{"dropped parameter", `struct P[A, B]:
    a: A
    n: P[Int, (A, A)] | Nil
x = P[Int, String](1, nil)`},
		{"union", `struct N[T]:
    v: T
    n: N[T | String] | Nil
x = N[Int](1, nil)`},
		{"another struct", `struct Box[T]:
    v: T
struct N[T]:
    b: Box[Box[T]]
    n: Box[N[T]] | Nil`},
		{"interface", `interface L[T]:
    Next(): L[T] | Nil
    Val(): (T, T)
    Eq(o: L[Self]): Bool
def f(x: L[Int]) -> Int: 1`},
		// Another generic type written without arguments, and a method's own
		// type parameter, can take the names of the declaration's parameters.
		{"another generic type without arguments", `struct Pair[T, U]:
    a: T
    b: U
struct Box[T]:
    v: T
    n: Box[Pair] | Nil = nil
b = Box(1)`},
		{"a captured name in a struct", `struct B[T]:
    v: T
struct A[T]:
    v: T
    n: A[B] | Nil = nil
a = A(1)`},
		{"a captured name in an interface", `struct B[T]:
    v: T
interface I[T]:
    m(): I[B]`},
		{"hidden by a method type parameter", `interface I[T]:
    m[T](x: T): I[(T, T)]`},
		{"hidden in one method of several", `interface I[T]:
    get(): T
    Map[T](f: (Int) -> T): I[(T, T)]
    z(): I
interface J:
    k(): I
def f(x: I) -> Int: 1`},
		// The interface itself without arguments stays as written where its
		// parameters are not bound.
		{"itself without arguments in a constraint", `interface F[T, U]:
    M[U: F[F, Int]](x: Int): Int
def f(x: F[Int, String]) -> Int: 1`},
		{"itself without arguments in a default", `interface F[T, U]:
    M[U = F[F, Int]](x: Int): Int
def f(x: F[Int, String]) -> Int: 1`},
		// The types of struct methods are expanded when used.
		{"struct method", `struct N[T]:
    v: T
    def Wrap() -> N[N[T]]: N[N[T]](self)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !inEndlessChild(t) {
				return
			}
			if err := checkEndless(t, nil, c.code); err != nil {
				t.Fatal(err)
			}
		})
	}
}
