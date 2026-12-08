package eval

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func TestBindingEvaluationTiming(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		want    string
		wantErr string
	}{
		{name: "def_reads_value_at_reassignment", code: `j = 0
def g() -> Int:
    j
k = 0
k = g()
j = 5
print k`, want: "0"},
		{name: "indirect_self_reference_reads_previous_value", code: `j = 0
def g() -> Int:
    j
j = g() + 1
print j`, want: "1"},
		{name: "loop_accumulator_reassignment", code: `total = 0
def add(n: Int) -> Int:
    total + n
i = 0
for i < 3:
    total = add(i)
    i = i + 1
print total`, want: "3"},
		{name: "unused_reassignment_raises_rhs_error", code: `zero = 0
x = 0
print "before"
x = 1 / zero
print "after"`, want: "before", wantErr: "4: division by zero"},
		{name: "unused_first_binding_does_not_force_rhs", code: `zero = 0
x = 1 / zero
print "ok"`, want: "ok"},
		{name: "reassignment_inside_def", code: `def f() -> Int:
    j = 0
    def g() -> Int:
        j
    k = 0
    k = g()
    j = 5
    k
print f()`, want: "0"},
		{name: "lambda_call_in_reassignment_control", code: `j = 0
g = ||: j
k = 0
k = g()
j = 5
print k`, want: "0"},
		{name: "unused_reassignment_performs_side_effect", code: `def g() -> Int:
    print "called "
    1
first = g()
second = 0
second = g()
print "after"`, want: "called after"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := parser.NewParser(lexer.NewLexer(tt.code))
			prog := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}
			inf := types.NewInferencer()
			if err := inf.InferProgram(prog); err != nil {
				t.Fatalf("type error: %v", err)
			}
			ev := NewEvaluator()
			ev.SetInferencer(inf)
			var out strings.Builder
			ev.SetOutput(&out)
			_, err := ev.EvalProgram(prog)
			// For expected errors, check the line and message, not the column.
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected evaluation error: %v", err)
				}
			} else if err == nil || strings.SplitN(err.Error(), " at col ", 2)[0] != tt.wantErr {
				t.Errorf("evaluation error = %v, want %q", err, tt.wantErr)
			}
			if got := out.String(); got != tt.want {
				t.Fatalf("output = %q, want %q", got, tt.want)
			}
		})
	}
}
