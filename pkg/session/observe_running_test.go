package session

import (
	"errors"
	"strings"
	"testing"

	"les/pkg/eval"
	"les/pkg/parser"
)

// hookReader runs hook when the program reads its input.
type hookReader struct{ hook func() (string, error) }

func (r *hookReader) Read(p []byte) (int, error) {
	s, err := r.hook()
	return copy(p, s), err
}

// A Ref taken while an input runs, here by code that the input calls, is stale
// when the input has ended.
func TestObserveWhileRunning(t *testing.T) {
	for _, c := range []struct {
		name   string
		rest   string // of the input, after it has read
		during func(s *Session)
		stage  Stage
		after  string // n at the next stop
	}{
		{"ends", "n = 2\n", nil, OK, "2"},
		{"fails", "n = 2\n1/0!\n", nil, Runtime, "2"},
		{"exits", "n = 2\nexit(3)\n", nil, Exit, "2"},
		{"interrupted", "n = 2\nfor true:\n    0\n", (*Session).Interrupt, Exit, "1"},
		// The evaluator turns a panic into a runtime error.
		{"reader panics", "n = 2\n", func(*Session) { panic("reader") }, Runtime, "1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s *Session
			var during Ref
			in := &hookReader{}
			s = New(Config{Stdin: in, Stdout: &strings.Builder{}, Stderr: &strings.Builder{}})
			in.hook = func() (string, error) {
				var ok bool
				if during, ok = s.Observe("n"); !ok {
					t.Error("n is not bound")
				}
				if v, err := s.Inspect(during, eval.PeekOptions{}); err != nil || v.Text != "<thunk: 1>" && v.Text != "1" {
					t.Errorf("during: %q %v", v.Text, err)
				}
				if c.during != nil {
					c.during(s)
				}
				return "line\n", nil
			}
			if o := s.Eval(parser.ParseFileRanges("<repl:1>", "n = 1\n")); o.Stage != OK {
				t.Fatal(o.Err)
			}
			o := s.Eval(parser.ParseFileRanges("<repl:2>", "x = gets()!\nprint x\n"+c.rest))
			if o.Stage != c.stage {
				t.Errorf("stage %d, %v", o.Stage, o.Err)
			}
			if during == (Ref{}) {
				t.Fatal("the program did not read")
			}
			if _, err := s.Inspect(during, eval.PeekOptions{}); !errors.Is(err, ErrStale) {
				t.Errorf("a reference taken while running: %v", err)
			}
			after, ok := s.Observe("n")
			if !ok || after == during {
				t.Fatal("no new reference")
			}
			if v, err := s.Inspect(after, eval.PeekOptions{}); err != nil || v.Text != c.after {
				t.Errorf("after: %q %v", v.Text, err)
			}
		})
	}
}
