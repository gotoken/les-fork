package eval

import "testing"

func TestDictFloatKeyEquivalence(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{name: "separately_created_nan_finds_entry", code: `import math
d = {math::NaN(): "nan"}
print d[math::NaN()]`, want: "nan"},
		{name: "nan_from_another_source_finds_entry", code: `import math
d = {math::NaN(): "nan"}
print d[math::Sqrt(-1.0)]`, want: "nan"},
		{name: "has_finds_nan_key", code: `import math
d = {math::NaN(): 1}
print d.Has(math::NaN())`, want: "true"},
		{name: "nan_keys_collapse_into_one_entry", code: `import math
d = {math::NaN(): 1, math::NaN(): 2}
print d.Len()`, want: "1"},
		{name: "set_overwrites_nan_entry", code: `import math
d = {math::NaN(): 1}.Set(math::NaN(), 2)
print d.Len(), d[math::NaN()]`, want: "12"},
		{name: "delete_removes_nan_entry", code: `import math
d = {math::NaN(): 1, 1.0: 2}.Delete(math::NaN())
print d.Len()`, want: "1"},
		{name: "nan_inside_tuple_key", code: `import math
d = {(math::NaN(), 1): "t"}
print d[(math::NaN(), 1)]`, want: "t"},
		{name: "negative_zero_matches_positive_zero", code: `d = {0.0: "zero"}
print d[-0.0]`, want: "zero"},
		{name: "infinity_keys", code: `import math
d = {math::Inf(): "inf", math::Inf(-1): "-inf"}
print d[math::Inf()], d[math::Inf(-1)]`, want: "inf-inf"},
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
