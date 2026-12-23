// Package scen compares session behaviour. adapter.go puts pkg/session behind
// the interface that the scenarios use.
package scen

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"les/pkg/eval"
	"les/pkg/parser"
	"les/pkg/session"
)

const side = "recommended"

// Result is the outcome of one input.
type Result struct {
	Stage    string
	Err      error
	Warnings []string
	Output   string
	Value    eval.Value
}

// Config configures a session.
type Config struct {
	BaseDir string
	Input   io.Reader
}

// S is a session as the scenarios see it.
type S struct {
	s   *session.Session
	out bytes.Buffer
	n   int
}

// NewS returns a session. Program stdin is empty when c.Input is nil.
func NewS(c Config) *S {
	if c.Input == nil {
		c.Input = strings.NewReader("")
	}
	s := &S{}
	s.s = session.New(session.Config{BaseDir: c.BaseDir, Stdin: c.Input, Stdout: &s.out, Stderr: io.Discard})
	return s
}

var stages = map[session.Stage]string{
	session.Syntax: "syntax", session.Type: "type", session.Runtime: "runtime",
	session.Exit: "exit", session.OK: "ok",
}

// Eval runs one input.
func (s *S) Eval(src string) Result {
	f := parser.ParseFile(fmt.Sprintf("<repl:%d>", s.n+1), src)
	if f.Status() == parser.Incomplete {
		return Result{Stage: "incomplete"}
	}
	s.n++
	s.out.Reset()
	o := s.s.Eval(f)
	r := Result{Stage: stages[o.Stage], Err: o.Err, Output: s.out.String(), Value: o.Value}
	for _, w := range o.Warnings {
		r.Warnings = append(r.Warnings, w.String())
	}
	if o.Stage == session.Syntax {
		var msgs []string
		for _, d := range f.Diagnostics {
			msgs = append(msgs, fmt.Sprintf("%s:%d: %s at col %d", f.Name, d.Pos.Line, d.Message, d.Pos.Col))
		}
		r.Err = errors.New(strings.Join(msgs, "\n"))
	}
	return r
}

// Peek shows a binding without forcing it.
func (s *S) Peek(name string) string {
	v, ok := s.s.Lookup(name)
	if !ok {
		return "not bound"
	}
	return eval.PeekString(v, eval.PeekOptions{})
}

// Show shows the value of a result without forcing it.
func (s *S) Show(r Result) string { return eval.PeekString(r.Value, eval.PeekOptions{}) }

// Interrupt stops the running input and reports that this side can do so.
func (s *S) Interrupt() bool {
	s.s.Interrupt()
	return true
}
