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
		// Without a depth limit, fail by stack overflow before memory runs out.
		debug.SetMaxStack(128 << 20)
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
	var next func() (Value, error)
	next = func() (Value, error) {
		return &TupleValue{Elements: []Value{NewActionThunk(next)}}, nil
	}
	if _, err := TryMakeDictKey(NewActionThunk(next)); !errors.Is(err, ErrDictKeyTooDeep) {
		t.Fatalf("got %v, want ErrDictKeyTooDeep", err)
	}
}
