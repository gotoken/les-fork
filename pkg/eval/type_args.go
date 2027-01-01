package eval

import (
	"strings"

	"les/pkg/ast"
	"les/pkg/types"
)

// typeArg is a type argument at run time: the text that names it, which is what
// a program can see, and the type it means. typ is nil if only the text is
// known, so that its names have to be looked up where it is used.
type typeArg struct {
	text string
	typ  types.Type
}

// typeArgScope holds the type parameters that a scope introduces and the
// argument of each.
type typeArgScope struct {
	params []ast.TypeParam
	args   []typeArg
}

var unknownTypeArg = typeArg{text: "Unknown"}

// pairTypeArgs pairs the text of type arguments with their types, which may be
// missing.
func pairTypeArgs(texts []string, typs []types.Type) []typeArg {
	if len(texts) == 0 {
		return nil
	}
	args := make([]typeArg, len(texts))
	for i, s := range texts {
		args[i].text = s
		if i < len(typs) {
			args[i].typ = typs[i]
		}
	}
	return args
}

// splitTypeArgs is the inverse of pairTypeArgs.
func splitTypeArgs(args []typeArg) ([]string, []types.Type) {
	texts := make([]string, len(args))
	typs := make([]types.Type, len(args))
	for i, a := range args {
		texts[i], typs[i] = a.text, a.typ
	}
	return texts, typs
}

// closedType returns t if it is a known type in which no type parameter or Self
// is left, and nil otherwise.
func closedType(t types.Type) types.Type {
	if t == nil || t == types.TypeUnknown || types.ContainsSelfOrParam(t) {
		return nil
	}
	return t
}

// completeTypeArgs returns one argument for each of params: the given one, or
// the default, whose names are looked up in scope, or Unknown. self, if not
// nil, returns what Self means in a default.
func completeTypeArgs(params []ast.TypeParam, args []typeArg, scope *Environment, self func() typeArg) []typeArg {
	res := make([]typeArg, len(params))
	var b *typeArgBinder
	for i, tp := range params {
		switch {
		case i < len(args) && strings.TrimSpace(args[i].text) != "":
			res[i] = args[i]
		case tp.Default != "":
			if b == nil {
				b = newTypeArgBinder(scope, params[:i], res)
				if self != nil {
					b.bind("Self", self())
				}
			}
			res[i] = b.resolve(tp.Default)
		default:
			res[i] = unknownTypeArg
		}
		if b != nil {
			b.bind(tp.Name, res[i])
		}
	}
	return res
}

// typeArgBinder reads type arguments written in a declaration in terms of its
// type parameters.
type typeArgBinder struct {
	scope *Environment
	texts map[string]string
	typs  map[string]types.Type
}

func newTypeArgBinder(scope *Environment, params []ast.TypeParam, args []typeArg) *typeArgBinder {
	b := &typeArgBinder{scope: scope, texts: make(map[string]string), typs: make(map[string]types.Type)}
	for i, tp := range params {
		b.bind(tp.Name, args[i])
	}
	return b
}

func (b *typeArgBinder) bind(name string, arg typeArg) {
	if arg.text == "" {
		return
	}
	b.texts[name], b.typs[name] = arg.text, arg.typ
	if arg.typ == nil {
		// Must not be taken for another type of that name.
		b.typs[name] = &types.TypeParamType{Name: name}
	}
}

func (b *typeArgBinder) resolve(annot string) typeArg {
	t, _ := typeInScope(annot, b.scope, b.typs)
	return typeArg{text: substituteTypeString(annot, b.texts), typ: closedType(t)}
}

// embeddedTypeArgs returns the type arguments declared by def for a struct it
// embeds, where args are those of def.
func (def *StructDefValue) embeddedTypeArgs(declared []string, args []typeArg) []typeArg {
	params := make([]typeArg, len(def.TypeParams))
	for i := range params {
		params[i] = unknownTypeArg
		if i < len(args) {
			params[i] = args[i]
		}
	}
	b := newTypeArgBinder(def.Env, def.TypeParams, params)
	b.bind("Self", def.instanceType(params))
	res := make([]typeArg, len(declared))
	for i, a := range declared {
		res[i] = b.resolve(a)
	}
	return res
}

// instanceType returns the type of the instances of def with the given type
// arguments.
func (def *StructDefValue) instanceType(args []typeArg) typeArg {
	texts, typs := splitTypeArgs(args)
	res := typeArg{text: def.Name}
	if len(args) > 0 {
		res.text = def.Name + "[" + strings.Join(texts, ", ") + "]"
	}
	if st, ok := def.StructType.(*types.StructType); ok {
		for i, t := range typs {
			if t == nil {
				typs[i] = types.TypeUnknown
			}
		}
		res.typ = closedType(types.InstantiateStruct(st, typs))
	}
	return res
}

// argTypes returns the types of the type arguments of si; those not known are
// Unknown.
func (memo typeArgsMemo) argTypes(si *StructInstance) []types.Type {
	args := memo.typeArgs(si)
	res := make([]types.Type, len(si.Def.TypeParams))
	for i := range res {
		res[i] = types.TypeUnknown
		if i >= len(args) {
			continue
		}
		if args[i].typ != nil {
			res[i] = args[i].typ
		} else if t, ok := typeInScope(args[i].text, si.Def.Env, nil); ok {
			// As in bindMethod, so that Self agrees with the method types.
			res[i] = t
		}
	}
	return res
}

// paramTypes returns the types of the type parameters of si.
func (si *StructInstance) paramTypes() map[string]types.Type {
	res := make(map[string]types.Type, len(si.Def.TypeParams))
	for i, t := range typeArgsMemo(nil).argTypes(si) {
		res[si.Def.TypeParams[i].Name] = t
	}
	return res
}

// typeOf returns the type of val, in which the parts that are not known are
// Unknown. It forces nothing.
func (memo typeArgsMemo) typeOf(val Value) types.Type {
	return builtinTypeOf(val, func(v Value) types.Type {
		switch p := v.(type) {
		case *StructInstance:
			st, ok := p.Def.StructType.(*types.StructType)
			if !ok {
				return types.TypeUnknown
			}
			if len(st.TypeParams) == 0 || len(st.TypeArgs) > 0 {
				return st
			}
			return types.InstantiateStruct(st, memo.argTypes(p))
		case *Closure:
			if ft, ok := p.FuncType.(*types.FuncType); ok && ft != nil {
				return ft
			}
		case *BuiltinFunc:
			if ft, ok := p.FuncType.(*types.FuncType); ok && ft != nil {
				return ft
			}
		case *StructDefValue:
			if st, ok := p.StructType.(*types.StructType); ok && st.Methods["init"] != nil {
				return st.Methods["init"]
			}
		}
		return types.TypeUnknown
	})
}

// receiverType returns the type that Self stands for when val is the receiver,
// and whether it is known.
func receiverType(val Value) (types.Type, bool) {
	t := typeArgsMemo(nil).typeOf(val)
	if si, ok := val.(*StructInstance); ok {
		if t == types.TypeUnknown {
			return &types.TypeParamType{Name: si.Def.Name}, false
		}
		return t, true
	}
	return t, closedType(t) != nil
}

// selfType returns the type of the receiver bound to self in env, or nil.
func (env *Environment) selfType() types.Type {
	if selfVal, found := env.Get("self"); found && selfVal != nil {
		if t, ok := receiverType(Force(selfVal)); ok {
			return t
		}
	}
	return nil
}

// knownTypes returns the types of args, with Unknown for those not known.
func knownTypes(args []typeArg) []types.Type {
	res := make([]types.Type, len(args))
	for i, a := range args {
		res[i] = a.typ
		if a.typ == nil {
			res[i] = types.TypeUnknown
		}
	}
	return res
}

// selfInDefault returns what Self means in the default of a type parameter of
// def: the struct without type arguments.
func (def *StructDefValue) selfInDefault() typeArg {
	return typeArg{text: def.Name}
}
