package eval

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// Methods called as values take their own path to the index diagnostics.
const diagIndexPrelude = `def tupleAt(i):
    (1, 2).[](i)
def dictAt(i):
    {1: 2}.[](i)
def bytesAt(i):
    "ab".Bytes().[](i)
`

func TestRuntimeErrorsDoNotEvaluateOperands(t *testing.T) {
	tests := []struct{ code, want string }{
		{`print BadEq(1) != BadEq(2)`, `== operator must return Bool, got {"k": <thunk>} at col 16`},
		{`print {"a": BadEq(1)} == {"a": BadEq(2)}`, `== operator must return Bool, got {"k": <thunk>} at col 23`},
		{`print {"k": mark()} && true`, `operator && expects Bool, got {"k": <thunk>} at col 21`},
		{`print true && {"k": mark()}`, `operator && expects Bool, got {"k": <thunk>} at col 12`},
		{`print {"k": mark()} || true`, `operator || expects Bool, got {"k": <thunk>} at col 21`},
		{`print false || {"k": mark()}`, `operator || expects Bool, got {"k": <thunk>} at col 13`},
		{`print +{"k": mark()}`, `unary + expects number, got {"k": <thunk>} at col 7`},
		{`print -{"k": mark()}`, `unary - expects number, got {"k": <thunk>} at col 7`},
		{`print !{"k": mark()}`, `unary ! expects Bool, got {"k": <thunk>} at col 7`},
		{`print ~id({"k": mark()})`, `unary ~ expects Int, got {"k": <thunk>} at col 7`},
		{"if (mark(),):\n    print 1", `condition must be Bool, got (<thunk>,) at col 1`},
		{"for (mark(),):\n    print 1", `for condition must be Bool, got (<thunk>,) at col 1`},
		{`print (mark(),) ? 1 : 2`, `ternary condition must be Bool, got (<thunk>,) at col 17`},
		{`print (1, 2)[(mark(),)]`, `tuple index must be Int, got (<thunk>,) at col 13`},
		{`print tupleAt((mark(),))`, `tuple index must be Int, got (<thunk>,) at col 5`},
		{`print "ab"[(mark(),)]`, `string index must be Int, got (<thunk>,) at col 11`},
		{`print "ab".Bytes()[(mark(),)]`, `bytes index must be Int, got (<thunk>,) at col 19`},
		{`print bytesAt((mark(),))`, `bytes index must be Int, got (<thunk>,) at col 5`},
		{`print {1: 2}[Shown(1)]`, `key not found in dict: Shown(...) at col 13`},
		{`print dictAt(Shown(1))`, `key not found in dict: Shown(...) at col 5`},
		{`print Shown(1)[0]`, `cannot index non-tuple/non-string/non-bytes/non-dict value: Shown(...) at col 15`},
		{"a = id({\"k\": mark()})\nprint a()", `cannot call non-function value: {"k": <thunk>} at col 8`},
		{"x, y = id({\"k\": mark()})", `cannot unpack non-tuple value: {"k": <thunk>} at col 1`},
		{`print id({"k": mark()}).Nope`, `cannot access member 'Nope' on {String: Int} value: {"k": <thunk>} at col 24`},
		{`exit(id({"k": mark()}))`, `exit expects Int or Bool, got {"k": <thunk>} at col 1`},
		{`return {"k": mark()}`, `return at top level expects Int or Bool, got {"k": <thunk>} at col 1`},
		{`return (mark(),)`, `return at top level expects Int or Bool, got (<thunk>,) at col 1`},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) { checkDiagError(t, diagIndexPrelude+tt.code, tt.want) })
	}
}

// The type checker rejects this program, so it is run without it.
func TestMemberAssignmentErrorDoesNotEvaluateTarget(t *testing.T) {
	p := parser.NewParser(lexer.NewLexer("x = {\"k\": gets()}\nx.a = 1\n"))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	in := &noInput{}
	ev := NewEvaluator()
	ev.SetInput(in)
	_, err := ev.EvalProgram(prog)
	want := `cannot assign member 'a' on non-struct {"k": <thunk>}`
	if err == nil || !strings.Contains(err.Error(), want) || in.reads != 0 {
		t.Errorf("error = %v, reads = %d; want %q without reads", err, in.reads, want)
	}
}
