package types

import (
	"strings"
	"testing"
)

func TestTypeParamAssignableToUnionContainingIt(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"return type", "def f[T](x: T) -> T | Nil: x\n", ""},
		{"variable", `def f[T](x: T):
    y: T | Nil = nil
    y = x
`, ""},
		{"argument and field", `struct B[T]:
    v: T | Nil
    def set(x: T):
        self.v = x
def g[T](x: T | Nil): 1
def f[T](x: T) -> Int: g[T](x)
`, ""},
		{"nested union", "def f[T](x: T) -> (T | Int) | Nil: x\n", ""},
		{"union to a larger union", "def f[T](x: T | Nil) -> Int | T | Nil: x\n", ""},
		{"constraint that does not fit", "def f[T: Int | String](x: T) -> T | Int: x\n", ""},
		{"union without the parameter", "def f[T, U](x: T) -> U | Nil: x\n", "expected U | Nil, got T"},
		{"concrete type", "def f[T](x: T) -> T | Nil: 1\n", "expected T | Nil, got Int"},
		{"inside another type", "def f[T](x: T) -> (T, Int) | Nil: x\n", "return type mismatch"},
		{"constraint wider than the union", "def f[T: Int | String](x: T) -> Int | Nil: x\n", "return type mismatch"},
		{"union to the parameter", "def f[T](x: T | Nil) -> T: x\n", "return type mismatch"},
		{"union to a union without a member", "def f[T](x: T | Int) -> T | Nil: x\n", "return type mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkSource(NewInferencer(), tt.src)
			if tt.want == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("got %v, want %q", err, tt.want)
			}
		})
	}
}
