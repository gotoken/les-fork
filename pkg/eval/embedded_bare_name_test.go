package eval

import "testing"

// A bare name that is promoted from several depths has the value that
// self.name finds.
func TestBarePromotedNameAtTwoDepths(t *testing.T) {
	const code = `struct E:
    x: String = "deep"
struct A:
    E
struct B:
    x: String = "shallow"
struct D:
    B
    A
    def Bare(): x
    def Self(): self.x
d = D()
print d.x, d.Bare(), d.Self()`

	for name, run := range map[string]func(string) (string, error){
		"unchecked": runLesCode,
		"checked":   runCheckedLesCode,
	} {
		t.Run(name, func(t *testing.T) {
			out, err := run(code)
			if err != nil {
				t.Fatalf("run failed: %v", err)
			}
			if want := "shallowshallowshallow"; out != want {
				t.Fatalf("expected %q, got %q", want, out)
			}
		})
	}
}
