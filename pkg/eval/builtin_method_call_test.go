package eval

import (
	"fmt"
	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"testing"
)

// builtinMethodCall returns a function evaluating code with a dict d and a
// tuple t of n elements in scope.
func builtinMethodCall(tb testing.TB, code string, n int) func() {
	tb.Helper()
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		tb.Fatal(p.Errors()[0])
	}
	expr := prog.Body[0].(*ast.ExprStmt).Value
	d := NewDictValue(nil)
	elems := make([]Value, n)
	for i := range elems {
		k := NewIntValue(int64(i))
		d = d.Set(MakeDictKey(k), k, k)
		elems[i] = k
	}
	env := NewEvaluator().globalEnv
	env.Set("d", d)
	env.Set("t", &TupleValue{Elements: elems})
	return func() { Force(NewThunk(expr, env)) }
}

// A call must not visit the elements of its receiver to type the method, which
// would make its allocations grow with the receiver.
func TestBuiltinMethodCallAllocsIndependentOfSize(t *testing.T) {
	for _, code := range []string{"d.Has(1)", "d.Get(1)", "d?.Get(1)", "t.Contains(0)"} {
		small := testing.AllocsPerRun(10, builtinMethodCall(t, code, 10))
		large := testing.AllocsPerRun(10, builtinMethodCall(t, code, 10000))
		if small != large {
			t.Errorf("%s: %v allocs with 10 elements, %v with 10000", code, small, large)
		}
	}
}

// The type of a method value is fixed when the member is evaluated: forcing an
// element later does not narrow it, and calling a method does not affect it.
func TestBuiltinMethodValueType(t *testing.T) {
	const setup = `def f(x):
    if x > 0: 1
    else: "s"
a = f(1)
d = {"k": a}
t = (a, 2.5)
`
	for _, tc := range []struct{ name, code, want string }{
		{"dict not forced", "m = d.Get\nprint m.Type()\n", "(String, D) -> Int | String | D"},
		{"dict fixed before force", "m = d.Get\nm!\na!\nprint m.Type()\n", "(String, D) -> Int | String | D"},
		{"dict member evaluated after force", "m = d.Get\na!\nprint m.Type()\n", "(String, D) -> Int | D"},
		{"dict value called", "m = d.Get\nm(\"k\")!\nprint m.Type()\n", "(String, D) -> Int | String | D"},
		{"dict call first", "d.Has(\"k\")!\nprint d.Get.Type()\n", "(String, D) -> Int | String | D"},
		{"tuple fixed before force", "m = t.Contains\nm!\na!\nprint m.Type(), \"; \", t.Contains.Type()\n", "(Int | String | Float) -> Bool; (Int | Float) -> Bool"},
		{"optional chain value", "m = d?.Get\nm!\na!\nprint m.Type()\n", "(String, D) -> Int | String | D"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runCheckedLesCode(setup + tc.code)
			if err != nil || got != tc.want {
				t.Errorf("got %q (%v), want %q", got, err, tc.want)
			}
		})
	}
}

func TestBuiltinMethodCallDoesNotForceElements(t *testing.T) {
	got, err := runCheckedLesCode(`def boom() -> Int:
    print "forced "
    1
d = {"a": boom(), "b": 2}
t = (boom(), 2)
print d.Get("b"), d.Has("a"), d?.Get("b"), t.Slice(1).Len(), ("b" |> d.Get)
`)
	if want := "2true212"; err != nil || got != want {
		t.Errorf("got %q (%v), want %q", got, err, want)
	}
}

func TestBuiltinMethodCallUnknownMember(t *testing.T) {
	for _, tc := range []struct{ code, want string }{
		{"d.Nope(1)", "2: cannot access member 'Nope' on {Int: Int} value: {1: 2} at col 2"},
		{"d?.Nope(1)", "2: cannot access member 'Nope' on {Int: Int} value: {1: 2} at col 1"},
	} {
		_, err := runLesCode("d = {1: 2}\n" + tc.code + "\n")
		if got := fmt.Sprint(err); got != tc.want {
			t.Errorf("%s: got error %q, want %q", tc.code, got, tc.want)
		}
	}
}
