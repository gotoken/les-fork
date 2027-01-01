package eval

import "testing"

// Inferring type arguments from a value that refers back to the struct ends.
func TestTypeArgsOfSelfReferringValues(t *testing.T) {
	tests := []struct{ name, code, want string }{
		{"own field", `struct C[T]:
    v: T
c = C(v: c)
print c.Type()
`, `C[C]`},
		{"embedded value", `struct C[T]:
    v: T
struct D[T]:
    C[T]
d = D(C: C(v: d))
print d.Type()
`, `D[D]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runCheckedLesCode(tt.code)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
