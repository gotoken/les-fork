package eval

import (
	"strings"
	"testing"
)

func TestReassignmentForcesRHS(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		want    string
		errText string
	}{
		{name: "closure_reads_value_at_reassignment", code: `j = 0
def g() -> Int:
    j
k = 0
k = g()
j = 5
print k`, want: "0", errText: ""},
		{name: "indirect_self_reference_reads_previous_value", code: `j = 0
def g() -> Int:
    j
j = g() + 1
print j`, want: "1", errText: ""},
		{name: "loop_accumulator_reassignment", code: `total = 0
def add(n: Int) -> Int:
    total + n
i = 0
for i < 3:
    total = add(i)
    i = i + 1
print total`, want: "3", errText: ""},
		{name: "unused_reassignment_raises_rhs_error", code: `x = 0
x = 1 / 0
print "ok"`, want: "", errText: "division by zero"},
		{name: "unused_first_binding_does_not_force_rhs", code: `x = 1 / 0
print "ok"`, want: "ok", errText: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runLesCode(tt.code)
			if tt.errText != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errText) {
					t.Fatalf("expected error containing %q, got output %q, error %v", tt.errText, got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected evaluation error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("output = %q, want %q", got, tt.want)
			}
		})
	}
}
