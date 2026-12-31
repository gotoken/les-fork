package eval

import (
	"slices"
	"strings"

	"les/pkg/types"
)

// typeInScope resolves the names in annot where env is the scope: declarations
// reached through env first, then what type inference knows about the file.
// params are the type parameters in scope. If annot cannot be resolved, it
// returns a type parameter of that name, which signatures are not checked
// against, and false.
func typeInScope(annot string, env *Environment, params map[string]types.Type) (types.Type, bool) {
	if annot = strings.TrimSpace(annot); annot == "" {
		return types.TypeUnknown, true
	}
	var inf *types.Inferencer
	if env != nil {
		inf, _ = env.Inferencer.(*types.Inferencer)
	}
	known := env.declaredTypes(annot)
	for name, t := range params {
		known[name] = t
	}
	if t, err := types.ParseTypeAnnotWithEnv(annot, inf, known, types.TypeSelf); err == nil {
		return t, true
	}
	return &types.TypeParamType{Name: annot}, false
}

// typeOf returns iface as a type whose names mean what they mean where they
// were written. Type inference provides it for a declaration it completed;
// otherwise it is built here from the text of the declaration. An interface
// made in Go has no scope, so it can only name built-in types, and env is used
// just to find the interfaces it embeds. It returns nil if one is not found.
func (iface *InterfaceDefValue) typeOf(env *Environment) *types.InterfaceType {
	return iface.buildType(env, nil)
}

// buildType implements typeOf; outer are the interfaces being built, which
// must not embed each other.
func (iface *InterfaceDefValue) buildType(env *Environment, outer []*InterfaceDefValue) *types.InterfaceType {
	if it, ok := iface.InterfaceType.(*types.InterfaceType); ok {
		return it
	}
	if slices.Contains(outer, iface) {
		return nil
	}
	outer = append(slices.Clip(outer), iface)
	scope := iface.Env
	if scope == nil {
		scope = env
	}
	resolve := func(annot string, params map[string]types.Type) types.Type {
		t, _ := typeInScope(annot, iface.Env, params)
		return t
	}
	params := make(map[string]types.Type, len(iface.TypeParams))
	for _, tp := range iface.TypeParams {
		params[tp.Name] = &types.TypeParamType{Name: tp.Name}
	}
	// ifaceNamed returns the type of the interface named by annot, and whether
	// it came with the declaration.
	ifaceNamed := func(annot string) (*types.InterfaceType, *InterfaceDefValue) {
		base, args, _ := parseGenericTypeAnnot(annot)
		def := iface.namedDef(base, scope)
		if def == nil {
			return nil, nil
		}
		t := def.buildType(scope, outer)
		if t == nil {
			return nil, nil
		}
		return applyInterfaceArgs(t, args, func(a string) types.Type { return resolve(a, params) }), def
	}
	it := &types.InterfaceType{Name: iface.Name, Methods: make(map[string]*types.FuncType, len(iface.Methods))}
	for _, tp := range iface.TypeParams {
		def := types.TypeParamDef{Name: tp.Name}
		if tp.Constraint != "" {
			if t, _ := ifaceNamed(tp.Constraint); t != nil {
				def.Constraint = t
			} else {
				def.Constraint = resolve(tp.Constraint, params)
			}
		}
		if tp.Default != "" {
			def.Default = resolve(tp.Default, params)
		}
		it.TypeParams = append(it.TypeParams, def)
	}
	for name, sig := range iface.Methods {
		inSig := params
		if len(sig.TypeParams) > 0 {
			inSig = make(map[string]types.Type, len(params)+len(sig.TypeParams))
			for n, t := range params {
				inSig[n] = t
			}
			for _, tp := range sig.TypeParams {
				inSig[tp.Name] = &types.TypeParamType{Name: tp.Name}
			}
		}
		arg := &types.TupleType{}
		for _, p := range sig.Params {
			if p.Name != "self" {
				arg.Elems = append(arg.Elems, resolve(p.TypeAnnot, inSig))
			}
		}
		fn := &types.FuncType{Arg: arg, Ret: resolve(sig.ReturnType, inSig)}
		if sig.BlockParam != nil {
			fn.BlockParam = types.TypeUnknown
		}
		it.Methods[name] = fn
	}
	// What is built for a declaration depends on what is visible at the time,
	// so only the type of an interface made in Go is kept.
	keep := iface.Env == nil
	for _, name := range iface.Embedded {
		emb, def := ifaceNamed(name)
		if emb == nil {
			return nil
		}
		keep = keep && def.Env == nil && def.InterfaceType != nil
		it.Embedded = append(it.Embedded, emb)
	}
	if keep {
		iface.InterfaceType = it
	}
	return it
}

// applyInterfaceArgs instantiates it with args; resolve gives the type that an
// argument means where it was written.
func applyInterfaceArgs(it *types.InterfaceType, args []string, resolve func(string) types.Type) *types.InterfaceType {
	if len(args) > len(it.TypeParams) {
		args = args[:len(it.TypeParams)]
	}
	argTypes := make([]types.Type, len(args))
	for i, a := range args {
		argTypes[i] = resolve(a)
	}
	return types.InstantiateInterface(it, argTypes)
}

// instantiateInterfaceDef applies type arguments written where env is the
// scope to iface.
func instantiateInterfaceDef(iface *InterfaceDefValue, typeArgs []string, env *Environment) *InterfaceDefValue {
	it := iface.typeOf(env)
	if it == nil {
		return iface
	}
	inst := *iface
	inst.InterfaceType = applyInterfaceArgs(it, typeArgs, func(a string) types.Type {
		t, _ := typeInScope(a, env, nil)
		return t
	})
	return &inst
}

// namedDef finds the interface that the declaration of iface names lookupName.
func (iface *InterfaceDefValue) namedDef(lookupName string, declEnv *Environment) *InterfaceDefValue {
	asIface := func(v Value) *InterfaceDefValue {
		forced := Force(v)
		if bf, ok := forced.(*BuiltinFunc); ok && bf.TypeDef != nil {
			forced = Force(bf.TypeDef)
		}
		if id, ok := forced.(*InterfaceDefValue); ok {
			return id
		}
		return nil
	}
	if declEnv == nil {
		return nil
	}
	if iface.Env == nil && iface.ModuleName != "" {
		if mod, found := declEnv.GetModule(iface.ModuleName); found {
			if expVal, exists := mod.Exports[lookupName]; exists {
				if def := asIface(expVal); def != nil {
					return def
				}
			}
		}
	}
	if modName, name, ok := strings.Cut(lookupName, "::"); ok {
		if mod, found := declEnv.GetModule(modName); found {
			if expVal, exists := mod.Exports[name]; exists {
				if def := asIface(expVal); def != nil {
					return def
				}
			}
		}
	}
	if embVal, found := declEnv.Get(lookupName); found {
		if def := asIface(embVal); def != nil {
			return def
		}
	}
	if iface.Env == nil {
		// An interface made in Go has no declaring file: try the registered modules.
		for cur := declEnv; cur != nil; cur = cur.parent {
			for _, mod := range cur.modules {
				if expVal, exists := mod.Exports[lookupName]; exists {
					if def := asIface(expVal); def != nil {
						return def
					}
				}
			}
		}
	}
	return nil
}

// receiverType returns the type that Self stands for when val is the receiver,
// and whether it is known.
func receiverType(val Value, env *Environment) (types.Type, bool) {
	si, ok := val.(*StructInstance)
	if !ok {
		switch val.(type) {
		case *TupleValue, *DictValue, *Closure, *StructDefValue:
			// The names in the text of such a type may mean other types in env.
			t := builtinTypeOf(val, func(v Value) types.Type { return partType(v, env) })
			return t, t != types.TypeUnknown && !types.ContainsSelfOrParam(t)
		}
		return typeInScope(typeNameOf(val), env, nil)
	}
	st, ok := si.Def.StructType.(*types.StructType)
	if !ok {
		return &types.TypeParamType{Name: si.Def.Name}, false
	}
	if len(st.TypeParams) == 0 || len(st.TypeArgs) > 0 {
		return st, true
	}
	inferStructInstanceTypeArgs(si)
	args := make([]types.Type, len(st.TypeParams))
	for i := range args {
		args[i] = types.TypeUnknown
		if i < len(si.TypeArgs) {
			// As in bindMethod, so that Self agrees with the method types.
			if t, err := parseTypeAnnotInEnv(si.TypeArgs[i], si.Def.Env); err == nil && t != nil {
				args[i] = t
			}
		}
	}
	return types.InstantiateStruct(st, args), true
}

// partType returns the type of a value that is not built-in data, itself or as
// a part of a tuple or dict, or Unknown.
func partType(v Value, env *Environment) types.Type {
	switch p := v.(type) {
	case *StructInstance:
		t, _ := receiverType(p, env)
		return t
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
}

func valueImplementsInterfaceValue(val Value, iface *InterfaceDefValue, env *Environment) bool {
	it := iface.typeOf(env)
	if it == nil {
		return false
	}
	if !usesReceiver(it) {
		return valueImplementsInterfaceType(val, it, types.TypeSelf, true, env)
	}
	self, known := receiverType(Force(val), env)
	return valueImplementsInterfaceType(val, it, self, known, env)
}

// valueImplementsInterfaceType reports whether val has the methods of target
// for a receiver of type self. selfKnown is false if the type is not known.
func valueImplementsInterfaceType(val Value, target *types.InterfaceType, self types.Type, selfKnown bool, env *Environment) bool {
	iface := types.ResolveInterfaceForReceiver(target, self)
	if !types.InterfaceArgsSatisfyConstraints(target, iface, self) {
		return false
	}
	if !selfKnown {
		for i, arg := range iface.TypeArgs {
			if !arg.Equals(self) || i >= len(target.TypeParams) {
				continue
			}
			if c, ok := target.TypeParams[i].Constraint.(*types.InterfaceType); ok && !valueImplementsInterfaceType(val, c, self, false, env) {
				return false
			}
		}
	}

	// Check all methods required by the interface
	for mName, sig := range iface.Methods {
		expectedCount := 0
		if arg, ok := sig.Arg.(*types.TupleType); ok {
			expectedCount = len(arg.Elems)
		}
		if sig.BlockParam != nil {
			expectedCount++
		}
		returns := func(t types.Type) bool {
			return sig.Ret == types.TypeUnknown || sig.Ret.Equals(t)
		}
		si, isStruct := val.(*StructInstance)
		var memberVal Value
		var err error
		if isStruct {
			memberVal, err = si.LookupMember(mName)
		} else {
			memberVal, err = lookupBuiltinMember(val, mName, env)
		}
		if err != nil {
			return false
		}
		switch fn := Force(memberVal).(type) {
		case *Closure:
			if !closureMatchesSignature(fn, sig, expectedCount) {
				return false
			}
		case *BuiltinFunc:
			if isStruct {
				if mName == "Type" {
					if expectedCount != 0 || !returns(types.TypeString) {
						return false
					}
				} else {
					method, err := si.LookupMethod(mName, expectedCount)
					if err != nil || !closureMatchesSignature(method, sig, expectedCount) {
						return false
					}
				}
				continue
			}
			if ft, ok := fn.FuncType.(*types.FuncType); ok && ft != nil {
				minA := ft.MinArgs()
				maxA := ft.MaxArgs()
				if expectedCount < minA || (maxA >= 0 && expectedCount > maxA) {
					return false
				}
				if !signatureTypesMatch(ft, sig) {
					return false
				}
			}
			if mName == "Inspect" || mName == "Type" || mName == "Chr" {
				if expectedCount != 0 || !returns(types.TypeString) {
					return false
				}
			} else if mName == "Len" || mName == "Ord" {
				if expectedCount != 0 || !returns(types.TypeInt) {
					return false
				}
			} else if iface.Name == "Equatable" || iface.Name == "Equal" || iface.Name == "Comparable" {
				if expectedCount != 1 || !returns(types.TypeBool) {
					return false
				}
			} else if iface.Name == "Numeric" {
				if mName == "Int" {
					if expectedCount != 0 || !returns(types.TypeInt) {
						return false
					}
				} else if mName == "Float" {
					if expectedCount != 0 || !returns(types.TypeFloat) {
						return false
					}
				} else if mName == "Abs" {
					if expectedCount != 0 {
						return false
					}
				} else if mName == "+" || mName == "-" || mName == "*" || mName == "/" {
					if expectedCount != 1 {
						return false
					}
				}
			} else if iface.Name == "Indexable" && mName == "[]" {
				if expectedCount != 1 {
					return false
				}
			}
		default:
			return false
		}
	}
	for _, emb := range iface.Embedded {
		if !valueImplementsInterfaceType(val, emb, self, selfKnown, env) {
			return false
		}
	}
	return true
}

// closureMatchesSignature reports whether fn has the number of parameters and,
// where its type is known, the types that sig requires.
func closureMatchesSignature(fn *Closure, sig *types.FuncType, expectedCount int) bool {
	count := 0
	for _, p := range fn.Params {
		if p.Name != "self" {
			count++
		}
	}
	if fn.BlockParam != nil {
		count++
	}
	if count != expectedCount {
		return false
	}
	ft, ok := fn.FuncType.(*types.FuncType)
	return !ok || ft == nil || signatureTypesMatch(ft, sig)
}

// signatureTypesMatch compares the types of a method with those of an
// interface, except where the interface leaves a type parameter unbound.
func signatureTypesMatch(ft, sig *types.FuncType) bool {
	if ft.Ret != nil && !types.ContainsSelfOrParam(sig.Ret) && !types.IsAssignableTo(ft.Ret, sig.Ret) {
		return false
	}
	src, ok := ft.Arg.(*types.TupleType)
	want, isTuple := sig.Arg.(*types.TupleType)
	if !ok || !isTuple {
		return true
	}
	for i, t := range want.Elems {
		if i < len(src.Elems) && !types.ContainsSelfOrParam(t) && !types.IsAssignableTo(t, src.Elems[i]) {
			return false
		}
	}
	return true
}

// usesReceiver reports whether the answer for it can depend on what Self is.
func usesReceiver(it *types.InterfaceType) bool {
	if len(it.TypeParams) > 0 || slices.ContainsFunc(it.Embedded, usesReceiver) {
		return true
	}
	for _, sig := range it.Methods {
		if types.ContainsSelfOrParam(sig) {
			return true
		}
	}
	return false
}
