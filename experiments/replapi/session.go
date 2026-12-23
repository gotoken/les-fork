// Package replapi is an experimental REPL built only on the public Go API of the
// Les implementation. It records what that API can and cannot do; it does not
// work around undesirable behavior.
package replapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"les/pkg/ast"
	"les/pkg/eval"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// Stages reported in Result.Stage.
const (
	StageIncomplete = "incomplete"
	StageSyntax     = "syntax"
	StageType       = "type"
	StageRuntime    = "runtime"
	StageExit       = "exit"
	StageOK         = "ok"
)

// Result is the outcome of one input.
type Result struct {
	Stage    string
	Err      error
	Warnings []string
	Output   string     // what the input wrote to stdout
	Value    eval.Value // last value; never forced for display
}

// Session evaluates one input at a time.
type Session interface{ Eval(src string) Result }

// Options configures a session. The zero value is usable.
type Options struct {
	BaseDir string    // module search directory, "." when empty
	Input   io.Reader // program stdin; empty when nil
	// Judge, when set, turns a syntax error into StageIncomplete if it
	// reports that more input could fix the source.
	Judge func(src string) bool
	// Filename names input n (1-based). The default is "<repl:n>".
	Filename func(n int) string
}

func (o Options) baseDir() string {
	if o.BaseDir == "" {
		return "."
	}
	return o.BaseDir
}

func (o Options) input() io.Reader {
	if o.Input == nil {
		return strings.NewReader("")
	}
	return o.Input
}

func (o Options) filename(n int) string {
	if o.Filename == nil {
		return fmt.Sprintf("<repl:%d>", n)
	}
	return o.Filename(n)
}

// Parse parses src with the public lexer and parser. A parser panic is returned
// as a diagnostic.
func Parse(src, filename string) (prog *ast.Program, errs []string) {
	defer func() {
		if r := recover(); r != nil {
			prog, errs = nil, []string{fmt.Sprintf("parser panic: %v", r)}
		}
	}()
	p := parser.NewParser(lexer.NewLexer(src))
	p.SetFilename(filename)
	prog = p.ParseProgram()
	return prog, p.Errors()
}

// NewInferencer returns an inferencer set up like the CLI's.
func NewInferencer(baseDir string) *types.Inferencer {
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.SetModuleLoader(types.NewFileModuleLoader(baseDir).Load)
	return inf
}

type runtimeState struct {
	ev     *eval.Evaluator
	stdout *bytes.Buffer
	stderr *bytes.Buffer
}

func newRuntime(o Options, in io.Reader) *runtimeState {
	rt := &runtimeState{ev: eval.NewEvaluator(), stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	rt.ev.SetOutput(rt.stdout)
	rt.ev.SetErrorOutput(rt.stderr)
	rt.ev.SetInput(in)
	rt.ev.SetFileModuleLoader(eval.NewFileModuleLoader(o.baseDir()))
	return rt
}

func infer(inf *types.Inferencer, prog *ast.Program) (warnings []string, err error) {
	before := len(inf.Warnings())
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("inference panic: %v", r)
		}
		if all := inf.Warnings(); len(all) > before {
			for _, w := range all[before:] {
				warnings = append(warnings, w.String())
			}
		}
	}()
	return nil, inf.InferProgram(prog)
}

func (rt *runtimeState) run(res *Result, evaluate func() (eval.Value, error)) {
	rt.stdout.Reset()
	defer func() {
		if r := recover(); r != nil {
			res.Stage, res.Err = StageRuntime, fmt.Errorf("evaluation panic: %v", r)
		}
		res.Output = rt.stdout.String()
	}()
	val, err := evaluate()
	var exit *eval.ExitError
	switch {
	case errors.As(err, &exit):
		res.Stage, res.Err = StageExit, exit
	case err != nil:
		res.Stage, res.Err = StageRuntime, err
	default:
		res.Stage, res.Value = StageOK, val
	}
}

func syntaxResult(o Options, src string, errs []string) Result {
	res := Result{Stage: StageSyntax, Err: errors.New(strings.Join(errs, "\n"))}
	if o.Judge != nil && o.Judge(src) {
		res.Stage = StageIncomplete
	}
	return res
}

// Persistent (P) keeps one inferencer and one evaluator across inputs.
type Persistent struct {
	opts Options
	n    int
	Inf  *types.Inferencer
	rt   *runtimeState
}

// NewPersistent returns a P session.
func NewPersistent(o Options) *Persistent {
	return &Persistent{opts: o, Inf: NewInferencer(o.baseDir()), rt: newRuntime(o, o.input())}
}

// Evaluator exposes the session evaluator to experiments.
func (s *Persistent) Evaluator() *eval.Evaluator { return s.rt.ev }

// Eval parses, checks and, only if checking succeeds, evaluates src.
func (s *Persistent) Eval(src string) Result {
	prog, errs := Parse(src, s.opts.filename(s.n+1))
	if len(errs) > 0 {
		res := syntaxResult(s.opts, src, errs)
		if res.Stage != StageIncomplete {
			s.n++
		}
		return res
	}
	s.n++
	warnings, err := infer(s.Inf, prog)
	res := Result{Warnings: warnings}
	if err != nil {
		res.Stage, res.Err = StageType, err
		return res
	}
	s.rt.ev.SetInferencer(s.Inf)
	s.rt.run(&res, func() (eval.Value, error) { return s.rt.ev.EvalProgram(prog) })
	return res
}

// Checked (C) uses EvalCheckedProgram, the CLI path, for every input. It is a
// control showing where reuse is rejected.
type Checked struct {
	opts           Options
	shareInf       bool
	shareEvaluator bool
	n              int
	inf            *types.Inferencer
	rt             *runtimeState
}

// NewChecked returns a C session that reuses the named parts across inputs.
func NewChecked(o Options, shareInferencer, shareEvaluator bool) *Checked {
	return &Checked{opts: o, shareInf: shareInferencer, shareEvaluator: shareEvaluator}
}

// Eval runs src through the CLI's checked evaluation steps.
func (s *Checked) Eval(src string) Result {
	s.n++
	prog, errs := Parse(src, s.opts.filename(s.n))
	if len(errs) > 0 {
		return syntaxResult(s.opts, src, errs)
	}
	if s.inf == nil || !s.shareInf {
		s.inf = NewInferencer(s.opts.baseDir())
	}
	warnings, err := infer(s.inf, prog)
	res := Result{Warnings: warnings}
	if err != nil {
		res.Stage, res.Err = StageType, err
		return res
	}
	if s.rt == nil || !s.shareEvaluator {
		s.rt = newRuntime(s.opts, s.opts.input())
	}
	s.rt.run(&res, func() (eval.Value, error) { return s.rt.ev.EvalCheckedProgram(prog, s.inf) })
	return res
}

// Replay (R) re-runs every successful input plus the new one from scratch.
// Result.Output is the raw output of the whole re-run.
type Replay struct {
	opts Options
	// NewInput returns the program stdin for one re-run.
	NewInput func() io.Reader
	history  strings.Builder
}

// NewReplay returns an R session.
func NewReplay(o Options) *Replay {
	return &Replay{opts: o, NewInput: o.input}
}

// Eval concatenates history and src and runs them as one checked program.
func (s *Replay) Eval(src string) Result {
	if !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	whole := s.history.String() + src
	// "-" is what the CLI uses for a program read from stdin.
	prog, errs := Parse(whole, "-")
	if len(errs) > 0 {
		return syntaxResult(s.opts, whole, errs)
	}
	inf := NewInferencer(s.opts.baseDir())
	warnings, err := infer(inf, prog)
	res := Result{Warnings: warnings}
	if err != nil {
		res.Stage, res.Err = StageType, err
		return res
	}
	rt := newRuntime(s.opts, s.NewInput())
	rt.run(&res, func() (eval.Value, error) { return rt.ev.EvalCheckedProgram(prog, inf) })
	if res.Stage == StageOK {
		s.history.WriteString(src)
	}
	return res
}

// Peek returns the global binding name without forcing it. The public API has
// no accessor for global bindings, so this evaluates the one-element tuple
// "(name,)": tuple elements stay lazy. It is an ordinary input (it consumes an
// input number and goes through the checker) and is not used by default.
func (s *Persistent) Peek(name string) (eval.Value, Result) {
	res := s.Eval("(" + name + ",)\n")
	if t, ok := res.Value.(*eval.TupleValue); ok && len(t.Elements) == 1 {
		return t.Elements[0], res
	}
	return nil, res
}

// PendingOutput returns stdout written since the last evaluation started,
// including by code run outside Eval (for example by Value.String).
func (s *Persistent) PendingOutput() string { return s.rt.stdout.String() }
