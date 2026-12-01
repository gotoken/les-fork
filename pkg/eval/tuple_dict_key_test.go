package eval

import "testing"

func TestTupleDictKeyElementBoundaries(t *testing.T) {
	code := `
a = ("x,String:y", "z")
b = ("x", "y,String:z")
d = {a: 1, b: 2}
print (a == b), " ", d.Len(), " ", d[a], " ", d[b]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if want := "false 2 1 2"; out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestTupleDictKeyNestedBoundaries(t *testing.T) {
	code := `
a = (("x),Tuple:(String:y",), ("z",))
b = (("x",), ("y),Tuple:(String:z",))
d = {a: 1, b: 2}
print d.Len(), " ", d[(("x),Tuple:(String:y",), ("z",))], " ", d[b]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if want := "2 1 2"; out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestTupleDictKeyVariadicFlag(t *testing.T) {
	code := `
a = ("x,...",)
b = ("x", ...)
d = {a: 1, b: 2}
print d.Len(), " ", d[a], " ", d[b]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if want := "2 1 2"; out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}
