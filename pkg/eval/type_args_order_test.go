package eval

import "testing"

// Of two values that give a type parameter different types, the one of the
// field declared first determines the type argument.
func TestTypeArgsInDeclarationOrder(t *testing.T) {
	const code = `struct P[T]:
    a: T
    b: T
def dyn(x): x
p = P(b: dyn("s"), a: dyn(1))
print p.b, p.a, " ", p.Type()
`
	for range 50 { // the order of map iteration must not matter
		got, err := runCheckedLesCode(code)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := `s1 P[Int]`; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}
