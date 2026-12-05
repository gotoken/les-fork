package eval

import (
	"strings"
	"testing"
)

// A circular lazy definition is reported when the value is first demanded,
// which can be far from where the cycle was written. The error must carry the
// position of the definition that depends on itself.
func TestBlackholeErrorHasPosition(t *testing.T) {
	tests := []struct {
		name string
		code string
		want string
	}{
		{
			"two definitions that refer to each other",
			"a = b + 1\nb = a + 1\nprint a",
			"1: blackhole: circular reference detected in lazy thunk at col 7",
		},
		{
			"cycle defined after unrelated lines",
			"x = 1\nprint x\ny = z + 1\nz = y + 1\nprint y",
			"3: blackhole: circular reference detected in lazy thunk at col 7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := runLesCode(tt.code)
			if err == nil {
				t.Fatalf("expected a blackhole error, got none")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %q", tt.want, err.Error())
			}
		})
	}
}

// A forward reference that is not circular still evaluates normally.
func TestForwardReferenceIsNotBlackhole(t *testing.T) {
	out, err := runLesCode("a = b + 1\nb = 2\nprint a")
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if out != "3" {
		t.Fatalf("expected '3', got %q", out)
	}
}
