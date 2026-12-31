package eval

import (
	"les/pkg/ast"
	"les/pkg/elab"
	"les/pkg/typerep"
)

// typeEvidenceReason records why a nominal check was or was not decided by
// elaborated information. The observer is optional and never changes behavior.
// In particular, Unknown and unsupported cases retain the previous predicate.
type typeEvidenceReason uint8

const (
	evidenceDecided typeEvidenceReason = iota
	evidenceNoInfo
	evidenceUnrecordedPattern
	evidenceLegacyPattern
	evidenceMissingDeclaration
	evidenceUnrepresentableTarget
	evidenceUnboundTarget
	evidenceMissingActual
	evidenceMissingStatic
	evidenceUnsupportedComparison
)

type typeEvidenceEvent struct {
	file    string
	expr    ast.Expr
	index   int
	pattern string
	kind    elab.PatternKind
	reason  typeEvidenceReason
}

// checkObservedPattern prefers declaration evidence when the type checker has
// already resolved a nominal pattern. It never uses a thunk's static type as
// its dynamic type and never forces a payload to obtain metadata.
func (env *Environment) checkObservedPattern(val Value, e ast.Expr, index int, annot string) bool {
	env = env.patternScope(annot)
	if env.typeInfo() == nil {
		if observe := env.typeObserver(); observe != nil {
			observe(typeEvidenceEvent{env.Filename, e, index, annot, elab.PatternAbsent, evidenceNoInfo})
		}
		return checkValueMatchesType(val, annot, env)
	}
	return checkValueMatchesTypeObserved(val, annot, func(v Value, text string) (bool, bool) {
		p := env.typeInfo().Pattern(e, index, text)
		yes, reason := env.matchTypeEvidence(v, p)
		if observe := env.typeObserver(); observe != nil {
			observe(typeEvidenceEvent{env.Filename, e, index, text, p.Kind, reason})
		}
		return yes, reason == evidenceDecided
	}, env)
}

func (env *Environment) matchTypeEvidence(v Value, p elab.Pattern) (bool, typeEvidenceReason) {
	switch p.Kind {
	case elab.PatternAbsent:
		return false, evidenceUnrecordedPattern
	case elab.PatternLegacy:
		return false, evidenceLegacyPattern
	}
	target := env.typeInfo().Registry().Resolve(p.Expr, env.typeBindings())
	decl := p.Decl
	if !decl.Valid() {
		decl = typerep.NamedIdentity(target)
	}
	missingTarget := func() typeEvidenceReason {
		if p.Kind == elab.PatternNamed && !p.Decl.Valid() {
			return evidenceMissingDeclaration
		}
		if !p.Expr.Available() {
			return evidenceUnrepresentableTarget
		}
		return evidenceUnboundTarget
	}
	if !decl.Valid() && !target.Known() {
		return false, missingTarget()
	}
	compare := func(rep typerep.Rep, overlap bool) (bool, typeEvidenceReason) {
		if !target.Known() {
			return false, missingTarget()
		}
		if !rep.Known() {
			return false, evidenceMissingActual
		}
		var yes, known bool
		if overlap {
			yes, known = typerep.NominalOverlap(rep, target)
		} else {
			yes, known = typerep.NominalAssignable(rep, target)
		}
		if !known {
			return false, evidenceUnsupportedComparison
		}
		return yes, evidenceDecided
	}
	actual, evaluated := PeekEvaluated(v)
	if !evaluated {
		// Preserve the existing conservative overlap rule for nested lazy values.
		for th, ok := v.(*Thunk); ok; th, ok = v.(*Thunk) {
			if rep := th.staticType.Resolve(); rep.Known() {
				return compare(rep, true)
			}
			if !th.Evaluated {
				break
			}
			v = th.Value
		}
		return false, evidenceMissingStatic
	}
	if si, ok := actual.(*StructInstance); ok {
		if decl.Valid() && si.Def != nil && si.Def.declRep.Valid() {
			if si.Def.declRep != decl {
				return false, evidenceDecided
			}
			if p.Bare {
				return true, evidenceDecided
			}
		}
		return compare(si.typeRep(), false)
	}
	if decl.Valid() {
		return false, evidenceDecided
	}
	return compare(primitiveTypeRep(env.typeInfo().Registry(), actual), false)
}

// Only concrete primitive values are projected here; no field or thunk is forced.
func primitiveTypeRep(registry *typerep.Registry, v Value) typerep.Rep {
	var name string
	switch v.(type) {
	case IntValue:
		name = "Int"
	case FloatValue:
		name = "Float"
	case StringValue:
		name = "String"
	case BytesValue:
		name = "Bytes"
	case BoolValue:
		name = "Bool"
	case NilValue:
		name = "Nil"
	case *RegexValue:
		name = "Regex"
	case *MatchValue:
		name = "Match"
	}
	return registry.Resolve(typerep.Primitive(name), typerep.Bindings{})
}
