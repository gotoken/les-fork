package eval

import (
	"les/pkg/ast"
	"les/pkg/elab"
	"les/pkg/typerep"
)

// evidenceScope is shared by ordinary lexical environments. Only a new
// module or a call introducing type bindings needs a different scope.
// The optional observer is used by tests, not by production callers.
type evidenceScope struct {
	info     *elab.Info
	bindings typerep.Bindings
	observer func(typeEvidenceEvent)
	// names caches referencedNames for the AST of one session input, so that
	// it is released with that input. nil means the process-wide cache.
	names map[ast.Expr][]string
	// source locates the expressions of one input or module in its text, or nil.
	source *sourceText
}

func (env *Environment) typeInfo() *elab.Info {
	if env == nil || env.evidence == nil {
		return nil
	}
	return env.evidence.info
}
func (env *Environment) typeBindings() typerep.Bindings {
	if env == nil || env.evidence == nil {
		return typerep.Bindings{}
	}
	return env.evidence.bindings
}
func (env *Environment) typeObserver() func(typeEvidenceEvent) {
	if env == nil || env.evidence == nil {
		return nil
	}
	return env.evidence.observer
}
func (env *Environment) setTypeInfo(info *elab.Info) {
	observer := env.typeObserver()
	if info == nil && observer == nil {
		env.evidence = nil
		return
	}
	env.evidence = &evidenceScope{info: info, observer: observer}
}
func (env *Environment) setTypeObserver(observer func(typeEvidenceEvent)) {
	env.evidence = &evidenceScope{info: env.typeInfo(), bindings: env.typeBindings(), observer: observer}
}
func (env *Environment) extendTypeBindings(ids []typerep.ID, args []typerep.Rep) {
	if len(ids) == 0 || env.evidence == nil {
		return
	}
	e := *env.evidence
	e.bindings = e.bindings.Extend(ids, args)
	env.evidence = &e
}
