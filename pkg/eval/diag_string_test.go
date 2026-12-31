package eval

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// noInput fails instead of blocking, and counts how often it is asked.
type noInput struct{ reads int }

func (r *noInput) Read([]byte) (int, error) {
	r.reads++
	return 0, errors.New("unexpected read of standard input")
}

func runDiagCode(t *testing.T, code string) (out string, reads int, err error) {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	inf := types.NewInferencer()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatalf("type error: %v", err)
	}
	var buf bytes.Buffer
	in := &noInput{}
	ev := NewEvaluator()
	ev.SetInferencer(inf)
	ev.SetInput(in)
	ev.SetOutput(&buf)
	_, err = ev.EvalProgram(prog)
	return buf.String(), in.reads, err
}

const diagPrelude = `def mark():
    print "SIDE"
    1
struct Shown:
    x: Int
    def Inspect():
        print "SIDE"
        "shown"
struct Plain:
    x: Int
struct BadEq:
    x: Int
    def ==(o: BadEq):
        {"k": mark()}
def id(x):
    x
`

// checkDiagError runs code after diagPrelude, which holds things that would
// print, read standard input or fail if a diagnostic evaluated them.
func checkDiagError(t *testing.T, code, want string) {
	t.Helper()
	out, reads, err := runDiagCode(t, diagPrelude+code+"\n")
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want it to contain %q", err, want)
	}
	if out != "" || reads != 0 {
		t.Errorf("output = %q, reads = %d, want none", out, reads)
	}
}

// The line numbers count the 16 lines of diagPrelude.
func TestUnsupportedOperationDoesNotEvaluateOperands(t *testing.T) {
	tests := []struct{ code, want string }{
		{`print {"k": gets()} + 1`, `unsupported binary operation {"k": <thunk>} + 1 at col 21`},
		{`print 1 + {"k": gets()}`, `unsupported binary operation 1 + {"k": <thunk>} at col 9`},
		{`print {"k": 1 / 0} + 1`, `unsupported binary operation {"k": <thunk>} + 1 at col 20`},
		{`print {"a": {"k": mark()}, "b": 2} + 1`, `unsupported binary operation {"a": <thunk>, "b": 2} + 1 at col 36`},
		{`print (mark(), 2) - 1`, `unsupported binary operation (<thunk>, 2) - 1 at col 19`},
		{`print Plain(mark()) + 1`, `unsupported binary operation Plain(x: <thunk>) + 1 at col 21`},
		{`print Shown(1) + 1`, `unsupported binary operation Shown(...) + 1 at col 16`},
		{`print (id(1), Shown(1), mark()) - Shown(2)`, `unsupported binary operation (<thunk>, <thunk>, <thunk>) - Shown(...) at col 33`},
		{`print {Shown(1): mark()} + 1`, `unsupported binary operation {Shown(...): <thunk>} + 1 at col 26`},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) { checkDiagError(t, tt.code, "17: "+tt.want) })
	}
}

// Dict equality turns an unsupported comparison into false; the discarded
// diagnostic must not evaluate the values either.
func TestDictEqualityDoesNotEvaluateMismatchedValues(t *testing.T) {
	code := diagPrelude + `print {"a": {"k": gets()}} == {"a": 1}, " "
print {"a": 1} != {"a": Shown(mark())}
`
	out, reads, err := runDiagCode(t, code)
	if err != nil || out != "false true" || reads != 0 {
		t.Errorf("output = %q, reads = %d, error = %v; want \"false true\" without reads", out, reads, err)
	}
}

// The text of operands with nothing left to evaluate is that of String.
func TestDiagStringMatchesString(t *testing.T) {
	x := &TupleValue{}
	cyclic := &TupleValue{Elements: []Value{NewIntValue(1), &Thunk{Evaluated: true, Value: x}}}
	x.Elements = []Value{NewEmptyDict().Set(MakeDictKey(StringValue("c")), StringValue("c"), cyclic)}
	var deep Value = NewIntValue(0)
	for range 2 * maxInspectDepth {
		deep = &TupleValue{Elements: []Value{deep}}
	}
	re, err := CompileRegex("a/b(c)?", "i")
	if err != nil {
		t.Fatal(err)
	}
	ev := NewEvaluator()
	def := &StructDefValue{Name: "P", FieldOrder: []string{"x", "Inspect"}}
	values := []Value{
		NewIntValue(-3), FloatValue(2.5), StringValue("a\n\"b"), BytesValue("\xff"), BoolValue(true), NilValue{},
		re, re.ExecMatch("a/bc"), def, &Closure{}, &ModuleValue{Name: "m"},
		&TupleValue{}, &TupleValue{IsVariadic: true}, &TupleValue{Elements: []Value{StringValue("s")}, IsVariadic: true},
		NewEmptyDict(), cyclic, x, deep,
		&StructInstance{Def: def, Fields: map[string]Value{"x": cyclic, "Inspect": NewIntValue(1)}},
		&StructInstance{Def: def},
		ev.newErrorValue("boom"), newSimpleError(nil, "boom"),
	}
	d := NewEmptyDict()
	for i, k := range values {
		if i < 8 {
			d = d.Set(MakeDictKey(k), k, StringValue("v"))
		}
	}
	values = append(values, d, &TupleValue{Elements: append([]Value(nil), values...)})
	for _, v := range values {
		if got, want := diagString(v), v.String(); got != want {
			t.Errorf("diagString = %q, want %q", got, want)
		}
	}

	// Built-in handles have an Inspect written in Go, also when embedded.
	for _, code := range []string{"b + 1", "W(Builder: b) + 1"} {
		out, _, err := runDiagCode(t, "import \"strings\"\nstruct W:\n    strings::Builder\nb = strings::Builder()\nb.WriteString(\"abc\")\nprint "+code+"\n")
		if err == nil || !strings.Contains(err.Error(), "operation strings::Builder(len=3) + 1") {
			t.Errorf("%s: output = %q, error = %v", code, out, err)
		}
	}
}

// Built-in values with fields of their own have an Inspect written in Go too.
func TestDiagnosticShowsFileInfoAsPrintDoes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, call := range []string{
		fmt.Sprintf("fs::Stat(%q)", file),
		fmt.Sprintf("fs::ReadDir(%q)", filepath.Dir(file)),
	} {
		out, _, err := runDiagCode(t, "import \"fs\"\ndef f(a): a % 1\nx = "+call+"\nprint x\nprint f(x)\n")
		if !strings.Contains(out, "a.txt") || err == nil || !strings.Contains(err.Error(), "operation "+out+" % 1") {
			t.Errorf("%s: output = %q, error = %v", call, out, err)
		}
	}
}

// A field named Inspect is not such a method, whatever function it holds.
func TestDiagStringDoesNotCallInspectField(t *testing.T) {
	fn := &BuiltinFunc{Name: "field", Fn: func([]Value) (Value, error) {
		t.Error("the field was called")
		return StringValue("called"), nil
	}}
	fields := map[string]Value{"Inspect": fn}
	f := &StructInstance{Def: &StructDefValue{Name: "F", FieldOrder: []string{"Inspect"}}, Fields: fields}
	g := &StructInstance{
		Def:      &StructDefValue{Name: "G", FieldOrder: []string{"F"}, EmbeddedNames: []string{"F"}},
		Fields:   map[string]Value{"F": f},
		Embedded: map[string]*StructInstance{"F": f},
	}
	for v, want := range map[*StructInstance]string{f: "F(...)", g: "G(...)"} {
		if got := diagString(v); got != want {
			t.Errorf("diagString = %q, want %q", got, want)
		}
	}
}
