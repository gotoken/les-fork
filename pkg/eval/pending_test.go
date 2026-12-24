package eval

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

// Describing thunks must not make thunks or scopes larger.
func TestThunkAndEnvironmentSizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("64-bit sizes")
	}
	if n := unsafe.Sizeof(Thunk{}); n != 96 {
		t.Errorf("Thunk is %d bytes", n)
	}
	if n := unsafe.Sizeof(Environment{}); n != 240 {
		t.Errorf("Environment is %d bytes", n)
	}
}

// A remembered failure holds neither scope nor action. Panics that are not
// runtime errors of the program are passed on and leave the thunk pending.
func TestWhatFailedThunksKeep(t *testing.T) {
	ev := NewEvaluator()
	ev.SetFailedThunk(FailedThunkRemembers)
	recovered := func(th *Thunk) (r any) {
		defer func() { r = recover() }()
		Force(th)
		return nil
	}
	th := ev.newOpThunk(opGets, func() (Value, error) { return nil, errors.New("broken") })
	first, second := recovered(th), recovered(th)
	if first != "runtime error in thunk: broken" || second != first || th.Env != nil || th.Producer != nil || StateOf(th) != Failed {
		t.Errorf("%v, %v, %+v", first, second, th)
	}
	if got := PeekString(th, PeekOptions{Exprs: true}); got != "<error: broken>" {
		t.Error(got)
	}
	bug := func() (err error) {
		defer func() { err = recover().(runtime.Error) }()
		var m map[int]int
		m[0] = 1
		return nil
	}()
	for _, value := range []any{&ExitError{Code: 3}, &ReturnSignal{}, &BreakSignal{}, &ContinueSignal{}, bug} {
		calls := 0
		th := ev.newOpThunk(opGets, func() (Value, error) { calls++; panic(value) })
		for range 2 {
			if r := recovered(th); r != value {
				t.Errorf("%T: passed on %v", value, r)
			}
		}
		if info, ok := Pend(th); !ok || info.Op != "gets" || calls != 2 || th.Evaluating || th.Env == nil {
			t.Errorf("%T: %+v after %d calls", value, th, calls)
		}
	}
}

// A match is rendered like its String, and its strings are cut before they are
// converted as a whole.
func TestPeekMatchValue(t *testing.T) {
	for _, m := range []*MatchValue{
		{},
		{Groups: []Value{StringValue("a\"b\n")}},
		{Groups: []Value{StringValue("ab"), StringValue("b")}},
		{Groups: []Value{StringValue("ab"), NilValue{}, StringValue("é")}},
	} {
		if got := PeekString(m, PeekOptions{}); got != m.String() {
			t.Errorf("%s, want %s", got, m.String())
		}
	}
	long := StringValue(strings.Repeat("a", 1<<22))
	m := &MatchValue{Groups: []Value{long, long}}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := PeekString(m, PeekOptions{MaxBytes: 20})
	runtime.ReadMemStats(&after)
	if got != `<Match "aaaaaaaaaaaa`+peekTruncated {
		t.Error(got)
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<16 {
		t.Errorf("%d bytes allocated", n)
	}
}
