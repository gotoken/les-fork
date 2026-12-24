package eval

import (
	"fmt"
	"maps"
	"slices"

	"les/pkg/ast"
	"les/pkg/elab"
	"les/pkg/parser"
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

// FailedStatement selects what a top-level statement that did not complete
// leaves behind. New names and module registrations are always removed, because
// the checker keeps none of them. The policies exist for comparison.
type FailedStatement uint8

const (
	// Everything that the statement bound is reverted. Code of the statement
	// that is still reachable keeps seeing the top scope as it was when the
	// statement failed.
	FailedIsolates FailedStatement = iota
	// Assignments to existing names stay. Code of the statement looks names up
	// in the shared scope, so it finds a later binding of a removed name.
	FailedKeeps
	// Assignments are reverted; code of the statement uses the shared scope.
	FailedRestores
	// Assignments stay. Code of the statement keeps the new names that the
	// statement had bound and finds all others in the shared scope.
	FailedKeepsCaptured
)

// SetFailedStatement selects the policy of EvalNext.
func (ev *Evaluator) SetFailedStatement(p FailedStatement) { ev.failedStatement = p }

// statementChanges lists what the current top-level statement did to the top
// scope, so that it can be undone if the statement does not complete.
type statementChanges struct {
	env      *Environment     // scope of the statement
	bindings map[string]Value // value before the statement; nil if the name was new
	modules  []moduleChange   // registered, in order
}

// moduleChange is one registration; old is nil if the name was new.
type moduleChange struct {
	name string
	old  *ModuleValue
}

// begin returns the scope for the next top-level statement. It shares the
// bindings of top, but code of the statement refers to a scope of its own, which
// can be separated from top later.
func (c *statementChanges) begin(top *Environment) *Environment {
	clear(c.bindings)
	c.modules = c.modules[:0]
	env := *top
	c.env = &env
	return c.env
}

func (c *statementChanges) binding(store map[string]Value, name string) {
	if _, ok := c.bindings[name]; !ok {
		c.bindings[name] = store[name]
	}
}

// undo reverts the statement that did not complete.
func (c *statementChanges) undo(top *Environment, policy FailedStatement) {
	if policy == FailedIsolates && c.env != nil {
		// The parent stays the scope of the builtins. A name that the statement
		// declares but had not bound yet thus stays undefined for its code.
		c.env.store, c.env.modules = maps.Clone(top.store), maps.Clone(top.modules)
	}
	own := NewEnvironment(top)
	for name, old := range c.bindings {
		if old == nil {
			own.store[name] = top.store[name]
		}
		switch {
		case old == nil:
			delete(top.store, name)
		case policy == FailedRestores || policy == FailedIsolates:
			top.store[name] = old
		}
	}
	for _, m := range slices.Backward(c.modules) {
		if _, ok := own.modules[m.name]; !ok {
			own.modules[m.name] = top.modules[m.name]
		}
		if m.old == nil {
			delete(top.modules, m.name)
		} else {
			top.modules[m.name] = m.old
		}
	}
	if env := c.env; env != nil && policy == FailedKeepsCaptured {
		env.store, env.modules, env.parent = own.store, own.modules, top
	}
}

// EvalNext evaluates one input of a session. prog and inf must satisfy the
// conditions of EvalCheckedProgram, and inf is normally obtained from the
// previous input's inferencer with Next or NextAfter. The first call requires a
// fresh evaluator; afterwards only EvalNext may be used.
//
// Bindings and modules are shared by all inputs. File name, inference snapshot
// and type evidence belong to the input, so closures and thunks keep their own.
func (ev *Evaluator) EvalNext(prog *ast.Program, inf *types.Inferencer) (EvalResult, error) {
	return ev.evalNext(prog, inf, nil)
}

// EvalNextFile is EvalNext for f.Program. Thunks made by f can be described if
// f has ranges.
func (ev *Evaluator) EvalNextFile(f *parser.File, inf *types.Inferencer) (EvalResult, error) {
	return ev.evalNext(f.Program, inf, f)
}

func (ev *Evaluator) evalNext(prog *ast.Program, inf *types.Inferencer, f *parser.File) (EvalResult, error) {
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
	ev.globalEnv.evidence.source = newSourceText(f)
	if ev.fileModuleLoader != nil {
		ev.fileModuleLoader.setTypeCatalog(cat)
		if f != nil && f.Ranges != nil {
			ev.fileModuleLoader.ranges = true
		}
		if ev.importCheck != ImportUnchecked {
			ev.fileModuleLoader.reread = ev.importCheck == ImportRereads
			ev.ctrl.checkedLoad = ev.fileModuleLoader.load
		}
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
	// complete, so its effect on the top scope is undone.
	changes := &statementChanges{bindings: make(map[string]Value)}
	view.changes = changes

	var res EvalResult
	val, err := ev.evalProgramIn(view, prog, &res.Executed)
	view.changes = nil
	if err != nil && res.Executed < len(prog.Body) {
		changes.undo(view, ev.failedStatement)
	}
	if changes.env != nil {
		changes.env.changes = nil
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

// Versions returns the versions of the modules that have been evaluated.
func (fml *FileModuleLoader) Versions() map[string]*types.CheckedModule {
	m := make(map[string]*types.CheckedModule)
	for path, mod := range fml.cache {
		if mod.checked != nil {
			m[path] = mod.checked
		}
	}
	return m
}

// Loaded reports whether the module at path has been evaluated.
func (fml *FileModuleLoader) Loaded(path string) bool {
	_, ok := fml.cache[path]
	return ok
}
