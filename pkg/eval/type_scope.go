package eval

import (
	"les/pkg/ast"
	"les/pkg/types"
)

// declaredTypes returns the static types of the structs and interfaces that the
// names in annot refer to from env, where they are known. Type inference keeps
// only the declarations of a file, so annotations read at run time have to see
// these first: a local declaration hides one of the file. Type parameters and
// Self have the types bound in env.
func (env *Environment) declaredTypes(annot string) map[string]types.Type {
	res := make(map[string]types.Type)
	if env == nil {
		return res
	}
	for _, name := range unqualifiedNames(annot) {
		if t := env.namedType(name); t != nil {
			res[name] = t
		} else if t := env.declaredType(name); t != nil {
			res[name] = t
		}
	}
	return res
}

// declaredType returns the static type of the nearest struct or interface
// declared as name, or nil if it is not known.
func (env *Environment) declaredType(name string) types.Type {
	for cur := env; cur != nil; cur = cur.parent {
		v, ok := cur.store[name]
		if !ok {
			continue
		}
		if evaluated, isEval := PeekEvaluated(v); isEval {
			v = evaluated
		}
		switch def := v.(type) {
		case *StructDefValue:
			st, _ := def.StructType.(*types.StructType)
			if st == nil || def.Name != name {
				return nil
			}
			return st
		case *InterfaceDefValue:
			it, _ := def.InterfaceType.(*types.InterfaceType)
			if it == nil || def.Name != name {
				return nil
			}
			return it
		}
	}
	return nil
}

// unqualifiedNames returns the identifiers in annot that are not part of a
// module-qualified name.
func unqualifiedNames(annot string) []string {
	var names []string
	runes := []rune(annot)
	isQualifier := func(i int) bool {
		return i >= 0 && i+1 < len(runes) && runes[i] == ':' && runes[i+1] == ':'
	}
	for i := 0; i < len(runes); {
		if next := ast.SkipRegexInTypeAnnot(runes, i); runes[i] == '/' && next > i {
			i = next
			continue
		}
		if !isIdentStart(runes[i]) {
			i++
			continue
		}
		start := i
		for i < len(runes) && isIdentPart(runes[i]) {
			i++
		}
		if !isQualifier(start-2) && !isQualifier(i) {
			names = append(names, string(runes[start:i]))
		}
	}
	return names
}
