package eval

import (
	"slices"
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

// closedType returns t in the form of withSelfDefaults if it is a known type in
// which no type parameter or Self is left, and nil otherwise.
func closedType(t types.Type) types.Type {
	if t == nil || t == types.TypeUnknown || types.ContainsSelfOrParam(t) {
		return nil
	}
	return withSelfDefaults(t)
}

// withSelfDefaults returns t with one form for every struct named without the
// type arguments whose default mentions Self. Given struct Q[X = Self], Q
// without arguments is Q[Q], so Q, Q[Q] and Q[Q[Q]] are the same type, but type
// inference has different types for them. The form is the type of Q().
func withSelfDefaults(t types.Type) types.Type {
	all := func(ts []types.Type) ([]types.Type, bool) {
		res, changed := make([]types.Type, len(ts)), false
		for i, t := range ts {
			res[i] = withSelfDefaults(t)
			changed = changed || res[i] != t
		}
		return res, changed
	}
	switch t := t.(type) {
	case *types.TupleType:
		if elems, changed := all(t.Elems); changed {
			return &types.TupleType{Elems: elems, IsVariadic: t.IsVariadic}
		}
	case *types.DictType:
		if kv, changed := all([]types.Type{t.Key, t.Value}); changed {
			return &types.DictType{Key: kv[0], Value: kv[1]}
		}
	case *types.UnionType:
		if members, changed := all(t.Members); changed {
			return types.NewUnionType(members...)
		}
	case *types.StructType:
		bare := defaultInstance(t)
		if bare != nil && (len(t.TypeArgs) == 0 || t.Equals(bare)) {
			return bare
		}
		args, changed := all(t.TypeArgs)
		if bare != nil {
			if defaults, _ := all(bare.TypeArgs); slices.EqualFunc(args, defaults, types.Type.Equals) {
				return bare
			}
		}
		if changed {
			return types.InstantiateStruct(t, args)
		}
	}
	return t
}

// defaultInstance returns the declaration of st with the defaults of its type
// parameters, or nil if one has none or none mentions Self, which type
// inference has replaced by the struct without type arguments.
func defaultInstance(st *types.StructType) *types.StructType {
	if st.GenericOrigin != nil {
		st = st.GenericOrigin
	}
	mentionsSelf := false
	args := make([]types.Type, len(st.TypeParams))
	bindings := make(map[string]types.Type)
	for i, tp := range st.TypeParams {
		if tp.Default == nil {
			return nil
		}
		mentionsSelf = mentionsSelf || hasPart(tp.Default, func(t types.Type) bool { return t == types.Type(st) })
		args[i] = types.Substitute(tp.Default, bindings)
		bindings[tp.Name] = args[i]
	}
	if !mentionsSelf {
		return nil
	}
	return types.InstantiateStruct(st, args)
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
			res[i] = withSelfDefaults(args[i].typ)
		} else if t, ok := typeInScope(args[i].text, si.Def.Env, nil); ok {
			// As in bindMethod, so that Self agrees with the method types.
			res[i] = withSelfDefaults(t)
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

// selfType returns the type of the receiver bound to self in env, or nil. A
// generic struct without known type arguments stands for all its instances.
func (env *Environment) selfType() types.Type {
	if selfVal, found := env.Get("self"); found && selfVal != nil {
		recv := Force(selfVal)
		if t, ok := receiverType(recv); ok {
			if si, isStruct := recv.(*StructInstance); isStruct && len(typeArgsMemo(nil).typeArgs(si)) == 0 {
				return si.Def.StructType.(*types.StructType)
			}
			return t
		}
	}
	return nil
}

// namedType returns the type bound to annot in env if annot is a type
// parameter or Self, or nil.
func (env *Environment) namedType(annot string) types.Type {
	if env == nil {
		return nil
	}
	if arg, ok := env.lookupTypeArg(annot); ok {
		return arg.typ
	}
	if annot == "Self" {
		return env.selfType()
	}
	return nil
}

// valueHasType reports whether val matches t. Like a test against an
// annotation, it forces only the elements that such a test forces.
func valueHasType(val Value, t types.Type, env *Environment) bool {
	if u, ok := t.(*types.UnionType); ok {
		for _, m := range u.Members {
			if valueHasType(val, m, env) {
				return true
			}
		}
		return false
	}
	if thunk, ok := val.(*Thunk); ok {
		if evaluated, isEval := PeekEvaluated(thunk); isEval {
			val = evaluated
		} else {
			if inferred, ok := thunk.InferredType.(types.Type); ok && inferred != nil && !typesCanOverlap(inferred, t) {
				return false
			}
			switch t.(type) {
			case *types.TupleType, *types.DictType, *types.FuncType:
				val = Force(thunk)
			default:
				return true
			}
		}
	}
	switch want := t.(type) {
	case types.PrimType:
		return want == types.TypeUnknown || builtinTypeOf(val, nil) == want
	case *types.TupleType:
		tup, ok := val.(*TupleValue)
		if !ok || !want.IsVariadic && (tup.IsVariadic || len(tup.Elements) != len(want.Elems)) {
			return false
		}
		if len(want.Elems) == 0 {
			return true
		}
		n := len(tup.Elements)
		if want.IsVariadic && (n < len(want.Elems)-1 || tup.IsVariadic && n == 0) {
			return false
		}
		count := n
		if tup.IsVariadic {
			count = max(n, len(want.Elems))
		}
		for i := 0; i < count; i++ {
			if !valueHasType(tup.Elements[min(i, n-1)], want.Elems[min(i, len(want.Elems)-1)], env) {
				return false
			}
		}
		return true
	case *types.DictType:
		dict, ok := val.(*DictValue)
		if !ok {
			return false
		}
		match := true
		dict.ForEach(func(dk DictKey, key Value, v Value) bool {
			if key == nil {
				key = StringValue(dk.Key)
			}
			match = valueHasType(key, want.Key, env) && valueHasType(v, want.Value, env)
			return match
		})
		return match
	case *types.InterfaceType:
		self, known := receiverType(val)
		return valueImplementsInterfaceType(val, want, self, known, env)
	case *types.StructType:
		si, ok := val.(*StructInstance)
		if !ok {
			return false
		}
		got, ok := typeArgsMemo(nil).typeOf(si).(*types.StructType)
		if !ok {
			return si.Def.Name == want.Name
		}
		if len(want.TypeArgs) == 0 {
			return types.IsAssignableTo(got, want)
		}
		return len(typeArgsMemo(nil).typeArgs(si)) > 0 && types.IsAssignableTo(got, want) &&
			slices.EqualFunc(got.TypeArgs, want.TypeArgs, typeArgMatches)
	case *types.FuncType:
		got, ok := typeArgsMemo(nil).typeOf(val).(*types.FuncType)
		return ok && (got.String() == want.String() || !partlyUnknown(want)) && types.IsAssignableTo(got, want)
	}
	return true // not known
}

// typeArgMatches reports whether a struct with the type argument got passes a
// test for one with want. An argument with a part that is not known could be
// any of several types, so it matches only itself; to the type checker Unknown
// is assignable to everything and would match all of them.
func typeArgMatches(got, want types.Type) bool {
	if partlyUnknown(got) || partlyUnknown(want) {
		// FuncType.Equals takes Unknown for any type.
		return got.Equals(want) && got.String() == want.String()
	}
	return types.IsAssignableTo(got, want)
}

// partlyUnknown reports whether t is or contains Unknown.
func partlyUnknown(t types.Type) bool {
	return hasPart(t, func(t types.Type) bool { return t == types.TypeUnknown })
}

// hasPart reports whether is holds for t or a type that t is made of.
func hasPart(t types.Type, is func(types.Type) bool) bool {
	if is(t) {
		return true
	}
	part := func(t types.Type) bool { return hasPart(t, is) }
	switch t := t.(type) {
	case *types.TupleType:
		return slices.ContainsFunc(t.Elems, part)
	case *types.DictType:
		return part(t.Key) || part(t.Value)
	case *types.UnionType:
		return slices.ContainsFunc(t.Members, part)
	case *types.FuncType:
		return part(t.Arg) || part(t.BlockParam) || part(t.Ret)
	case *types.StructType:
		return slices.ContainsFunc(t.TypeArgs, part)
	case *types.InterfaceType:
		return slices.ContainsFunc(t.TypeArgs, part)
	}
	return false
}

// matchesTypeArgs reports whether the type arguments of si match targets,
// written where env is the scope.
func matchesTypeArgs(si *StructInstance, targets []string, env *Environment) bool {
	params := si.Def.TypeParams
	actual := typeArgsMemo(nil).typeArgs(si)
	want := make([]typeArg, len(targets))
	for i, a := range targets {
		want[i].text = a
		if t, err := parseTypeAnnotInEnv(a, env); err == nil {
			want[i].typ = withSelfDefaults(t)
		}
	}
	if len(want) < len(params) {
		if params[len(want)].Default == "" {
			return false
		}
		want = completeTypeArgs(params, want, si.Def.Env, si.Def.selfInDefault)
	}
	if len(actual) != len(want) {
		return false
	}
	typs := typeArgsMemo(nil).argTypes(si)
	for i, w := range want {
		if w.typ != nil && !types.ContainsSelfOrParam(w.typ) {
			if !typeArgMatches(typs[i], w.typ) {
				return false
			}
		} else if w.text != actual[i].text {
			return false
		}
	}
	return true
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
