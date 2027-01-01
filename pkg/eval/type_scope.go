package eval

import (
	"slices"

	"les/pkg/ast"
	"les/pkg/types"
)

// declaredTypes returns the static types of the structs and interfaces that the
// names in annot refer to from env, where they are known. Type inference keeps
// only the declarations of a file, so annotations read at run time have to see
// these first: a local declaration hides one of the file.
func (env *Environment) declaredTypes(annot string) map[string]types.Type {
	res := make(map[string]types.Type)
	if env == nil {
		return res
	}
	for _, name := range unqualifiedNames(annot) {
		if env.namedByTypeArg(name) {
			// A type argument is text written by a caller, which may mean another
			// declaration than any seen from here: structs are compared by name.
			if st, ok := env.fileType(name).(*types.StructType); ok {
				res[name] = st.ByName()
			}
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

// instanceTypeArg returns the i-th type argument of si as a type. The text does
// not tell which declaration a name means, and env need not be where it was
// written. The type of a specialised struct tells; without it, the
// declarations of the file come first.
func instanceTypeArg(si *StructInstance, i int, env *Environment) (types.Type, error) {
	text := si.TypeArgs[i]
	if st, ok := si.Def.StructType.(*types.StructType); ok && i < len(st.TypeArgs) && st.TypeArgs[i].String() == text {
		return st.TypeArgs[i], nil
	}
	if env != nil {
		if t := env.fileType(text); t != nil {
			return t, nil
		}
	}
	return parseTypeAnnotInEnv(text, env)
}

// fileType returns the type that name has in the file, or nil.
func (env *Environment) fileType(name string) types.Type {
	if inf, ok := env.Inferencer.(*types.Inferencer); ok {
		if t, err := inf.ParseTypeAnnot(name); err == nil {
			return t
		}
	}
	return nil
}

// namedByTypeArg reports whether name occurs in a type argument bound in env or
// in a scope around it.
func (env *Environment) namedByTypeArg(name string) bool {
	for cur := env; cur != nil && !cur.literalTypes; cur = cur.parent {
		for _, arg := range cur.typeArgs.args {
			if slices.Contains(unqualifiedNames(arg.text), name) {
				return true
			}
		}
	}
	return false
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

// patternScope returns the scope for testing against annot. If annot uses no
// type parameter, nothing in it is text of a caller, so its names mean what
// they mean here even where a type argument contains the same name.
func (env *Environment) patternScope(annot string) *Environment {
	if !env.hasTypeArgs() {
		return env
	}
	for _, name := range unqualifiedNames(annot) {
		if _, ok := env.lookupTypeArg(name); ok || name == "Self" {
			return env
		}
	}
	scope := NewEnvironment(env)
	scope.literalTypes = true
	return scope
}
