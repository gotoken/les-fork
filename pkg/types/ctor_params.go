package types

import (
	"strings"

	"les/pkg/ast"
)

// ctorParam is a parameter of a struct constructor: one of init, or a field
// that is not embedded if the struct has no init.
type ctorParam struct {
	name     string
	required bool
	variadic bool
}

// newCtorParams returns the constructor parameters of s, in the order of the
// argument types of its init method type, and whether s declares init.
func newCtorParams(s *ast.StructDef) (params []ctorParam, hasInit bool) {
	params = []ctorParam{}
	for _, m := range s.Methods {
		if m.Name != "init" {
			continue
		}
		for _, p := range m.Params {
			if p.Name == "self" {
				continue
			}
			params = append(params, ctorParam{p.Name, p.DefaultValue == nil, p.IsVariadic})
		}
		return params, true
	}
	for _, f := range s.Fields {
		if !f.IsEmbedded {
			params = append(params, ctorParam{f.Name, f.DefaultValue == nil, false})
		}
	}
	return params, false
}

// bindCtorArgs matches args with the constructor parameters of st as the
// evaluator does. Positional arguments go to the parameters of init that are
// not given by name; without init they go to the fields in order, whether or
// not a field is also given by name. It returns the index of the parameter for
// each positional argument and the names of the required parameters that get no
// argument. If positional arguments outnumber the free parameters, the positions
// are returned unchanged.
//
// firstT is the type of the first of several arguments if that one is
// positional, or nil if it is not known. If it allows an instance of st, the
// argument can turn out at run time to be the base of a copy-update. Then the
// positions are returned unchanged and nothing is missing.
func bindCtorArgs(st *StructType, args []ast.Expr, firstT Type) (slots []int, missing []string) {
	if st.GenericOrigin != nil {
		st = st.GenericOrigin
	}
	named := map[string]bool{}
	for _, arg := range args {
		if n, ok := arg.(*ast.NamedArgExpr); ok {
			named[n.Name] = true
		} else {
			slots = append(slots, len(slots))
		}
	}
	if st.ctorParams == nil {
		return slots, nil
	}
	if len(args) >= 2 {
		if _, isNamed := args[0].(*ast.NamedArgExpr); !isNamed && mayBeInstance(firstT, st) {
			return slots, nil
		}
	}
	next := 0
	for i, p := range st.ctorParams {
		if p.variadic {
			for ; next < len(slots); next++ {
				slots[next] = i
			}
			break
		}
		given := named[p.name]
		if next < len(slots) && !(given && st.hasInitDef) {
			slots[next] = i
			next++
		} else if !given && p.required {
			missing = append(missing, p.name)
		}
	}
	if next < len(slots) {
		// More positional arguments than free parameters: the evaluator drops the
		// rest. Nothing is missing, and the types are checked by position.
		for i := range slots {
			slots[i] = i
		}
	}
	return slots, missing
}

// mayBeInstance reports whether a value of static type t can be an instance of
// the struct declared as origin.
func mayBeInstance(t Type, origin *StructType) bool {
	switch typ := t.(type) {
	case PrimType:
		return typ == TypeUnknown
	case *TupleType, *DictType, *FuncType:
		return false
	case *StructType:
		return sameStructDecl(typ, origin)
	case *UnionType:
		for _, m := range typ.Members {
			if mayBeInstance(m, origin) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// missingArgsMessage describes the required parameters that get no argument.
func missingArgsMessage(st *StructType, missing []string) string {
	plural := ""
	if len(missing) > 1 {
		plural = "s"
	}
	return "struct '" + st.Name + "' constructor is missing required argument" + plural + " '" + strings.Join(missing, "', '") + "'"
}
