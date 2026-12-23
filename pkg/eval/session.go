package eval

import (
	"fmt"
	"slices"

	"les/pkg/ast"
	"les/pkg/elab"
	"les/pkg/types"
)

// This file holds the experimental support for evaluating a sequence of checked
// inputs with one evaluator.

// EvalResult is the outcome of EvalNext.
type EvalResult struct {
	Value    Value // value of the last statement, not forced; nil on error
	Executed int   // top-level statements that completed
}

type evalSession struct{ catalog *elab.Catalog }

// statementChanges lists what the current top-level statement did to the top
// scope that is undone if it does not complete.
type statementChanges struct {
	names   []string       // newly bound
	modules []moduleChange // registered, in order
}

// moduleChange is one registration; old is nil if the name was new.
type moduleChange struct {
	name string
	old  *ModuleValue
}

// EvalNext evaluates one input of a session. prog and inf must satisfy the
// conditions of EvalCheckedProgram, and inf is normally obtained from the
// previous input's inferencer with Next or NextAfter. The first call requires a
// fresh evaluator; afterwards only EvalNext may be used.
//
// Bindings and modules are shared by all inputs. File name, inference snapshot
// and type evidence belong to the input, so closures and thunks keep their own.
func (ev *Evaluator) EvalNext(prog *ast.Program, inf *types.Inferencer) (EvalResult, error) {
	if !inf.CheckedProgram(prog) {
		return EvalResult{}, fmt.Errorf("checked evaluation requires a successful inference snapshot of this program with type evidence enabled")
	}
	if ev.session == nil {
		if ev.checkedRun || ev.inferencer != nil || (ev.fileModuleLoader != nil && len(ev.fileModuleLoader.cache) != 0) {
			return EvalResult{}, fmt.Errorf("checked evaluation requires a fresh evaluator and module loader")
		}
		ev.session = &evalSession{catalog: elab.NewCatalog()}
		ev.checkedRun = true // rejects EvalProgram and EvalCheckedProgram
	}
	cat := ev.session.catalog
	ev.SetInferencer(inf)
	ev.setElaboration(cat.Elaborate(inf))
	ev.globalEnv.evidence.names = make(map[ast.Expr][]string)
	if ev.fileModuleLoader != nil {
		ev.fileModuleLoader.setTypeCatalog(cat)
	}

	g := ev.globalEnv
	view := NewEnvironment(ev.builtinsEnv)
	view.store, view.modules = g.store, g.modules
	view.Loader, view.Inferencer, view.evidence = g.Loader, inf, g.evidence
	view.Filename = g.Filename
	if prog.Filename != "" {
		view.Filename = prog.Filename
	}

	// The checker keeps no declaration or import of a statement that does not
	// complete, so the names that it added are removed and the module table is
	// restored. Assignments to existing names stay.
	changes := &statementChanges{}
	view.changes = changes

	var res EvalResult
	val, err := ev.evalProgramIn(view, prog, &res.Executed)
	view.changes = nil
	for _, name := range changes.names {
		delete(view.store, name)
	}
	for _, c := range slices.Backward(changes.modules) {
		if c.old == nil {
			delete(view.modules, c.name)
		} else {
			view.modules[c.name] = c.old
		}
	}
	if err == nil {
		res.Value = val
	}
	return res, err
}

// defaultScope returns the scope for a default expression of an init parameter,
// which is evaluated in the caller's scope env. In a session the expression may
// come from another input than the caller, so it needs the inference snapshot,
// evidence and file name of the input that declared the struct in def.
// Outside a session env is returned unchanged.
func (env *Environment) defaultScope(def *Environment) *Environment {
	if env.evidence == nil || env.evidence.names == nil || def == nil ||
		def.evidence == nil || def.evidence.names == nil || def.evidence.info == env.evidence.info {
		return env
	}
	scope := NewEnvironment(env)
	evidence := *def.evidence
	evidence.bindings = env.evidence.bindings
	scope.evidence, scope.Inferencer, scope.Filename = &evidence, def.Inferencer, def.Filename
	return scope
}

// Lookup returns the value of a top-level binding made by the program, without
// forcing it.
func (ev *Evaluator) Lookup(name string) (Value, bool) {
	v, ok := ev.globalEnv.store[name]
	return v, ok
}

// Loaded reports whether the module at path has been evaluated.
func (fml *FileModuleLoader) Loaded(path string) bool {
	_, ok := fml.cache[path]
	return ok
}
