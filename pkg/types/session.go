package types

import (
	"maps"

	"les/pkg/ast"
)

// This file holds the experimental support for checking a sequence of inputs,
// each with its own inference snapshot.

// Next returns an inferencer for the following input. It starts from the
// top-level bindings and modules of inf and has its own expression maps,
// warnings and checked state, so discarding it rolls the next input back.
// Type objects are shared with inf. It returns nil if inference on inf failed.
func (inf *Inferencer) Next() *Inferencer {
	if inf == nil || inf.failed {
		return nil
	}
	n := &Inferencer{
		nextVarID:         inf.nextVarID,
		scope:             inf.scope.Clone(),
		modules:           maps.Clone(inf.modules),
		registeredModules: maps.Clone(inf.registeredModules),
		moduleLoader:      inf.moduleLoader,
		imports:           maps.Clone(inf.imports),
		ExprTypes:         make(map[ast.Expr]Type),
		StmtTypes:         make(map[ast.Stmt]Type),
		CallTypeArgs:      make(map[ast.Expr][]Type),
		SkipFieldScope:    make(map[ast.Expr]bool),
		TypeAppExprs:      make(map[*ast.IndexExpr]bool),
		lambdaParamTypes:  make(map[*ast.LambdaExpr][]Type),
		filename:          inf.filename,
		warnUnknown:       inf.warnUnknown,
		warnRedundant:     inf.warnRedundant,
		anonymousModule:   inf.anonymousModule,
		legacyEvaluation:  inf.legacyEvaluation,
	}
	if inf.PatternTypes != nil {
		n.EnableTypeEvidence()
	}
	if inf.journal != nil {
		n.EnableStatementSnapshots()
	}
	return n
}

// EnableStatementSnapshots makes InferProgram remember what each top-level
// statement changed, so that NextAfter can be used. Call it before inference.
func (inf *Inferencer) EnableStatementSnapshots() {
	if inf.journal == nil {
		inf.journal = &sessionJournal{}
	}
}

// NextAfter is like Next, but keeps only the declarations and imports made by
// the first n top-level statements of the inferred program, for use when
// evaluation stopped at statement n. Nothing is inferred again, so declaration
// IDs are unchanged. It returns nil without EnableStatementSnapshots, after a
// failed inference, or if n is out of range.
func (inf *Inferencer) NextAfter(n int) *Inferencer {
	if inf == nil || inf.journal == nil || n < 0 || n > len(inf.journal.marks) {
		return nil
	}
	next := inf.Next()
	if next == nil || n == len(inf.journal.marks) {
		return next
	}
	undo := inf.journal.undo
	for i := len(undo) - 1; i >= inf.journal.marks[n]; i-- {
		undo[i](next)
	}
	return next
}

// Compact reduces what an inferencer keeps after its successor has taken over:
// evaluating code of its input only looks up type names, so the other top-level
// bindings are dropped. Without this every input that is kept alive by a closure
// or thunk holds all bindings made before it. Next and NextAfter return nil
// afterwards.
func (inf *Inferencer) Compact() {
	old := inf.scope
	scope := NewScope(old.parent)
	for name := range old.typeNames {
		_ = scope.DeclareType(name, old.bindings[name])
	}
	inf.scope, inf.journal, inf.failed = scope, nil, true
}

// sessionJournal records how to revert top-level changes, in order.
type sessionJournal struct {
	undo  []func(*Inferencer) // applied to the successor
	marks []int               // len(undo) at the start of each top-level statement
}

func (j *sessionJournal) saveBinding(s *Scope, name string) {
	typ, bound := s.bindings[name]
	declared, isType := s.declared[name], s.typeNames[name]
	j.undo = append(j.undo, func(n *Inferencer) {
		sc := n.scope
		if bound {
			sc.bindings[name] = typ
		} else {
			delete(sc.bindings, name)
		}
		if declared {
			sc.declared[name] = true
		} else {
			delete(sc.declared, name)
		}
		if !isType {
			delete(sc.typeNames, name)
		}
	})
}

func (inf *Inferencer) setModule(name string, mod *ModuleType) {
	if inf.journal != nil {
		old, ok := inf.modules[name]
		inf.journal.undo = append(inf.journal.undo, func(n *Inferencer) {
			if ok {
				n.modules[name] = old
			} else {
				delete(n.modules, name)
			}
		})
	}
	inf.modules[name] = mod
}

// Retain drops the cached modules for which keep returns false, so that they
// are read and checked again by the next import.
func (fml *FileModuleLoader) Retain(keep func(path string) bool) {
	maps.DeleteFunc(fml.cache, func(path string, _ *ModuleType) bool { return !keep(path) })
}
