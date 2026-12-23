//go:build unix

package replapi

import (
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	spin      = "for true:\n    1\n"
	signalGap = 200 * time.Millisecond
)

func interruptSelf(after time.Duration, times int) {
	go func() {
		for range times {
			time.Sleep(after)
			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
		}
	}()
}

func report(label string, r Result) {
	fmt.Printf("%s: %s %q %v\n", label, r.Stage, r.Output, r.Err)
}

// runSignalHelper runs in a child process, which the parent kills at a deadline.
func runSignalHelper(mode string) int {
	p := NewPersistent(Options{})
	switch mode {
	case "cancel":
		p.Eval("x = 41\n")
		before := settledGoroutines()
		interruptSelf(signalGap, 1)
		report("loop", p.Eval(spin))
		report("next", p.Eval("print x + 1\n"))
		fmt.Println("goroutines not grown:", settledGoroutines() <= before)
	case "catch-earlier":
		p.Eval("import signal\n")
		report("catch", p.Eval("signal::Catch(signal::Interrupt)\n"))
		interruptSelf(signalGap, 1)
		report("loop", p.Eval(spin))
	case "catch-same":
		p.Eval("import signal\n")
		interruptSelf(signalGap, 1)
		report("loop", p.Eval("signal::Catch(signal::Interrupt)\nfor true:\n    s = signal::Poll()!\n    if s is signal::Signal:\n        break\nprint \"caught\"\n"))
	case "idle":
		p.Eval("1\n")
		_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
		time.Sleep(2 * time.Second)
		fmt.Println("survived")
	case "blocked-read":
		r, _ := io.Pipe() // never written
		p = NewPersistent(Options{Input: r})
		interruptSelf(signalGap, 1)
		done := make(chan Result, 1)
		go func() { done <- p.Eval("print gets()\n") }()
		select {
		case res := <-done:
			report("read", res)
		case <-time.After(3 * time.Second):
			fmt.Println("read: still blocked after one SIGINT")
			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
			time.Sleep(3 * time.Second)
			fmt.Println("survived second SIGINT")
		}
	default:
		return 2
	}
	return 0
}

// E17: cleanup per input and stopping a running input from outside. There is no
// context or cancel method; the only handle is the process signal that
// EvalProgram watches.
func TestE17Cancellation(t *testing.T) {
	for _, c := range []struct {
		mode   string
		want   []string
		status string // substring of the child's failure, "" for success
	}{
		{"cancel", []string{`loop: exit "" exit with code 130`, `next: ok "42" <nil>`, "goroutines not grown: true"}, ""},
		// gap: Catch is forgotten at the next input.
		{"catch-earlier", []string{`catch: ok "" <nil>`, `loop: exit "" exit with code 130`}, ""},
		{"catch-same", []string{`loop: ok "caught" <nil>`}, ""},
		// Outside EvalProgram the signal has its default effect.
		{"idle", nil, "signal: interrupt"},
		// gap: a blocked gets() is not woken; a second SIGINT ends the process.
		{"blocked-read", []string{"read: still blocked after one SIGINT"}, "exit status 130"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			out, err := helperCommand(t, c.mode)
			status := ""
			if err != nil {
				status = err.Error()
			}
			t.Logf("%sstatus=%q", out, status)
			got := strings.TrimSpace(string(out))
			equal(t, "output", got, strings.Join(c.want, "\n"))
			equal(t, "status", status, c.status)
		})
	}
}
