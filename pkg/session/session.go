// Package session evaluates a sequence of inputs against shared state. It is
// experimental.
//
// Each input is derived from the previous one and checked as a whole. An input
// that is rejected by the checker leaves nothing. One that fails while it runs
// keeps the top-level statements that completed; Config.Failed selects what the
// failing statement leaves. Effects such as output are never undone. Bindings
// follow the rules of a single program: assigning a name again in the same
// scope reassigns it.
//
// The package fixes the order of the steps. It does not guarantee that values
// agree with their static types: see the gaps in the tests.
package session

import (
	"errors"
	"io"
	"strings"

	"les/pkg/eval"
	"les/pkg/parser"
	"les/pkg/types"
)

// Config selects where a session reads and writes. A nil stream means the same
// default as the command line interpreter.
type Config struct {
	BaseDir        string // directory of imported modules; "" means "."
	Stdin          io.Reader
	Stdout, Stderr io.Writer

	Failed eval.FailedStatement // what a statement that fails leaves behind

	// RunIncomplete runs inputs whose status is Incomplete but that have no
	// syntax error, such as "if true:", as the command line interpreter does.
	RunIncomplete bool
}

// Stage says how far an input got.
type Stage uint8

const (
	Syntax  Stage = iota // not checked: syntax errors, or incomplete
	Type                 // not run: type error, nothing is kept
	Runtime              // ran until an error; completed statements are kept
	Exit                 // ran until exit; completed statements are kept
	OK                   // ran to the end
)

// Ran reports whether the input passed checking and was evaluated.
func (s Stage) Ran() bool { return s >= Runtime }

// Outcome is the result of one input.
type Outcome struct {
	Stage    Stage
	Err      error // set for Type, Runtime and Exit
	Warnings []types.TypeWarning
	Value    eval.Value // value of the last statement, not forced; only for OK
	Executed int        // top-level statements that completed
}

// Session holds the state shared by the inputs. Its methods other than
// Interrupt must not be called concurrently.
type Session struct {
	ev      *eval.Evaluator
	checked *types.FileModuleLoader
	modules *eval.FileModuleLoader

	last     *types.Inferencer // of the last input that was run
	executed int               // its statements that completed

	runIncomplete bool
}

// New returns an empty session.
func New(c Config) *Session {
	if c.BaseDir == "" {
		c.BaseDir = "."
	}
	s := &Session{
		ev:      eval.NewEvaluator(),
		checked: types.NewFileModuleLoader(c.BaseDir),
		modules: eval.NewFileModuleLoader(c.BaseDir),

		runIncomplete: c.RunIncomplete,
	}
	if c.Stdin != nil {
		s.ev.SetInput(c.Stdin)
	}
	if c.Stdout != nil {
		s.ev.SetOutput(c.Stdout)
	}
	if c.Stderr != nil {
		s.ev.SetErrorOutput(c.Stderr)
	}
	s.ev.SetFileModuleLoader(s.modules)
	s.ev.SetFailedStatement(c.Failed)
	return s
}

// derive returns a new inferencer for the next input. Discarding it rolls the
// input back.
func (s *Session) derive() *types.Inferencer {
	if s.last != nil {
		return s.last.NextAfter(s.executed)
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.EnableStatementSnapshots()
	inf.SetModuleLoader(s.checked.Load)
	return inf
}

// Eval checks and runs one input.
func (s *Session) Eval(f *parser.File) Outcome {
	if f == nil || f.Program == nil || len(f.Diagnostics) > 0 ||
		f.Status() == parser.Incomplete && !s.runIncomplete {
		return Outcome{Stage: Syntax}
	}
	// A module must be checked against the version that is evaluated, so the
	// checker forgets the modules that were not evaluated.
	defer s.checked.Retain(s.modules.Loaded)

	inf := s.derive()
	// As in the command line interpreter, a file name identifies declarations.
	if f.Name != "" && f.Name != "-" && f.Name != "-e" && !strings.HasPrefix(f.Name, "<") {
		inf.SetDeclarationSource(f.Name, "", []byte(f.Source))
	}
	if err := inf.InferProgram(f.Program); err != nil {
		return Outcome{Stage: Type, Err: err}
	}
	res, err := s.ev.EvalNext(f.Program, inf)
	if s.last != nil {
		s.last.Compact()
	}
	s.last, s.executed = inf, res.Executed

	o := Outcome{Stage: OK, Err: err, Warnings: inf.Warnings(), Value: res.Value, Executed: res.Executed}
	var exit *eval.ExitError
	switch {
	case errors.As(err, &exit):
		o.Stage = Exit
	case err != nil:
		o.Stage = Runtime
	}
	return o
}

// Lookup returns the value of a top-level binding without forcing it.
func (s *Session) Lookup(name string) (eval.Value, bool) { return s.ev.Lookup(name) }

// Interrupt stops the input that is running, which then ends with Stage Exit
// and code 130. It may be called from another goroutine.
func (s *Session) Interrupt() { s.ev.Interrupt() }
