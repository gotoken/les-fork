package eval

import (
	"strings"
	"testing"
)

func TestNonFiniteFloatConversionErrors(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		wantErr string
	}{
		{name: "int_of_nan", code: `import math
print math::NaN().Int()`, wantErr: "Int: cannot convert non-finite float NaN to Int"},
		{name: "floor_of_positive_infinity", code: `import math
print math::Inf().Floor()`, wantErr: "Floor: cannot convert non-finite float +Inf to Int"},
		{name: "ceil_of_negative_infinity", code: `import math
print math::Inf(-1).Ceil()`, wantErr: "Ceil: cannot convert non-finite float -Inf to Int"},
		{name: "round_of_nan_from_sqrt", code: `import math
print math::Sqrt(-1.0).Round()`, wantErr: "Round: cannot convert non-finite float NaN to Int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runLesChecked(tt.code)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
