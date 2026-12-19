package eval

import (
	"strings"
	"testing"
)

func TestNonFiniteFloatErrorMessages(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		wantErr string
	}{
		{name: "int_of_nan", code: `print (0.0 / 0.0).Int()`, wantErr: "Int(): cannot convert NaN to Int; check IsFinite() first"},
		{name: "floor_of_infinity", code: `print (1.0 / 0.0).Floor()`, wantErr: "Floor(): cannot convert infinity to Int; check IsFinite() first"},
		{name: "ceil_of_negative_infinity", code: `print (-1.0 / 0.0).Ceil()`, wantErr: "Ceil(): cannot convert infinity to Int; check IsFinite() first"},
		{name: "round_of_nan", code: `print (0.0 / 0.0).Round()`, wantErr: "Round(): cannot convert NaN to Int; check IsFinite() first"},
		{name: "sleep_nan", code: `import time
time::Sleep(0.0 / 0.0)`, wantErr: "Sleep: cannot sleep for NaN seconds"},
		{name: "sleep_positive_infinity", code: `import time
time::Sleep(1.0 / 0.0)`, wantErr: "Sleep: cannot sleep for +Inf seconds"},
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

func TestSleepNegativeInfinityReturnsImmediately(t *testing.T) {
	got, err := runLesChecked(`import time
time::Sleep(-1.0 / 0.0)
print "ok"`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("output = %q, want %q", got, "ok")
	}
}
