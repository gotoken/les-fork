package eval

import (
	"les/pkg/ast"
	"les/pkg/typerep"
)

// checkObservedPattern prefers declaration evidence when the type checker has
// already resolved a nominal pattern. It never uses a thunk's static type as
// its dynamic type and never forces a payload to obtain metadata.
// Unsupported/absent evidence deliberately uses the existing predicate.
func (env *Environment) checkObservedPattern(val Value, e ast.Expr, index int, annot string) bool {
	if env.elaboration == nil {
		return checkValueMatchesType(val, annot, env)
	}
	return checkValueMatchesTypeObserved(val, annot, func(v Value, text string) (bool, bool) {
		p := env.elaboration.Pattern(e, index, text)
		target := typerep.Resolve(p.Expr, env.typeBindings)
		decl := p.Decl
		if !decl.Valid() {
			decl = typerep.NamedDeclaration(target)
		}
		if !decl.Valid() && !target.Known() {
			return false, false
		}
		actual, evaluated := PeekEvaluated(v)
		if !evaluated {
			// Preserve the existing conservative overlap rule for nested lazy values.
			// Never confuse a thunk's static evidence with its eventual dynamic type.
			for th, ok := v.(*Thunk); ok; th, ok = v.(*Thunk) {
				if th.staticRep.Known() {
					return typerep.NominalOverlap(th.staticRep, target)
				}
				if !th.Evaluated {
					break
				}
				v = th.Value
			}
			return false, false
		}
		if si, ok := actual.(*StructInstance); ok {
			if decl.Valid() && si.Def != nil && si.Def.declRep.Valid() {
				if si.Def.declRep != decl {
					return false, true
				}
				if p.Bare {
					return true, true
				}
			}
			return typerep.NominalAssignable(si.typeRep(), target)
		}
		if decl.Valid() {
			return false, true
		}
		return typerep.NominalAssignable(primitiveTypeRep(actual), target)
	}, env)
}

// Only concrete primitive values are projected here; no field or thunk is forced.
func primitiveTypeRep(v Value) typerep.Rep {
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
	return typerep.Resolve(typerep.Primitive(name), typerep.Bindings{})
}
