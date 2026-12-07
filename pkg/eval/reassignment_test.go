package eval

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func TestReassignmentForcesRHS(t *testing.T) {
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
print k`, want: "0", wantErr: ""},
		{name: "indirect_self_reference_reads_previous_value", code: `j = 0
def g() -> Int:
    j
j = g() + 1
print j`, want: "1", wantErr: ""},
		{name: "loop_accumulator_reassignment", code: `total = 0
def add(n: Int) -> Int:
    total + n
i = 0
for i < 3:
    total = add(i)
    i = i + 1
print total`, want: "3", wantErr: ""},
		{name: "unused_reassignment_raises_rhs_error", code: `x = 0
print "before"
x = 1 / 0
print "after"`, want: "before", wantErr: "3: division by zero at col 7"},
		{name: "unused_first_binding_does_not_force_rhs", code: `x = 1 / 0
print "ok"`, want: "ok", wantErr: ""},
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
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected evaluation error: %v", err)
				}
			} else if err == nil || err.Error() != tt.wantErr {
				t.Errorf("evaluation error = %v, want %q", err, tt.wantErr)
			}
			if got := out.String(); got != tt.want {
				t.Fatalf("output = %q, want %q", got, tt.want)
			}
		})
	}
}
