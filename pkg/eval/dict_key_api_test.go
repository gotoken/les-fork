package eval_test

import (
	"errors"
	"strings"
	"testing"

	"les/pkg/eval"
)

func nestedTuple(depth int, leaf eval.Value) eval.Value {
	for i := 0; i < depth; i++ {
		leaf = &eval.TupleValue{Elements: []eval.Value{leaf}}
	}
	return leaf
}

func panicValue(f func()) (r any) {
	defer func() { r = recover() }()
	f()
	return nil
}

func TestDictKeyAPIDepthLimit(t *testing.T) {
	leaf := eval.NewIntValue(1)

	atLimit := nestedTuple(4096, leaf)
	k, err := eval.TryMakeDictKey(atLimit)
	if err != nil {
		t.Fatalf("4096 levels: %v", err)
	}
	if k != eval.MakeDictKey(atLimit) {
		t.Fatal("MakeDictKey and TryMakeDictKey disagree")
	}

	over := nestedTuple(4097, leaf)
	k, err = eval.TryMakeDictKey(over)
	if !errors.Is(err, eval.ErrDictKeyTooDeep) || k != (eval.DictKey{}) {
		t.Fatalf("4097 levels: got %.40q, %v", k.Key, err)
	}
	if want := "dictionary key nesting depth exceeded (4096)"; err.Error() != want {
		t.Fatalf("got message %q, want %q", err, want)
	}
	r := panicValue(func() { eval.MakeDictKey(over) })
	if err, ok := r.(error); !ok || !errors.Is(err, eval.ErrDictKeyTooDeep) {
		t.Fatalf("MakeDictKey panicked with %v, want ErrDictKeyTooDeep", r)
	}
}

// Failures of lazy elements are not turned into errors by either function.
func TestDictKeyAPIElementPanics(t *testing.T) {
	other := &struct{ s string }{"unrelated"}
	for _, fn := range []struct {
		name string
		call func(eval.Value)
	}{
		{"MakeDictKey", func(v eval.Value) { eval.MakeDictKey(v) }},
		{"TryMakeDictKey", func(v eval.Value) { _, _ = eval.TryMakeDictKey(v) }},
	} {
		t.Run(fn.name, func(t *testing.T) {
			failing := eval.NewActionThunk(func() (eval.Value, error) { return nil, errors.New("boom") })
			r := panicValue(func() { fn.call(nestedTuple(3, failing)) })
			if s, ok := r.(string); !ok || !strings.HasSuffix(s, "boom") {
				t.Fatalf("got %T %v, want the string panic of Force", r, r)
			}
			panicking := eval.NewActionThunk(func() (eval.Value, error) { panic(other) })
			if r := panicValue(func() { fn.call(nestedTuple(3, panicking)) }); r != any(other) {
				t.Fatalf("got %T %v, want the original panic value", r, r)
			}
		})
	}
}
