package eval

import (
	"strings"
	"testing"
)

func TestFloatDivisionByZeroFollowsIEEE754(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{name: "positive_by_positive_zero", code: `print 1.0 / 0.0`, want: "+Inf"},
		{name: "negative_by_positive_zero", code: `print -1.0 / 0.0`, want: "-Inf"},
		{name: "positive_by_negative_zero", code: `print 1.0 / -0.0`, want: "-Inf"},
		{name: "negative_by_negative_zero", code: `print -1.0 / -0.0`, want: "+Inf"},
		{name: "zero_by_zero_is_nan", code: `print (0.0 / 0.0).IsNaN()`, want: "true"},
		{name: "nan_is_not_equal_to_itself", code: `n = 0.0 / 0.0
print n == n`, want: "false"},
		{name: "infinity_is_infinite", code: `print (1.0 / 0.0).IsInfinite()`, want: "true"},
		{name: "infinity_is_not_finite", code: `print (1.0 / 0.0).IsFinite()`, want: "false"},
		{name: "division_by_zero_in_reassignment", code: `x = 1.0
x = x / 0.0
print x`, want: "+Inf"},
		{name: "division_via_operator_method", code: `print 1.0./(0.0)`, want: "+Inf"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runLesChecked(tt.code)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("output = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIntDivisionByZeroStillRaises(t *testing.T) {
	_, err := runLesChecked(`print 1 / 0`)
	if err == nil || !strings.Contains(err.Error(), "division by zero") {
		t.Fatalf("error = %v, want division by zero", err)
	}
}
