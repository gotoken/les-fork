package replapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"les/pkg/eval"
)

// Tests named "gap_..." and comments marked "gap" pin current behavior that is
// undesirable for a REPL. They document what the API lacks.

var lesBin string

func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) != "" {
		os.Exit(runHelper(os.Getenv(helperEnv)))
	}
	dir, err := os.MkdirTemp("", "replapi-les-")
	if err != nil {
		panic(err)
	}
	lesBin = filepath.Join(dir, "les")
	cmd := exec.Command("go", "build", "-o", lesBin, "les/cmd/les")
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// step evaluates src and requires the stage, the exact output and, when errSub
// is not empty, a substring of the error.
func step(t *testing.T, s Session, src, stage, out, errSub string) Result {
	t.Helper()
	res := s.Eval(src)
	msg := ""
	if res.Err != nil {
		msg = res.Err.Error()
	}
	t.Logf("%q -> %s out=%q err=%q", src, res.Stage, res.Output, msg)
	if res.Stage != stage || res.Output != out || !strings.Contains(msg, errSub) || (errSub == "" && msg != "") {
		t.Errorf("%q: got stage=%s out=%q err=%q, want stage=%s out=%q err~%q", src, res.Stage, res.Output, msg, stage, out, errSub)
	}
	return res
}

// ok is step for a successful input.
func ok(t *testing.T, s Session, src, out string) Result {
	t.Helper()
	return step(t, s, src, StageOK, out, "")
}

type cliResult struct {
	stdout, stderr string
	kind           string // same vocabulary as Result.Stage, plus "timeout"
	code           int
}

// cli runs a program file with the batch command line tool.
func cli(t *testing.T, path string) cliResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, lesBin, path) // killed with SIGKILL
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	r := cliResult{stdout: out.String(), stderr: errOut.String(), kind: StageOK}
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		r.kind = "timeout"
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
		r.kind = StageExit
		for prefix, kind := range map[string]string{"Syntax Error:": StageSyntax, "Type Error:": StageType, "Runtime Error:": StageRuntime} {
			if strings.Contains("\n"+r.stderr, "\n"+prefix) {
				r.kind = kind
			}
		}
	case err != nil:
		t.Fatal(err)
	}
	return r
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// batch writes src to a temporary file and runs it with the CLI. The output
// must not be empty, so that comparisons against it are not vacuous.
func batch(t *testing.T, src string) cliResult {
	t.Helper()
	r := cli(t, writeFile(t, t.TempDir(), "main.les", src))
	t.Logf("batch -> %s out=%q stderr=%q", r.kind, r.stdout, strings.TrimSpace(r.stderr))
	if r.stdout == "" && r.stderr == "" {
		t.Error("batch run produced nothing to compare with")
	}
	return r
}

func equal[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if g, w := fmt.Sprintf("%#v", got), fmt.Sprintf("%#v", want); g != w {
		t.Errorf("%s: got %s, want %s", what, g, w)
	}
}

// settledGoroutines waits until the goroutine count stops changing, or for two
// seconds. Goroutines started by the runtime or os/signal come and go late.
func settledGoroutines() int {
	n, stable := runtime.NumGoroutine(), 0
	for deadline := time.Now().Add(2 * time.Second); stable < 10 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		if m := runtime.NumGoroutine(); m == n {
			stable++
		} else {
			n, stable = m, 0
		}
	}
	return n
}

func exitError(err error) (int, bool) {
	var exit *eval.ExitError
	if errors.As(err, &exit) {
		return exit.Code, true
	}
	return 0, false
}
