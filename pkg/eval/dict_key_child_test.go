package eval

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// inDictKeyChild runs the calling test in its own process, so that input that
// never ends can be killed. It returns true in the child, which makes the
// assertions, and false in the parent, which enforces the deadline.
func inDictKeyChild(t *testing.T) bool {
	t.Helper()
	const childEnv = "LES_TEST_DICT_KEY_CHILD"
	if os.Getenv(childEnv) == t.Name() {
		// Too little for a Go frame for each level of every unfinished key.
		debug.SetMaxStack(8 << 20)
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	parts := strings.Split(t.Name(), "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run", strings.Join(parts, "/"), "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name())
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	// A successful exit alone does not prove that -test.run matched the test.
	passed := strings.Contains(string(out), "--- PASS: "+t.Name()+" (")
	if len(out) > 2000 {
		out = out[:2000]
	}
	if ctx.Err() != nil {
		t.Fatalf("did not terminate before the deadline:\n%s", out)
	}
	if err != nil || !passed {
		t.Fatalf("child process failed: %v\n%s", err, out)
	}
	return false
}

func TestDictDeepKeyInfiniteProducer(t *testing.T) {
	if !inDictKeyChild(t) {
		return
	}
	levels := 0
	var next func() (Value, error)
	next = func() (Value, error) {
		if levels++; levels > 2*maxDictKeyDepth {
			return nil, errors.New("no depth limit") // before memory runs out
		}
		return &TupleValue{Elements: []Value{NewActionThunk(next)}}, nil
	}
	if _, err := TryMakeDictKey(NewActionThunk(next)); !errors.Is(err, ErrDictKeyTooDeep) {
		t.Fatalf("got %v, want ErrDictKeyTooDeep", err)
	}
}

// Forcing an element can build another key while the first is unfinished. The
// Go stack used by such nesting must not depend on the depth of the keys: a
// stack overflow ends the process and cannot be recovered.
func TestDictDeepKeyNestedConstruction(t *testing.T) {
	t.Run("Les", func(t *testing.T) {
		if !inDictKeyChild(t) {
			return
		}
		key := strings.Repeat("(", 150) + "f(n - 1)" + strings.Repeat(", 0)", 150)
		wantLesOutput(t, nil, `def f(n: Int) -> Bool:
    if n == 0:
        false
    else:
        d = {}
        d.Has(`+key+`)
print f(200)`, "false")
	})
	t.Run("Go", func(t *testing.T) {
		if !inDictKeyChild(t) {
			return
		}
		built := 0
		var v Value = NewIntValue(1)
		for i := 0; i < 20; i++ {
			inner := v
			v = deepValue(deepTupleShape, 4000, NewActionThunk(func() (Value, error) {
				_, err := TryMakeDictKey(inner)
				built++
				return NewIntValue(1), err
			}))
		}
		if _, err := TryMakeDictKey(v); err != nil || built != 20 {
			t.Fatalf("built %d inner keys, err %v; want 20", built, err)
		}
	})
}
