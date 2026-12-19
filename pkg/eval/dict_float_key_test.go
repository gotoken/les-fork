package eval

import "testing"

func TestDictFloatKeyEquivalence(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{name: "separately_computed_nan_finds_entry", code: `d = {0.0 / 0.0: "nan"}
print d[0.0 / 0.0]`, want: "nan"},
		{name: "nan_keys_collapse_into_one_entry", code: `d = {0.0 / 0.0: 1, 0.0 / 0.0: 2}
print d.Len()`, want: "1"},
		{name: "nan_inside_tuple_key", code: `d = {(0.0 / 0.0, 1): "t"}
print d[(0.0 / 0.0, 1)]`, want: "t"},
		{name: "negative_zero_matches_positive_zero", code: `d = {0.0: "zero"}
print d[-0.0]`, want: "zero"},
		{name: "infinity_key", code: `d = {1.0 / 0.0: "inf", -1.0 / 0.0: "-inf"}
print d[1.0 / 0.0], d[-1.0 / 0.0]`, want: "inf-inf"},
		{name: "int_and_float_keys_stay_distinct", code: `d = {1: "int", 1.0: "float"}
print d.Len()`, want: "2"},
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
