package types

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"les/pkg/ast"
	"les/pkg/typeid"
)

// Type represents a Les static type.
type Type interface {
	String() string
	Equals(other Type) bool
}

// Primitive types
type PrimType string

const (
	TypeInt     PrimType = "Int"
	TypeFloat   PrimType = "Float"
	TypeString  PrimType = "String"
	TypeBytes   PrimType = "Bytes"
	TypeBool    PrimType = "Bool"
	TypeNil     PrimType = "Nil"
	TypeRegex   PrimType = "Regex"
	TypeMatch   PrimType = "Match"
	TypeUnknown PrimType = "Unknown"
)

func (p PrimType) String() string { return string(p) }
func (p PrimType) Equals(other Type) bool {
	op, ok := other.(PrimType)
	return ok && p == op
}

// SelfType represents the receiver type in interface and struct method signatures.
type SelfType struct{}

var TypeSelf Type = &SelfType{}

func (s *SelfType) String() string { return "Self" }
func (s *SelfType) Equals(other Type) bool {
	_, ok := other.(*SelfType)
	return ok
}

// TypeParamDef defines a type parameter with its name, optional constraint, and optional default type.
type TypeParamDef struct {
	Name       string
	Constraint Type // nil if unconstrained
	Default    Type // nil if no default
}

// TypeParamType represents a type parameter inside a generic body or constraint.
type TypeParamType struct {
	ParamID    typeid.ID
	Name       string
	Constraint Type // nil if unconstrained
}

func (tp *TypeParamType) String() string {
	return shownName(tp.Name)
}

func (tp *TypeParamType) Equals(other Type) bool {
	otp, ok := other.(*TypeParamType)
	return ok && tp.Name == otp.Name
}

// TupleType represents (T1, T2, ...) or infinite stream (T1, ...).
type TupleType struct {
	Elems      []Type
	IsVariadic bool // if true, the last element type repeats indefinitely (T, ...)
}

func (t *TupleType) String() string {
	if t.IsVariadic && (len(t.Elems) == 0 || (len(t.Elems) == 1 && t.Elems[0] == TypeUnknown)) {
		return "(...)"
	}
	res := "("
	for i, e := range t.Elems {
		if i > 0 {
			res += ", "
		}
		res += e.String()
	}
	if t.IsVariadic {
		if len(t.Elems) > 0 {
			res += ", ..."
		} else {
			res += "..."
		}
	}
	res += ")"
	return res
}

func (t *TupleType) Equals(other Type) bool {
	ot, ok := other.(*TupleType)
	if !ok || t.IsVariadic != ot.IsVariadic {
		return false
	}
	if len(t.Elems) != len(ot.Elems) {
		return false
	}
	for i := range t.Elems {
		if !t.Elems[i].Equals(ot.Elems[i]) {
			return false
		}
	}
	return true
}

// DictType represents Dict of Key -> Value.
type DictType struct {
	Key   Type
	Value Type
}

func (d *DictType) String() string {
	if d.Key == TypeUnknown && d.Value == TypeUnknown {
		return "{...}"
	}
	return fmt.Sprintf("{%s: %s}", d.Key.String(), d.Value.String())
}

func (d *DictType) Equals(other Type) bool {
	od, ok := other.(*DictType)
	if !ok {
		return false
	}
	return d.Key.Equals(od.Key) && d.Value.Equals(od.Value)
}

// FuncType represents (Arg) -> Ret.
type FuncType struct {
	TypeParams    []TypeParamDef
	TypeArgs      []Type
	Arg           Type        // argument is always a TupleType or TypeUnknown
	OverloadUnion string      // if set, custom string representation for overloaded methods
	Overloads     []*FuncType // if overloaded, individual arity-specific signatures
	MinArity      int         // Minimum number of required positional arguments
	MaxArity      int         // Maximum number of positional arguments (-1 if variadic)
	BlockParam    Type        // Type of &block parameter (nil if no &block)
	BlockOpt      bool        // true if &block is optional (= nil)
	Ret           Type
}

func (f *FuncType) MinArgs() int {
	if f.MinArity > 0 || (f.Arg != nil && f.MaxArity != 0) {
		return f.MinArity
	}
	if tup, ok := f.Arg.(*TupleType); ok {
		if tup.IsVariadic && len(tup.Elems) > 0 {
			return len(tup.Elems) - 1
		}
		return len(tup.Elems)
	}
	return 0
}

func (f *FuncType) MaxArgs() int {
	if f.MaxArity != 0 {
		return f.MaxArity
	}
	if tup, ok := f.Arg.(*TupleType); ok {
		if tup.IsVariadic {
			return -1
		}
		return len(tup.Elems)
	}
	return -1
}

func (f *FuncType) String() string {
	if f.OverloadUnion != "" {
		return f.OverloadUnion
	}
	argStr := f.Arg.String()
	if f.BlockParam != nil {
		bpStr := f.BlockParam.String()
		if tup, ok := f.Arg.(*TupleType); ok {
			var parts []string
			for _, el := range tup.Elems {
				parts = append(parts, el.String())
			}
			if tup.IsVariadic {
				parts = append(parts, "...")
			}
			parts = append(parts, bpStr)
			argStr = "(" + strings.Join(parts, ", ") + ")"
		} else {
			argStr = fmt.Sprintf("(%s, %s)", f.Arg.String(), bpStr)
		}
	}
	return fmt.Sprintf("%s -> %s", argStr, f.Ret.String())
}

func (f *FuncType) effectiveArgType() Type {
	if f.BlockParam == nil {
		return f.Arg
	}
	if tup, ok := f.Arg.(*TupleType); ok {
		elems := make([]Type, len(tup.Elems)+1)
		copy(elems, tup.Elems)
		elems[len(tup.Elems)] = f.BlockParam
		return &TupleType{
			Elems:      elems,
			IsVariadic: tup.IsVariadic,
		}
	}
	return &TupleType{
		Elems: []Type{f.Arg, f.BlockParam},
	}
}

func (f *FuncType) Equals(other Type) bool {
	of, ok := other.(*FuncType)
	if !ok {
		return false
	}
	fArg := f.effectiveArgType()
	oArg := of.effectiveArgType()
	argEq := fArg == TypeUnknown || oArg == TypeUnknown || fArg.Equals(oArg)
	if !argEq {
		fTup, fOk := fArg.(*TupleType)
		oTup, oOk := oArg.(*TupleType)
		if fOk && oOk && !fTup.IsVariadic && !oTup.IsVariadic && len(fTup.Elems) == len(oTup.Elems) {
			argEq = true
			for i := range fTup.Elems {
				if fTup.Elems[i] != TypeUnknown && oTup.Elems[i] != TypeUnknown && !fTup.Elems[i].Equals(oTup.Elems[i]) {
					argEq = false
					break
				}
			}
		}
	}
	retEq := f.Ret == TypeUnknown || of.Ret == TypeUnknown || f.Ret.Equals(of.Ret)
	return argEq && retEq
}

// hasRenamedParam reports whether f declares a type parameter in the scope of
// another one; see paramName.
func (f *FuncType) hasRenamedParam() bool {
	return slices.ContainsFunc(f.TypeParams, func(tp TypeParamDef) bool { return strings.Contains(tp.Name, "@") })
}

// mentionsRenamedParam reports whether t has such a type parameter in it.
func mentionsRenamedParam(t Type) bool {
	if p, ok := t.(*TypeParamType); ok {
		return strings.Contains(p.Name, "@")
	}
	return anyTypePart(t, mentionsRenamedParam)
}

// needsInstance reports whether f is generic and f or target has a renamed type
// parameter in it, so that equal names say nothing when they are compared.
func (f *FuncType) needsInstance(target *FuncType) bool {
	return len(f.TypeParams) > 0 && (f.hasRenamedParam() || mentionsRenamedParam(target)) && !f.sharesParam()
}

// sharesParam reports whether a generic type without arguments in f takes a type
// parameter of f by name. Such a function is compared by names: an instance of
// it would have one of that type, whose own instances can be endless.
func (f *FuncType) sharesParam() bool {
	var shares func(Type) bool
	shares = func(t Type) bool {
		return slices.ContainsFunc(openParams(t), func(p TypeParamDef) bool {
			return slices.ContainsFunc(f.TypeParams, func(tp TypeParamDef) bool { return tp.Name == p.Name })
		}) || anyTypePart(t, shares)
	}
	return shares(f)
}

// instantiateFor prepares f and target to be compared if f needs an instance:
// the parameters of f are replaced by what target has in their place. Otherwise
// they are returned as they are. active is that of isAssignableTo.
func (f *FuncType) instantiateFor(target *FuncType, active map[[2]Type]bool) (*FuncType, *FuncType) {
	if !f.needsInstance(target) {
		return f, target
	}
	if len(target.TypeParams) > 0 && !target.sharesParam() {
		target = target.withFreshParams()
	}
	bound, inRet := make(map[string]Type), make(map[string]Type)
	unifyTypeParams(f.effectiveArgType(), target.effectiveArgType(), bound)
	unifyTypeParams(f.Ret, target.Ret, inRet)
	bindings := make(map[string]Type, len(f.TypeParams))
	for _, tp := range f.TypeParams {
		// Where a parameter was bound to several types, and one of them takes
		// all of them, that one is meant: A and T in [A, T: A] are both an A.
		if u, ok := bound[tp.Name].(*UnionType); ok {
			for _, m := range u.Members {
				if !slices.ContainsFunc(u.Members, func(o Type) bool { return !isAssignableTo(o, m, active) }) {
					bound[tp.Name] = m
					break
				}
			}
		}
		if t, ok := bound[tp.Name]; ok {
			bindings[tp.Name] = t
		} else if t, ok := inRet[tp.Name]; ok {
			bindings[tp.Name] = t
		} else {
			bindings[tp.Name] = TypeUnknown
		}
	}
	for _, tp := range f.TypeParams {
		if tp.Constraint == nil {
			continue
		}
		arg, constraint := bindings[tp.Name], Substitute(tp.Constraint, bindings)
		if p, ok := arg.(*TypeParamType); ok {
			// Parameters of the two functions that are written with the same
			// name are taken for each other, whatever their constraints are,
			// as where they are compared by name.
			if shownName(p.Name) == shownName(tp.Name) &&
				slices.ContainsFunc(target.TypeParams, func(t TypeParamDef) bool { return t.Name == p.Name }) {
				continue
			}
			if iface, ok := p.Constraint.(*InterfaceType); ok {
				arg = ResolveInterfaceForReceiver(iface, p)
			}
		}
		if !isAssignableTo(arg, constraint, active) {
			return f, target
		}
	}
	inst := *f
	inst.TypeParams = nil
	return Substitute(&inst, bindings).(*FuncType), target
}

// withFreshParams returns f with its type parameters renamed, so that they are
// not those of another function or of the scope. The constraints are part of the
// names, as interfaces are cached by those of their arguments.
func (f *FuncType) withFreshParams() *FuncType {
	suffix := "@"
	for _, tp := range f.TypeParams {
		if tp.Constraint != nil {
			suffix += tp.Constraint.String() + ","
		}
	}
	// Messages give the positions of the declarations.
	ids := make(map[string]typeid.ID)
	var find func(Type) bool
	find = func(t Type) bool {
		if p, ok := t.(*TypeParamType); ok && p.ParamID.Valid() {
			ids[p.Name] = p.ParamID
		}
		return anyTypePart(t, find)
	}
	find(f)
	fresh := make(map[string]Type, len(f.TypeParams))
	for _, tp := range f.TypeParams {
		fresh[tp.Name] = &TypeParamType{Name: tp.Name + suffix, ParamID: ids[tp.Name]}
	}
	renamed := Substitute(f, fresh).(*FuncType)
	for i, tp := range f.TypeParams {
		p := fresh[tp.Name].(*TypeParamType)
		p.Constraint = Substitute(tp.Constraint, fresh)
		renamed.TypeParams[i] = TypeParamDef{Name: p.Name, Constraint: p.Constraint, Default: Substitute(tp.Default, fresh)}
	}
	return renamed
}

// forArgs instantiates an operator, an index method or init with a renamed type
// parameter for its arguments.
func (f *FuncType) forArgs(args ...Type) *FuncType {
	inst, _ := f.instantiateFor(&FuncType{Arg: &TupleType{Elems: args}, Ret: TypeUnknown}, nil)
	return inst
}

// TypeVar represents uninstantiated type variable for inference.
type TypeVar struct {
	ID int
}

func (tv *TypeVar) String() string {
	return fmt.Sprintf("t%d", tv.ID)
}

func (tv *TypeVar) Equals(other Type) bool {
	otv, ok := other.(*TypeVar)
	return ok && tv.ID == otv.ID
}

// UnionType represents a union of types A | B | C.
type UnionType struct {
	Members []Type
}

func NewUnionType(members ...Type) Type {
	var flat []Type
	for _, m := range members {
		if u, ok := m.(*UnionType); ok {
			flat = append(flat, u.Members...)
		} else {
			flat = append(flat, m)
		}
	}
	// Deduplicate
	var unique []Type
	for _, m := range flat {
		if m == TypeUnknown {
			return TypeUnknown
		}
		exists := false
		for _, u := range unique {
			if u.Equals(m) {
				exists = true
				break
			}
		}
		if !exists {
			unique = append(unique, m)
		}
	}
	if len(unique) == 1 {
		return unique[0]
	}
	return &UnionType{Members: unique}
}

func (u *UnionType) String() string {
	var res string
	for i, m := range u.Members {
		if i > 0 {
			res += " | "
		}
		res += m.String()
	}
	return res
}

func (u *UnionType) Equals(other Type) bool {
	ou, ok := other.(*UnionType)
	if !ok {
		return false
	}
	if len(u.Members) != len(ou.Members) {
		return false
	}
	for _, m := range u.Members {
		found := false
		for _, om := range ou.Members {
			if m.Equals(om) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// sameStructAssignable reports whether sSrc is sTarget, respecting type arguments.
func sameStructAssignable(sSrc, sTarget *StructType, active map[[2]Type]bool) bool {
	if !sameStructDecl(sSrc, sTarget) {
		return false
	}
	if len(sTarget.TypeArgs) == 0 {
		return true
	}
	if len(sSrc.TypeArgs) == len(sTarget.TypeArgs) {
		for i := range sSrc.TypeArgs {
			if !isAssignableTo(sSrc.TypeArgs[i], sTarget.TypeArgs[i], active) {
				return false
			}
		}
		return true
	}
	if len(sSrc.TypeArgs) == 0 && len(sSrc.TypeParams) == len(sTarget.TypeArgs) {
		for i, tp := range sSrc.TypeParams {
			tpType := &TypeParamType{Name: tp.Name, Constraint: tp.Constraint}
			if !isAssignableTo(tpType, sTarget.TypeArgs[i], active) {
				return false
			}
		}
		return true
	}
	return false
}

// IsAssignableTo checks if source type can be assigned to target type (handling subtyping and unions).
func IsAssignableTo(src, target Type) bool {
	return isAssignableTo(src, target, nil)
}

func isAssignableTo(src, target Type, active map[[2]Type]bool) bool {
	if src == TypeUnknown || target == TypeUnknown {
		return true
	}
	if target.Equals(src) {
		return true
	}
	// If src is TypeParamType
	if tpSrc, ok := src.(*TypeParamType); ok {
		if tpTarget, ok := target.(*TypeParamType); ok && tpSrc.Name == tpTarget.Name {
			return true
		}
		if uTarget, ok := target.(*UnionType); ok && slices.ContainsFunc(uTarget.Members, tpSrc.Equals) {
			return true
		}
		return tpSrc.Constraint != nil && isAssignableTo(tpSrc.Constraint, target, active)
	}
	// If target is TypeParamType
	if tpTarget, ok := target.(*TypeParamType); ok {
		if tpSrc, ok := src.(*TypeParamType); ok && tpSrc.Name == tpTarget.Name {
			return true
		}
		return false
	}

	// If target is InterfaceType, check if src implements it
	if ifaceTarget, ok := target.(*InterfaceType); ok {
		if ifaceSrc, ok := src.(*InterfaceType); ok && ifaceTarget.Name == ifaceSrc.Name {
			if len(ifaceTarget.TypeArgs) == 0 {
				return true
			}
			if len(ifaceSrc.TypeArgs) == len(ifaceTarget.TypeArgs) {
				for i := range ifaceSrc.TypeArgs {
					if !isAssignableTo(ifaceSrc.TypeArgs[i], ifaceTarget.TypeArgs[i], active) {
						return false
					}
				}
				return true
			}
			if len(ifaceSrc.TypeArgs) == 0 && len(ifaceSrc.TypeParams) == len(ifaceTarget.TypeArgs) {
				for i, tp := range ifaceSrc.TypeParams {
					tpType := &TypeParamType{Name: tp.Name, Constraint: tp.Constraint}
					if !isAssignableTo(tpType, ifaceTarget.TypeArgs[i], active) {
						return false
					}
				}
				return true
			}
		}
		if uSrc, ok := src.(*UnionType); ok {
			for _, sm := range uSrc.Members {
				if !isAssignableTo(sm, target, active) {
					return false
				}
			}
			return true
		}
		return implementsInterface(src, ifaceTarget, active)
	}

	// If target is StructType and src is StructType
	if sTarget, ok := target.(*StructType); ok {
		if sSrc, ok := src.(*StructType); ok {
			if sameStructAssignable(sSrc, sTarget, active) {
				return true
			}
		}
	}

	// If src is UnionType, every member of src must be assignable to target
	if uSrc, ok := src.(*UnionType); ok {
		for _, sm := range uSrc.Members {
			if !isAssignableTo(sm, target, active) {
				return false
			}
		}
		return true
	}

	// If target is UnionType, src must match at least one member
	if uTarget, ok := target.(*UnionType); ok {
		for _, m := range uTarget.Members {
			if isAssignableTo(src, m, active) {
				return true
			}
		}
		return false
	}

	// If both are FuncType
	if fSrc, ok := src.(*FuncType); ok {
		if fTarget, ok := target.(*FuncType); ok {
			fSrc, fTarget = fSrc.instantiateFor(fTarget, active)
			srcArgs, sIsTuple := fSrc.effectiveArgType().(*TupleType)
			targetArgs, tIsTuple := fTarget.effectiveArgType().(*TupleType)
			if sIsTuple && tIsTuple {
				// Contravariant parameter tuple: targetArgs must be assignable to srcArgs
				if !isAssignableTo(targetArgs, srcArgs, active) {
					return false
				}
			} else {
				if !isAssignableTo(fTarget.effectiveArgType(), fSrc.effectiveArgType(), active) {
					return false
				}
			}
			// Covariant return type
			return isAssignableTo(fSrc.Ret, fTarget.Ret, active)
		}
	}

	// If both are DictType
	if dTarget, ok := target.(*DictType); ok {
		if dSrc, ok := src.(*DictType); ok {
			keyOK := dSrc.Key == TypeUnknown || isAssignableTo(dSrc.Key, dTarget.Key, active)
			valOK := dSrc.Value == TypeUnknown || isAssignableTo(dSrc.Value, dTarget.Value, active)
			return keyOK && valOK
		}
		return false
	}

	// If both are TupleType
	if tTarget, ok := target.(*TupleType); ok {
		if tSrc, ok := src.(*TupleType); ok {
			if tTarget.IsVariadic {
				if len(tTarget.Elems) == 0 {
					return true
				}
				// Required prefix length for variadic target (T1, ..., Tn, ...) is n-1
				requiredPrefix := len(tTarget.Elems) - 1
				if !tSrc.IsVariadic && len(tSrc.Elems) < requiredPrefix {
					return false
				}
				if tSrc.IsVariadic && len(tSrc.Elems) < requiredPrefix {
					return false
				}
				if tSrc.IsVariadic && len(tSrc.Elems) == 0 {
					return false
				}
				lastTargetIdx := len(tTarget.Elems) - 1
				lastSrcIdx := len(tSrc.Elems) - 1
				// If target is variadic, finite source only needs to validate its existing elements.
				// If source is also variadic, we check up to max(len(tSrc.Elems), len(tTarget.Elems)).
				checkCount := len(tSrc.Elems)
				if tSrc.IsVariadic && len(tTarget.Elems) > checkCount {
					checkCount = len(tTarget.Elems)
				}
				for i := 0; i < checkCount; i++ {
					var el Type
					if i < len(tSrc.Elems) {
						el = tSrc.Elems[i]
					} else {
						el = tSrc.Elems[lastSrcIdx]
					}
					var expected Type
					if i < len(tTarget.Elems) {
						expected = tTarget.Elems[i]
					} else {
						expected = tTarget.Elems[lastTargetIdx]
					}
					if !isAssignableTo(el, expected, active) {
						return false
					}
				}
				return true
			}
			if tSrc.IsVariadic {
				return false
			}
			if len(tSrc.Elems) != len(tTarget.Elems) {
				return false
			}
			for i := range tSrc.Elems {
				if !isAssignableTo(tSrc.Elems[i], tTarget.Elems[i], active) {
					return false
				}
			}
			return true
		}
		return false
	}

	return false
}

// InterfaceType represents an interface type with method signatures.
type InterfaceType struct {
	Name          string
	TypeParams    []TypeParamDef
	TypeArgs      []Type
	GenericOrigin *InterfaceType
	Methods       map[string]*FuncType
	Embedded      []*InterfaceType
	instCache     map[string]*InterfaceType
}

func (i *InterfaceType) ClearInstCache() {
	i.instCache = nil
}

func (i *InterfaceType) String() string {
	if len(i.TypeArgs) > 0 {
		var args []string
		for _, a := range i.TypeArgs {
			args = append(args, a.String())
		}
		return fmt.Sprintf("%s[%s]", i.Name, strings.Join(args, ", "))
	}
	return i.Name
}

func (i *InterfaceType) Equals(other Type) bool {
	oi, ok := other.(*InterfaceType)
	if !ok || i.Name != oi.Name {
		return false
	}
	if len(i.TypeArgs) != len(oi.TypeArgs) {
		return false
	}
	for j := range i.TypeArgs {
		if !i.TypeArgs[j].Equals(oi.TypeArgs[j]) {
			return false
		}
	}
	return true
}

func (i *InterfaceType) LookupMethod(name string) (*FuncType, bool) {
	if m, ok := i.Methods[name]; ok {
		return m, true
	}
	if name == "Type" {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeString,
		}, true
	}
	for _, emb := range i.Embedded {
		if m, ok := emb.LookupMethod(name); ok {
			return m, true
		}
	}
	return nil, false
}

// ResolveInterfaceForReceiver applies default type arguments (if unspecialized) and substitutes Self with selfType.
func ResolveInterfaceForReceiver(target *InterfaceType, selfType Type) *InterfaceType {
	if target == nil {
		return nil
	}
	resolved := target
	if len(resolved.TypeArgs) == 0 && len(resolved.TypeParams) > 0 {
		defaultArgs := make([]Type, len(resolved.TypeParams))
		bindings := make(map[string]Type)
		allHaveDefault := true
		for i, tp := range resolved.TypeParams {
			if tp.Default != nil {
				defaultArgs[i] = Substitute(tp.Default, bindings)
				bindings[tp.Name] = defaultArgs[i]
			} else {
				allHaveDefault = false
				break
			}
		}
		if allHaveDefault {
			resolved = InstantiateInterface(resolved, defaultArgs)
		}
	}
	if selfType != nil {
		if sub, ok := SubstituteSelf(resolved, selfType).(*InterfaceType); ok {
			resolved = sub
		}
	}
	return resolved
}

// ImplementsInterface checks if src type satisfies target interface.
func ImplementsInterface(src Type, target *InterfaceType) bool {
	return implementsInterface(src, target, nil)
}

func implementsInterface(src Type, target *InterfaceType, active map[[2]Type]bool) bool {
	if tpSrc, ok := src.(*TypeParamType); ok {
		if tpSrc.Constraint != nil {
			resolvedConstraint := tpSrc.Constraint
			if cIface, ok := resolvedConstraint.(*InterfaceType); ok {
				resolvedConstraint = ResolveInterfaceForReceiver(cIface, tpSrc)
			}
			resolvedTarget := ResolveInterfaceForReceiver(target, tpSrc)
			return implementsInterface(resolvedConstraint, resolvedTarget, active)
		}
		return false
	}

	// A method of src can be constrained by target, which leads back here with
	// the same two types. They are then taken to fit.
	check := [2]Type{src, target}
	if active[check] {
		return true
	}
	if active == nil {
		active = make(map[[2]Type]bool)
	}
	active[check] = true
	defer delete(active, check)

	origTarget := target
	target = ResolveInterfaceForReceiver(target, src)
	if len(target.TypeArgs) > 0 && len(origTarget.TypeParams) > 0 {
		checkTPs := make([]TypeParamDef, len(origTarget.TypeParams))
		for i, tp := range origTarget.TypeParams {
			checkTPs[i] = TypeParamDef{
				Name:       tp.Name,
				Constraint: SubstituteSelf(tp.Constraint, src),
				Default:    SubstituteSelf(tp.Default, src),
			}
		}
		if err := ValidateTypeConstraints(checkTPs, target.TypeArgs); err != nil {
			return false
		}
	}

	// If src is itself an interface, check if it contains all required methods
	if srcIface, ok := src.(*InterfaceType); ok {
		if origTarget.Name == srcIface.Name && len(origTarget.TypeArgs) == 0 {
			return true
		}
		for _, emb := range srcIface.Embedded {
			if implementsInterface(emb, origTarget, active) {
				return true
			}
		}
		if target.Name == srcIface.Name {
			if len(target.TypeArgs) == 0 {
				return true
			}
			if len(srcIface.TypeArgs) == len(target.TypeArgs) {
				for j := range srcIface.TypeArgs {
					if !isAssignableTo(srcIface.TypeArgs[j], target.TypeArgs[j], active) {
						return false
					}
				}
				return true
			}
		}
		for mName, targetSig := range target.Methods {
			srcSig, ok := srcIface.LookupMethod(mName)
			if !ok {
				return false
			}
			if (target.Name == "Equatable" || target.Name == "Comparable" || target.Name == "Numeric") && (mName == "==" || mName == "<") {
				if srcSig.MinArgs() > 1 || (srcSig.MaxArgs() >= 0 && srcSig.MaxArgs() < 1) {
					return false
				}
				if !isAssignableTo(srcSig.Ret, TypeBool, active) {
					return false
				}
				if len(target.TypeArgs) == 1 {
					tup, ok := srcSig.Arg.(*TupleType)
					if ok && len(tup.Elems) == 1 {
						if !isAssignableTo(target.TypeArgs[0], tup.Elems[0], active) {
							return false
						}
					}
				}
				continue
			}
			if target.Name == "Numeric" {
				if mName == "Int" {
					if srcSig.MinArgs() > 0 || !isAssignableTo(srcSig.Ret, TypeInt, active) {
						return false
					}
					continue
				}
				if mName == "Float" {
					if srcSig.MinArgs() > 0 || !isAssignableTo(srcSig.Ret, TypeFloat, active) {
						return false
					}
					continue
				}
				if mName == "Abs" {
					if srcSig.MinArgs() > 0 {
						return false
					}
					if len(target.TypeArgs) == 1 && !isAssignableTo(srcSig.Ret, target.TypeArgs[0], active) {
						return false
					}
					continue
				}
				if mName == "+" || mName == "-" || mName == "*" || mName == "/" {
					if srcSig.MinArgs() > 1 || (srcSig.MaxArgs() >= 0 && srcSig.MaxArgs() < 1) {
						return false
					}
					if len(target.TypeArgs) == 1 {
						expectedT := target.TypeArgs[0]
						if !isAssignableTo(srcSig.Ret, expectedT, active) {
							return false
						}
						if tup, ok := srcSig.Arg.(*TupleType); ok && len(tup.Elems) == 1 {
							if !isAssignableTo(expectedT, tup.Elems[0], active) {
								return false
							}
						}
					}
					continue
				}
			}
			if !targetSig.Equals(srcSig) && !isAssignableTo(srcSig, targetSig, active) {
				return false
			}
		}
		for _, emb := range target.Embedded {
			if !implementsInterface(src, emb, active) {
				return false
			}
		}
		return true
	}

	// If src is a StructType, check all methods via LookupMember
	if srcStruct, ok := src.(*StructType); ok {
		for mName, targetSig := range target.Methods {
			memberT, err := srcStruct.LookupMember(mName)
			if err != nil {
				return false
			}
			fnT, ok := memberT.(*FuncType)
			if !ok {
				return false
			}
			if target.Name == "Indexable" {
				if mName == "Len" {
					if fnT.MinArgs() > 0 || !isAssignableTo(fnT.Ret, TypeInt, active) {
						return false
					}
					continue
				}
				if mName == "[]" {
					if fnT.MinArgs() > 1 || (fnT.MaxArgs() >= 0 && fnT.MaxArgs() < 1) {
						return false
					}
					if len(target.TypeArgs) == 2 {
						targetKey := target.TypeArgs[0]
						targetVal := target.TypeArgs[1]
						fnT, _ = fnT.instantiateFor(&FuncType{Arg: &TupleType{Elems: []Type{targetKey}}, Ret: targetVal}, active)
						if tup, ok := fnT.Arg.(*TupleType); ok && len(tup.Elems) == 1 {
							if !isAssignableTo(targetKey, tup.Elems[0], active) || !isAssignableTo(fnT.Ret, targetVal, active) {
								return false
							}
						}
					}
					continue
				}
			}
			matched := targetSig.Equals(fnT) || isAssignableTo(fnT, targetSig, active)
			if !matched && len(fnT.Overloads) > 0 {
				for _, ov := range fnT.Overloads {
					if targetSig.Equals(ov) || isAssignableTo(ov, targetSig, active) {
						matched = true
						break
					}
				}
			}
			if !matched {
				return false
			}
		}
		for _, emb := range target.Embedded {
			if !implementsInterface(src, emb, active) {
				return false
			}
		}
		return true
	}

	// For other types (e.g. primitives, tuples, dicts), check if built-in methods satisfy target
	if len(target.Methods) == 0 {
		for _, emb := range target.Embedded {
			if !implementsInterface(src, emb, active) {
				return false
			}
		}
		return true
	}

	for mName, targetSig := range target.Methods {
		srcSig, ok := LookupBuiltinTypeMethod(src, mName)
		if !ok {
			return false
		}
		if target.Name == "Indexable" {
			if mName == "Len" {
				if !isAssignableTo(srcSig.Ret, TypeInt, active) {
					return false
				}
				tup, ok := srcSig.Arg.(*TupleType)
				if !ok || len(tup.Elems) != 0 {
					return false
				}
				continue
			}
			if mName == "[]" {
				tup, ok := srcSig.Arg.(*TupleType)
				if !ok || len(tup.Elems) != 1 {
					return false
				}
				if len(target.TypeArgs) == 2 {
					targetKey := target.TypeArgs[0]
					targetVal := target.TypeArgs[1]
					if !isAssignableTo(targetKey, tup.Elems[0], active) || !isAssignableTo(srcSig.Ret, targetVal, active) {
						return false
					}
				}
				continue
			}
		}
		matched := targetSig.Equals(srcSig) || isAssignableTo(srcSig, targetSig, active)
		if !matched && len(srcSig.Overloads) > 0 {
			for _, ov := range srcSig.Overloads {
				if targetSig.Equals(ov) || isAssignableTo(ov, targetSig, active) {
					matched = true
					break
				}
			}
		}
		if !matched && (srcSig.MinArity > 0 || srcSig.MaxArity > 0) {
			if targetTup, ok := targetSig.Arg.(*TupleType); ok {
				targetCount := len(targetTup.Elems)
				if targetCount >= srcSig.MinArgs() && (srcSig.MaxArgs() < 0 || targetCount <= srcSig.MaxArgs()) {
					if targetSig.Ret == TypeUnknown || srcSig.Ret == TypeUnknown || targetSig.Ret.Equals(srcSig.Ret) || isAssignableTo(srcSig.Ret, targetSig.Ret, active) {
						argsMatch := true
						if srcTup, ok := srcSig.Arg.(*TupleType); ok {
							for i := 0; i < targetCount && i < len(srcTup.Elems); i++ {
								if targetTup.Elems[i] != TypeUnknown && srcTup.Elems[i] != TypeUnknown && !targetTup.Elems[i].Equals(srcTup.Elems[i]) && !isAssignableTo(targetTup.Elems[i], srcTup.Elems[i], active) {
									argsMatch = false
									break
								}
							}
						}
						if argsMatch {
							matched = true
						}
					}
				}
			}
		}
		if !matched {
			return false
		}
	}
	for _, emb := range target.Embedded {
		if !implementsInterface(src, emb, active) {
			return false
		}
	}
	return true
}

// LookupBuiltinTypeMethod returns the method signature if type t has a built-in method named mName.
func LookupBuiltinTypeMethod(t Type, mName string) (*FuncType, bool) {
	if tp, ok := t.(*TypeParamType); ok {
		if tp.Constraint != nil {
			if iface, ok := tp.Constraint.(*InterfaceType); ok {
				resolvedIface := ResolveInterfaceForReceiver(iface, tp)
				return resolvedIface.LookupMethod(mName)
			}
			if st, ok := tp.Constraint.(*StructType); ok {
				if m, err := st.LookupMember(mName); err == nil {
					if fnT, ok := m.(*FuncType); ok {
						return fnT, true
					}
				}
			}
			return LookupBuiltinTypeMethod(tp.Constraint, mName)
		}
		if mName == "Type" || mName == "Inspect" {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeString,
			}, true
		}
		return nil, false
	}

	if mName == "Inspect" {
		switch t.(type) {
		case PrimType, *TupleType, *DictType, *FuncType, *TypeVar, *UnionType:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeString,
			}, true
		}
	}
	if mName == "Type" {
		switch t.(type) {
		case PrimType, *TupleType, *DictType, *FuncType, *TypeVar, *UnionType:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeString,
			}, true
		}
	}

	if mName == "Len" {
		switch t {
		case TypeString, TypeBytes, TypeMatch:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			}, true
		}
		switch t.(type) {
		case *TupleType, *DictType:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			}, true
		}
	}
	if u, ok := t.(*UnionType); ok && len(u.Members) > 0 {
		var commonSig *FuncType
		var mergedTPs []TypeParamDef
		var retTypes []Type
		argsMatch := true
		for _, m := range u.Members {
			sig, ok := LookupBuiltinTypeMethod(m, mName)
			if !ok {
				return nil, false
			}
			retTypes = append(retTypes, sig.Ret)
			if commonSig == nil {
				commonSig = sig
				if len(sig.TypeParams) > 0 {
					mergedTPs = append([]TypeParamDef(nil), sig.TypeParams...)
				}
			} else if !commonSig.Arg.Equals(sig.Arg) || commonSig.MinArity != sig.MinArity || commonSig.MaxArity != sig.MaxArity || len(commonSig.TypeParams) != len(sig.TypeParams) {
				argsMatch = false
			} else {
				for i := range commonSig.TypeParams {
					cTP := commonSig.TypeParams[i]
					sTP := sig.TypeParams[i]
					if cTP.Name != sTP.Name {
						argsMatch = false
						break
					}
					if (cTP.Constraint == nil) != (sTP.Constraint == nil) || (cTP.Constraint != nil && !cTP.Constraint.Equals(sTP.Constraint)) {
						argsMatch = false
						break
					}
					if mergedTPs[i].Default == nil || sTP.Default == nil {
						mergedTPs[i].Default = nil
					} else if !mergedTPs[i].Default.Equals(sTP.Default) {
						mergedTPs[i].Default = NewUnionType(mergedTPs[i].Default, sTP.Default)
					}
				}
			}
		}
		if !argsMatch {
			return nil, false
		}
		allEqual := true
		for _, rt := range retTypes[1:] {
			if !rt.Equals(retTypes[0]) {
				allEqual = false
				break
			}
		}
		if allEqual {
			if len(mergedTPs) > 0 {
				cp := *commonSig
				cp.TypeParams = mergedTPs
				return &cp, true
			}
			return commonSig, true
		}
		return &FuncType{
			TypeParams:    mergedTPs,
			Arg:           commonSig.Arg,
			MinArity:      commonSig.MinArity,
			MaxArity:      commonSig.MaxArity,
			Ret:           NewUnionType(retTypes...),
			Overloads:     commonSig.Overloads,
			OverloadUnion: commonSig.OverloadUnion,
		}, true
	}
	if t == TypeString {
		switch mName {
		case "Ord":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeInt}, true
		case "Bytes":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeBytes}, true
		case "Int":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeInt,
			}, true
		case "ParseInt":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      NewUnionType(TypeInt, BuiltinErrorIface),
			}, true
		case "ParseFloat":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(TypeFloat, BuiltinErrorIface),
			}, true
		case "ByteLen":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeInt}, true
		case "ByteAt":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeInt}}, Ret: TypeInt}, true
		case "ByteSlice":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      NewUnionType(TypeString, BuiltinErrorIface),
			}, true
		case "ByteIndex":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeInt,
			}, true
		case "RuneAt":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: NewUnionType(&TupleType{Elems: []Type{TypeString, TypeInt}}, BuiltinErrorIface),
			}, true
		case "Slice":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeString,
			}, true
		case "HasPrefix", "HasSuffix", "Contains":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString}}, Ret: TypeBool}, true
		case "Index":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeInt,
			}, true
		case "LastIndex":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString}}, Ret: TypeInt}, true
		case "Trim", "TrimLeft", "TrimRight":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeString,
			}, true
		case "TrimSpace", "ToLower", "ToUpper":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeString}, true
		case "TrimPrefix", "TrimSuffix":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString}}, Ret: TypeString}, true
		case "Split":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      &TupleType{Elems: []Type{TypeString}, IsVariadic: true},
			}, true
		case "Replace":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString, TypeString, TypeInt}},
				MinArity: 2,
				MaxArity: 3,
				Ret:      TypeString,
			}, true
		case "ReplaceAll":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString, TypeString}},
				Ret: TypeString,
			}, true
		case "Repeat":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeInt}}, Ret: TypeString}, true
		}
	}
	if mName == "Chr" && t == TypeInt {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeString,
		}, true
	}
	if mName == "TryChr" && t == TypeInt {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: NewUnionType(TypeString, BuiltinErrorIface),
		}, true
	}
	if t == TypeBytes {
		switch mName {
		case "Bytes":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeBytes}, true
		case "String":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeString}, true
		case "IsValidString":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeBool}, true
		case "Slice":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeBytes,
			}, true
		case "HasPrefix", "HasSuffix":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeBytes}}, Ret: TypeBool}, true
		case "Index":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeBytes, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeInt,
			}, true
		case "DecodeUTF8":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			}, true
		case "DecodeUTF16", "DecodeUTF32":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeBool}},
				Ret: NewUnionType(TypeString, BuiltinErrorIface),
			}, true
		}
	}
	if mName == "String" && t == TypeInt {
		return &FuncType{
			Arg:      &TupleType{Elems: []Type{TypeInt}},
			MinArity: 0,
			MaxArity: 1,
			Ret:      TypeString,
		}, true
	}
	if mName == "Float" && (t == TypeInt || t == TypeFloat) {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeFloat,
		}, true
	}
	if mName == "Format" && t == TypeFloat {
		return &FuncType{
			Arg:      &TupleType{Elems: []Type{TypeString, TypeInt}},
			MinArity: 0,
			MaxArity: 2,
			Ret:      TypeString,
		}, true
	}
	if mName == "Int" && (t == TypeInt || t == TypeFloat) {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeInt,
		}, true
	}
	if mName == "Abs" {
		if t == TypeInt {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			}, true
		}
		if t == TypeFloat {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeFloat,
			}, true
		}
	}
	if (mName == "Floor" || mName == "Ceil" || mName == "Round") && (t == TypeInt || t == TypeFloat) {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeInt,
		}, true
	}
	if (mName == "IsNaN" || mName == "IsInfinite" || mName == "IsFinite") && t == TypeFloat {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeBool,
		}, true
	}

	if t == TypeRegex {
		switch mName {
		case "Pattern":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeString}, true
		case "Flags":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeString}, true
		case "Test":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString}}, Ret: TypeBool}, true
		case "Match":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString}}, Ret: NewUnionType(TypeMatch, TypeNil)}, true
		case "MatchAt":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString, TypeInt}}, Ret: NewUnionType(TypeMatch, TypeNil)}, true
		case "FindAll":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      &TupleType{Elems: []Type{TypeMatch}, IsVariadic: true},
			}, true
		case "Replace":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString, TypeString}}, Ret: TypeString}, true
		case "ReplaceAll":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString, TypeString}}, Ret: TypeString}, true
		case "Split":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      &TupleType{Elems: []Type{TypeString}, IsVariadic: true},
			}, true
		case "=~":
			return &FuncType{Arg: &TupleType{Elems: []Type{TypeString}}, Ret: NewUnionType(TypeMatch, TypeNil)}, true
		}
	}

	if t == TypeString && mName == "=~" {
		return &FuncType{Arg: &TupleType{Elems: []Type{TypeRegex}}, Ret: NewUnionType(TypeMatch, TypeNil)}, true
	}

	if t == TypeMatch {
		switch mName {
		case "Len":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeInt}, true
		case "Group":
			return &FuncType{Arg: &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}}, Ret: NewUnionType(TypeString, TypeNil)}, true
		case "Groups":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: &TupleType{Elems: []Type{NewUnionType(TypeString, TypeNil)}, IsVariadic: true}}, true
		case "NamedGroups":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: &DictType{Key: TypeString, Value: NewUnionType(TypeString, TypeNil)}}, true
		case "Start":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeInt,
			}, true
		case "End":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeInt,
			}, true
		case "Span":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      &TupleType{Elems: []Type{TypeInt, TypeInt}},
			}, true
		case "ByteStart":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeInt,
			}, true
		case "ByteEnd":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeInt,
			}, true
		case "ByteSpan":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      &TupleType{Elems: []Type{TypeInt, TypeInt}},
			}, true
		case "Text":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeString}, true
		case "Target":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeString}, true
		case "Regex":
			return &FuncType{Arg: &TupleType{Elems: []Type{}}, Ret: TypeRegex}, true
		}
	}

	// Built-in operator methods
	switch mName {
	case "==":
		switch t {
		case TypeInt, TypeFloat, TypeString, TypeBytes, TypeBool, TypeNil, TypeRegex, TypeMatch:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{t}},
				Ret: TypeBool,
			}, true
		}
		switch t.(type) {
		case *TupleType, *DictType:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{t}},
				Ret: TypeBool,
			}, true
		}
	case "<", "<=", ">", ">=":
		switch t {
		case TypeInt, TypeFloat, TypeString:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{t}},
				Ret: TypeBool,
			}, true
		case TypeBytes:
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: TypeBool,
			}, true
		}
	case "+":
		if t == TypeInt {
			return &FuncType{
				Arg:           &TupleType{Elems: []Type{TypeInt}},
				OverloadUnion: "() -> Int | (Int) -> Int",
				Overloads: []*FuncType{
					{Arg: &TupleType{Elems: []Type{}}, Ret: TypeInt},
					{Arg: &TupleType{Elems: []Type{TypeInt}}, Ret: TypeInt},
				},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeInt,
			}, true
		}
		if t == TypeFloat {
			return &FuncType{
				Arg:           &TupleType{Elems: []Type{TypeFloat}},
				OverloadUnion: "() -> Float | (Float) -> Float",
				Overloads: []*FuncType{
					{Arg: &TupleType{Elems: []Type{}}, Ret: TypeFloat},
					{Arg: &TupleType{Elems: []Type{TypeFloat}}, Ret: TypeFloat},
				},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeFloat,
			}, true
		}
		if t == TypeString {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeString}},
				Ret: TypeString,
			}, true
		}
		if tt, ok := t.(*TupleType); ok {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{&TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}}},
				Ret: &TupleType{Elems: append([]Type(nil), tt.Elems...), IsVariadic: true},
			}, true
		}
		if t == TypeBytes {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeBytes}},
				Ret: TypeBytes,
			}, true
		}
	case "-":
		if t == TypeInt {
			return &FuncType{
				Arg:           &TupleType{Elems: []Type{TypeInt}},
				OverloadUnion: "() -> Int | (Int) -> Int",
				Overloads: []*FuncType{
					{Arg: &TupleType{Elems: []Type{}}, Ret: TypeInt},
					{Arg: &TupleType{Elems: []Type{TypeInt}}, Ret: TypeInt},
				},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeInt,
			}, true
		}
		if t == TypeFloat {
			return &FuncType{
				Arg:           &TupleType{Elems: []Type{TypeFloat}},
				OverloadUnion: "() -> Float | (Float) -> Float",
				Overloads: []*FuncType{
					{Arg: &TupleType{Elems: []Type{}}, Ret: TypeFloat},
					{Arg: &TupleType{Elems: []Type{TypeFloat}}, Ret: TypeFloat},
				},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeFloat,
			}, true
		}
	case "*", "/", "%":
		if t == TypeInt {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: TypeInt,
			}, true
		}
		if t == TypeFloat && (mName == "*" || mName == "/") {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeFloat}},
				Ret: TypeFloat,
			}, true
		}
	case "~":
		if t == TypeInt {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: TypeInt,
			}, true
		}
	case "&", "|", "^", ">>":
		if t == TypeInt {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: TypeInt,
			}, true
		}
	case "<<":
		if t == TypeInt {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: TypeInt,
			}, true
		}
		if tt, ok := t.(*TupleType); ok {
			var retT Type
			if tt.IsVariadic {
				retT = tt
			} else {
				newElems := append(append([]Type(nil), tt.Elems...), TypeUnknown)
				retT = &TupleType{Elems: newElems}
			}
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeUnknown}},
				Ret: retT,
			}, true
		}
	case "Append":
		if tt, ok := t.(*TupleType); ok {
			var retT Type
			if tt.IsVariadic {
				retT = tt
			} else {
				newElems := append(append([]Type(nil), tt.Elems...), TypeUnknown)
				retT = &TupleType{Elems: newElems}
			}
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeUnknown}},
				Ret: retT,
			}, true
		}
	case "Prepend":
		if tt, ok := t.(*TupleType); ok {
			newElems := append([]Type{TypeUnknown}, tt.Elems...)
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeUnknown}},
				Ret: &TupleType{Elems: newElems, IsVariadic: tt.IsVariadic},
			}, true
		}
	case "Concat":
		if tt, ok := t.(*TupleType); ok {
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{&TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}}, IsVariadic: true},
				MinArity: 1,
				MaxArity: -1,
				Ret:      &TupleType{Elems: append([]Type(nil), tt.Elems...), IsVariadic: true},
			}, true
		}
	case "Slice":
		if tt, ok := t.(*TupleType); ok {
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeInt, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      &TupleType{Elems: append([]Type(nil), tt.Elems...), IsVariadic: true},
			}, true
		}
	}

	if tt, ok := t.(*TupleType); ok {
		elemT := Type(TypeUnknown)
		if len(tt.Elems) > 0 {
			elemT = NewUnionType(tt.Elems...)
		}
		switch mName {
		case "Join":
			for _, el := range tt.Elems {
				if el != TypeUnknown && !IsAssignableTo(el, BuiltinShowIface) {
					return nil, false
				}
			}
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{TypeString}},
				MinArity: 0,
				MaxArity: 1,
				Ret:      TypeString,
			}, true
		case "Contains":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{elemT}},
				Ret: TypeBool,
			}, true
		case "IndexOf":
			return &FuncType{
				Arg:      &TupleType{Elems: []Type{elemT, TypeInt}},
				MinArity: 1,
				MaxArity: 2,
				Ret:      TypeInt,
			}, true
		case "Reverse":
			var retT Type
			if len(tt.Elems) == 0 {
				retT = &TupleType{Elems: []Type{}, IsVariadic: tt.IsVariadic}
			} else if tt.IsVariadic {
				retT = &TupleType{Elems: []Type{elemT}, IsVariadic: true}
			} else {
				rev := make([]Type, len(tt.Elems))
				for i, el := range tt.Elems {
					rev[len(tt.Elems)-1-i] = el
				}
				retT = &TupleType{Elems: rev}
			}
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: retT,
			}, true
		case "Map":
			uParam := &TypeParamType{Name: "U"}
			cbT := &FuncType{
				Arg: &TupleType{Elems: []Type{elemT}},
				Ret: uParam,
			}
			return &FuncType{
				TypeParams: []TypeParamDef{{Name: "U"}},
				Arg:        &TupleType{Elems: []Type{cbT}},
				Ret:        &TupleType{Elems: []Type{uParam}, IsVariadic: true},
			}, true
		case "Filter":
			cbT := &FuncType{
				Arg: &TupleType{Elems: []Type{elemT}},
				Ret: TypeBool,
			}
			return &FuncType{
				Arg: &TupleType{Elems: []Type{cbT}},
				Ret: &TupleType{Elems: []Type{elemT}, IsVariadic: true},
			}, true
		case "Fold":
			aParam := &TypeParamType{Name: "A"}
			cbT := &FuncType{
				Arg: &TupleType{Elems: []Type{aParam, elemT}},
				Ret: aParam,
			}
			return &FuncType{
				TypeParams: []TypeParamDef{{Name: "A"}},
				Arg:        &TupleType{Elems: []Type{aParam, cbT}},
				Ret:        aParam,
			}, true
		case "Any", "All":
			cbT := &FuncType{
				Arg: &TupleType{Elems: []Type{elemT}},
				Ret: TypeBool,
			}
			return &FuncType{
				Arg: &TupleType{Elems: []Type{cbT}},
				Ret: TypeBool,
			}, true
		}
	}

	if dt, ok := t.(*DictType); ok {
		widen := func(existing, added Type) Type {
			if existing == nil || existing == TypeUnknown {
				return added
			}
			return NewUnionType(existing, added)
		}
		switch mName {
		case "Has":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{dt.Key}},
				Ret: TypeBool,
			}, true
		case "Get":
			dParam := &TypeParamType{Name: "D"}
			return &FuncType{
				TypeParams: []TypeParamDef{{Name: "D", Default: TypeNil}},
				Arg:        &TupleType{Elems: []Type{dt.Key, dParam}},
				MinArity:   1,
				MaxArity:   2,
				Ret:        NewUnionType(dt.Value, dParam),
			}, true
		case "Set":
			k2 := &TypeParamType{Name: "K2"}
			v2 := &TypeParamType{Name: "V2"}
			return &FuncType{
				TypeParams: []TypeParamDef{{Name: "K2"}, {Name: "V2"}},
				Arg:        &TupleType{Elems: []Type{k2, v2}},
				Ret:        &DictType{Key: widen(dt.Key, k2), Value: widen(dt.Value, v2)},
			}, true
		case "Delete":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{dt.Key}},
				Ret: &DictType{Key: dt.Key, Value: dt.Value},
			}, true
		case "Merge":
			k2 := &TypeParamType{Name: "K2"}
			v2 := &TypeParamType{Name: "V2"}
			defK := dt.Key
			if defK == nil {
				defK = TypeUnknown
			}
			defV := dt.Value
			if defV == nil {
				defV = TypeUnknown
			}
			return &FuncType{
				TypeParams: []TypeParamDef{
					{Name: "K2", Default: defK},
					{Name: "V2", Default: defV},
				},
				Arg: &TupleType{Elems: []Type{&DictType{Key: k2, Value: v2}}},
				Ret: &DictType{Key: widen(dt.Key, k2), Value: widen(dt.Value, v2)},
			}, true
		case "Keys":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: &TupleType{Elems: []Type{dt.Key}, IsVariadic: true},
			}, true
		case "Values":
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: &TupleType{Elems: []Type{dt.Value}, IsVariadic: true},
			}, true
		case "Entries":
			entryT := &TupleType{Elems: []Type{dt.Key, dt.Value}}
			return &FuncType{
				Arg: &TupleType{Elems: []Type{}},
				Ret: &TupleType{Elems: []Type{entryT}, IsVariadic: true},
			}, true
		}
	}

	switch mName {
	case "[]":
		if t == TypeMatch {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{NewUnionType(TypeInt, TypeString)}},
				Ret: NewUnionType(TypeString, TypeNil),
			}, true
		}
		if t == TypeString {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: TypeString,
			}, true
		}
		if t == TypeBytes {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: TypeInt,
			}, true
		}
		if tt, ok := t.(*TupleType); ok {
			var elemT Type = TypeUnknown
			if len(tt.Elems) > 0 {
				elemT = NewUnionType(tt.Elems...)
			}
			return &FuncType{
				Arg: &TupleType{Elems: []Type{TypeInt}},
				Ret: elemT,
			}, true
		}
		if dt, ok := t.(*DictType); ok {
			return &FuncType{
				Arg: &TupleType{Elems: []Type{dt.Key}},
				Ret: dt.Value,
			}, true
		}
	}
	return nil, false
}

// StructFieldInfo holds type info of a struct field.
type StructFieldInfo struct {
	Name       string
	Type       Type
	IsEmbedded bool
}

// StructType represents user-defined struct type with fields, embedded structs, and methods.
type StructType struct {
	DeclID typeid.ID
	Name   string
	// DeclModule identifies where the struct was declared: the canonical
	// path of the declaring source file, or a session-local anonymous-root ID.
	// "" means unknown (e.g. a type built from a bare name) and matches any
	// module (see sameStructDecl).
	DeclModule string
	// DeclModuleName is the module's own name, used only to qualify
	// messages; it takes no part in identity.
	DeclModuleName string
	// DeclFilename is the original diagnostic filename, not an identity key.
	DeclFilename    string
	TypeParams      []TypeParamDef
	TypeArgs        []Type
	GenericOrigin   *StructType
	Fields          map[string]Type
	FieldOrder      []string
	Embedded        []*StructType
	DirectFields    map[string]bool
	AmbiguousFields map[string]bool
	Methods         map[string]*FuncType
	instCache       map[string]*StructType
}

func (s *StructType) ClearInstCache() {
	s.instCache = nil
}

func (s *StructType) String() string {
	if len(s.TypeArgs) > 0 {
		var args []string
		for _, a := range s.TypeArgs {
			args = append(args, a.String())
		}
		return fmt.Sprintf("%s[%s]", s.Name, strings.Join(args, ", "))
	}
	return s.Name
}

func (s *StructType) Equals(other Type) bool {
	os, ok := other.(*StructType)
	if !ok || !sameStructDecl(s, os) {
		return false
	}
	if len(s.TypeArgs) != len(os.TypeArgs) {
		return false
	}
	for i := range s.TypeArgs {
		if !s.TypeArgs[i].Equals(os.TypeArgs[i]) {
			return false
		}
	}
	return true
}

// IdentityKey is the language-level identity, distinct from declaration provenance.
func (s *StructType) IdentityKey() typeid.Key {
	return typeid.Identity(s.DeclID)
}

// sameStructDecl uses the shared identity rule when both origins are known.
// Synthetic and unchecked types retain the legacy module/name fallback.
func sameStructDecl(a, b *StructType) bool {
	ak, bk := a.IdentityKey(), b.IdentityKey()
	if ak.Valid() && bk.Valid() {
		return ak == bk
	}
	return a.Name == b.Name && (a.DeclModule == "" || b.DeclModule == "" || a.DeclModule == b.DeclModule)
}

// qualifiedType wraps a Type so String() qualifies any conflicting struct with
// its declaring module name.
type qualifiedType struct {
	typ   Type
	ambig map[string]bool
	local map[string]bool
}

func (q qualifiedType) String() string {
	return formatQualifiedType(q.typ, q.ambig, q.local)
}

// qual returns t for printing in a mismatch message. When any struct name
// refers to multiple distinct module declarations across t and other, each
// colliding struct is qualified with its declaring module name (including inside
// nested type arguments, tuples, dicts, unions, and function signatures).
func qual(t, other Type) fmt.Stringer {
	if t == nil {
		return nil
	}
	ambig, local := conflictingStructNames(t, other)
	if len(ambig) == 0 && len(local) == 0 {
		return t
	}
	return qualifiedType{typ: t, ambig: ambig, local: local}
}

// conflictingStructNames collects simple struct names that resolve to more than
// one distinct non-empty DeclModule across roots.
func conflictingStructNames(roots ...Type) (map[string]bool, map[string]bool) {
	seenTypes := make(map[Type]bool)
	params := make(map[string]string)
	var ambig, local map[string]bool
	byName := make(map[string][]*StructType)
	var visit func(t Type)
	visit = func(t Type) {
		if t == nil {
			return
		}
		switch typ := t.(type) {
		case *TypeParamType:
			shown := shownName(typ.Name)
			if first, ok := params[shown]; ok && first != typ.Name {
				if local == nil {
					local = make(map[string]bool)
				}
				local[shown+"@"] = true
			}
			params[shown] = typ.Name
		case *StructType:
			if seenTypes[typ] {
				return
			}
			seenTypes[typ] = true
			byName[typ.Name] = append(byName[typ.Name], typ)
			for _, a := range typ.TypeArgs {
				visit(a)
			}
		case *InterfaceType:
			if seenTypes[typ] {
				return
			}
			seenTypes[typ] = true
			for _, a := range typ.TypeArgs {
				visit(a)
			}
		case *TupleType:
			if seenTypes[typ] {
				return
			}
			seenTypes[typ] = true
			for _, el := range typ.Elems {
				visit(el)
			}
		case *DictType:
			if seenTypes[typ] {
				return
			}
			seenTypes[typ] = true
			visit(typ.Key)
			visit(typ.Value)
		case *FuncType:
			if seenTypes[typ] {
				return
			}
			seenTypes[typ] = true
			if len(typ.Overloads) > 0 {
				for _, ov := range typ.Overloads {
					visit(ov)
				}
				return
			}
			visit(typ.Arg)
			visit(typ.BlockParam)
			visit(typ.Ret)
		case *UnionType:
			if seenTypes[typ] {
				return
			}
			seenTypes[typ] = true
			for _, m := range typ.Members {
				visit(m)
			}
		}
	}
	for _, r := range roots {
		visit(r)
	}
	for name, list := range byName {
		if len(list) < 2 {
			continue
		}
		firstByModule := make(map[string]typeid.ID)
		for _, s := range list {
			if !s.DeclID.Valid() {
				continue
			}
			if first, ok := firstByModule[s.DeclModule]; ok && first != s.DeclID {
				if local == nil {
					local = make(map[string]bool)
				}
				local[name] = true
			} else {
				firstByModule[s.DeclModule] = s.DeclID
			}
		}
		firstMod := ""
		for _, s := range list {
			if s.DeclModule == "" {
				continue
			}
			if firstMod == "" {
				firstMod = s.DeclModule
			} else if s.DeclModule != firstMod {
				if ambig == nil {
					ambig = make(map[string]bool)
				}
				ambig[name] = true
				break
			}
		}
	}
	return ambig, local
}

func formatQualifiedType(t Type, ambig map[string]bool, local ...map[string]bool) string {
	return formatTypeWith(t, func(s *StructType) string {
		name := s.Name
		if ambig[s.Name] && s.DeclModuleName != "" {
			name = s.DeclModuleName + "::" + name
		}
		if len(local) > 0 && local[0][s.Name] && s.DeclID.Valid() {
			if s.DeclFilename != "" && s.DeclFilename != "-" && s.DeclFilename != "-e" {
				return fmt.Sprintf("%s (declared at %s:%d:%d)", name, s.DeclFilename, s.DeclID.Line, s.DeclID.Col)
			}
			return fmt.Sprintf("%s (declared at %d:%d)", name, s.DeclID.Line, s.DeclID.Col)
		}
		return name
	}, func(p *TypeParamType) string {
		if len(local) > 0 && local[0][shownName(p.Name)+"@"] && p.ParamID.Valid() {
			return fmt.Sprintf("%s (declared at %d:%d)", p, p.ParamID.Line, p.ParamID.Col)
		}
		return p.String()
	})
}

func instCacheKey(typeArgs []Type) string {
	parts := make([]string, len(typeArgs))
	for i, a := range typeArgs {
		parts[i] = formatTypeWith(a, func(s *StructType) string {
			if s.DeclID.Valid() {
				return fmt.Sprintf("%q@%d:%d::%s", s.DeclID.Source, s.DeclID.Line, s.DeclID.Col, s.Name)
			}
			if s.DeclModule != "" {
				return s.DeclModule + "::" + s.Name
			}
			return s.Name
		}, func(p *TypeParamType) string {
			if p.ParamID.Valid() {
				return fmt.Sprintf("%q@%d:%d::%s", p.ParamID.Source, p.ParamID.Line, p.ParamID.Col, p.Name)
			}
			return p.Name
		})
	}
	return strings.Join(parts, ", ")
}

// openParams returns the type parameters of a generic type that is written
// without arguments, and nil for other types.
func openParams(t Type) []TypeParamDef {
	switch typ := t.(type) {
	case *StructType:
		if len(typ.TypeArgs) == 0 {
			return typ.TypeParams
		}
	case *InterfaceType:
		if len(typ.TypeArgs) == 0 {
			return typ.TypeParams
		}
	}
	return nil
}

func formatTypeWith(t Type, structName func(*StructType) string, paramName ...func(*TypeParamType) string) string {
	if t == nil {
		return ""
	}
	switch typ := t.(type) {
	case *TypeParamType:
		if len(paramName) != 0 {
			return paramName[0](typ)
		}
		return typ.String()
	case *StructType:
		name := structName(typ)
		if len(typ.TypeArgs) > 0 {
			args := make([]string, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				args[i] = formatTypeWith(a, structName, paramName...)
			}
			return fmt.Sprintf("%s[%s]", name, strings.Join(args, ", "))
		}
		return name
	case *InterfaceType:
		if len(typ.TypeArgs) > 0 {
			args := make([]string, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				args[i] = formatTypeWith(a, structName, paramName...)
			}
			return fmt.Sprintf("%s[%s]", typ.Name, strings.Join(args, ", "))
		}
		return typ.Name
	case *TupleType:
		if typ.IsVariadic && (len(typ.Elems) == 0 || (len(typ.Elems) == 1 && typ.Elems[0] == TypeUnknown)) {
			return "(...)"
		}
		var b strings.Builder
		b.WriteByte('(')
		for i, el := range typ.Elems {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(formatTypeWith(el, structName, paramName...))
		}
		if typ.IsVariadic {
			if len(typ.Elems) > 0 {
				b.WriteString(", ...")
			} else {
				b.WriteString("...")
			}
		}
		b.WriteByte(')')
		return b.String()
	case *DictType:
		if typ.Key == TypeUnknown && typ.Value == TypeUnknown {
			return "{...}"
		}
		return fmt.Sprintf("{%s: %s}", formatTypeWith(typ.Key, structName, paramName...), formatTypeWith(typ.Value, structName, paramName...))
	case *FuncType:
		if len(typ.Overloads) > 0 {
			parts := make([]string, len(typ.Overloads))
			for i, ov := range typ.Overloads {
				parts[i] = formatTypeWith(ov, structName, paramName...)
			}
			return strings.Join(parts, " | ")
		}
		if typ.OverloadUnion != "" {
			return typ.OverloadUnion
		}
		argStr := formatTypeWith(typ.Arg, structName, paramName...)
		if typ.BlockParam != nil {
			bpStr := formatTypeWith(typ.BlockParam, structName, paramName...)
			if tup, ok := typ.Arg.(*TupleType); ok {
				parts := make([]string, 0, len(tup.Elems)+2)
				for _, el := range tup.Elems {
					parts = append(parts, formatTypeWith(el, structName, paramName...))
				}
				if tup.IsVariadic {
					parts = append(parts, "...")
				}
				parts = append(parts, bpStr)
				argStr = "(" + strings.Join(parts, ", ") + ")"
			} else {
				argStr = fmt.Sprintf("(%s, %s)", formatTypeWith(typ.Arg, structName, paramName...), bpStr)
			}
		}
		return fmt.Sprintf("%s -> %s", argStr, formatTypeWith(typ.Ret, structName, paramName...))
	case *UnionType:
		parts := make([]string, len(typ.Members))
		for i, m := range typ.Members {
			parts[i] = formatTypeWith(m, structName, paramName...)
		}
		return strings.Join(parts, " | ")
	default:
		return t.String()
	}
}

type memberCandidate struct {
	typ    Type
	origin string
}

// LookupMember searches for field or method on StructType with Go-style promotion rules.
// Returns member type, or error if not found or ambiguous.
func (s *StructType) LookupMember(name string) (Type, error) {
	if s.AmbiguousFields != nil && s.AmbiguousFields[name] {
		if s.DirectFields == nil || !s.DirectFields[name] {
			return nil, fmt.Errorf("ambiguous selector '%s' on type %s", name, s.Name)
		}
	}

	// 1. Direct fields & methods on self (depth 0)
	if ft, ok := s.Fields[name]; ok {
		return ft, nil
	}
	if mt, ok := s.Methods[name]; ok {
		return mt, nil
	}

	// 2. BFS on embedded structs depth by depth
	currentLevel := s.Embedded
	visited := make(map[*StructType]bool)
	visited[s] = true

	for len(currentLevel) > 0 {
		var candidates []memberCandidate
		var nextLevel []*StructType

		for _, emb := range currentLevel {
			if visited[emb] {
				continue
			}
			visited[emb] = true

			if ft, ok := emb.Fields[name]; ok {
				candidates = append(candidates, memberCandidate{typ: ft, origin: emb.Name})
			}
			if mt, ok := emb.Methods[name]; ok {
				candidates = append(candidates, memberCandidate{typ: mt, origin: emb.Name})
			}
			nextLevel = append(nextLevel, emb.Embedded...)
		}

		if len(candidates) == 1 {
			return candidates[0].typ, nil
		}
		if len(candidates) > 1 {
			origins := make([]string, len(candidates))
			for i, c := range candidates {
				origins[i] = c.origin
			}
			return nil, fmt.Errorf("ambiguous selector '%s' on type %s (candidates in %s)", name, s.Name, strings.Join(origins, ", "))
		}

		currentLevel = nextLevel
	}

	if name == "Type" {
		return &FuncType{
			Arg: &TupleType{Elems: []Type{}},
			Ret: TypeString,
		}, nil
	}

	return nil, fmt.Errorf("type %s has no field or method '%s'", s.Name, name)
}

// ModuleType represents a loaded module and its exported member types and type definitions.
type ModuleType struct {
	Name    string
	Exports map[string]Type // values/functions/constructors accessible via mod::Member
	Types   map[string]Type // types accessible via mod::Type in type annotations

	sharedParams map[string]bool // see ast.Program.SharedParams
}

func (m *ModuleType) String() string { return "Module<" + m.Name + ">" }
func (m *ModuleType) Equals(other Type) bool {
	om, ok := other.(*ModuleType)
	return ok && m.Name == om.Name
}

// Substitute replaces all TypeParamType occurrences in t with bound types in bindings.
func Substitute(t Type, bindings map[string]Type) Type {
	if t == nil {
		return nil
	}
	switch typ := t.(type) {
	case *TypeParamType:
		if bound, ok := bindings[typ.Name]; ok {
			return bound
		}
		return typ
	case *TupleType:
		newElems := make([]Type, len(typ.Elems))
		for i, el := range typ.Elems {
			newElems[i] = Substitute(el, bindings)
		}
		return &TupleType{Elems: newElems, IsVariadic: typ.IsVariadic}
	case *DictType:
		return &DictType{
			Key:   Substitute(typ.Key, bindings),
			Value: Substitute(typ.Value, bindings),
		}
	case *FuncType:
		var newTPs []TypeParamDef
		if len(typ.TypeParams) > 0 {
			newTPs = make([]TypeParamDef, len(typ.TypeParams))
			for i, tp := range typ.TypeParams {
				innerBindings := bindings
				if _, shadowed := bindings[tp.Name]; shadowed {
					innerBindings = make(map[string]Type)
					for k, v := range bindings {
						if k != tp.Name {
							innerBindings[k] = v
						}
					}
				}
				newTPs[i] = TypeParamDef{
					Name:       tp.Name,
					Constraint: Substitute(tp.Constraint, innerBindings),
					Default:    Substitute(tp.Default, innerBindings),
				}
			}
		}
		newF := &FuncType{
			TypeParams:    newTPs,
			TypeArgs:      typ.TypeArgs,
			Arg:           Substitute(typ.Arg, bindings),
			OverloadUnion: typ.OverloadUnion,
			MinArity:      typ.MinArity,
			MaxArity:      typ.MaxArity,
			BlockParam:    Substitute(typ.BlockParam, bindings),
			BlockOpt:      typ.BlockOpt,
			Ret:           Substitute(typ.Ret, bindings),
		}
		if len(typ.Overloads) > 0 {
			newF.Overloads = make([]*FuncType, len(typ.Overloads))
			for i, ov := range typ.Overloads {
				newF.Overloads[i] = Substitute(ov, bindings).(*FuncType)
			}
			if len(newF.Overloads) == 2 && typ.OverloadUnion != "" {
				newF.OverloadUnion = fmt.Sprintf("%s | %s", newF.Overloads[0].String(), newF.Overloads[1].String())
			}
		}
		return newF
	case *UnionType:
		newMembers := make([]Type, len(typ.Members))
		for i, m := range typ.Members {
			newMembers[i] = Substitute(m, bindings)
		}
		return NewUnionType(newMembers...)
	case *StructType:
		if len(typ.TypeArgs) > 0 {
			newArgs := make([]Type, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				newArgs[i] = Substitute(a, bindings)
			}
			origin := typ.GenericOrigin
			if origin == nil {
				origin = typ
			}
			return InstantiateStruct(origin, newArgs)
		}
		if len(typ.TypeParams) > 0 {
			newArgs := make([]Type, len(typ.TypeParams))
			allBound := true
			for i, tp := range typ.TypeParams {
				if b, ok := bindings[tp.Name]; ok {
					newArgs[i] = b
				} else {
					allBound = false
					break
				}
			}
			if allBound {
				return InstantiateStruct(typ, newArgs)
			}
		}
		return typ
	case *InterfaceType:
		if len(typ.TypeArgs) > 0 {
			newArgs := make([]Type, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				newArgs[i] = Substitute(a, bindings)
			}
			origin := typ.GenericOrigin
			if origin == nil {
				origin = typ
			}
			return InstantiateInterface(origin, newArgs)
		}
		if len(typ.TypeParams) > 0 {
			newArgs := make([]Type, len(typ.TypeParams))
			allBound := true
			for i, tp := range typ.TypeParams {
				if b, ok := bindings[tp.Name]; ok {
					newArgs[i] = b
				} else {
					allBound = false
					break
				}
			}
			if allBound {
				return InstantiateInterface(typ, newArgs)
			}
		}
		return typ
	default:
		return t
	}
}

// SubstituteSelf replaces all SelfType occurrences in t with selfType.
func SubstituteSelf(t Type, selfType Type) Type {
	return substituteSelf(t, selfType, nil)
}

// substituteSelf is SubstituteSelf; active holds the interfaces it is inside of,
// as the constraint of a method may be the interface that declares the method.
func substituteSelf(t Type, selfType Type, active map[*InterfaceType]bool) Type {
	if t == nil || selfType == nil {
		return t
	}
	switch typ := t.(type) {
	case *SelfType:
		return selfType
	case *TupleType:
		changed := false
		newElems := make([]Type, len(typ.Elems))
		for i, el := range typ.Elems {
			subEl := substituteSelf(el, selfType, active)
			if subEl != el {
				changed = true
			}
			newElems[i] = subEl
		}
		if !changed {
			return typ
		}
		return &TupleType{Elems: newElems, IsVariadic: typ.IsVariadic}
	case *DictType:
		subKey := substituteSelf(typ.Key, selfType, active)
		subVal := substituteSelf(typ.Value, selfType, active)
		if subKey == typ.Key && subVal == typ.Value {
			return typ
		}
		return &DictType{Key: subKey, Value: subVal}
	case *FuncType:
		subArg := substituteSelf(typ.Arg, selfType, active)
		subBlock := substituteSelf(typ.BlockParam, selfType, active)
		subRet := substituteSelf(typ.Ret, selfType, active)
		changed := subArg != typ.Arg || subBlock != typ.BlockParam || subRet != typ.Ret
		var newTPs []TypeParamDef
		if len(typ.TypeParams) > 0 {
			newTPs = make([]TypeParamDef, len(typ.TypeParams))
			for i, tp := range typ.TypeParams {
				subC := substituteSelf(tp.Constraint, selfType, active)
				subD := substituteSelf(tp.Default, selfType, active)
				if subC != tp.Constraint || subD != tp.Default {
					changed = true
				}
				newTPs[i] = TypeParamDef{
					Name:       tp.Name,
					Constraint: subC,
					Default:    subD,
				}
			}
		}
		var newOverloads []*FuncType
		if len(typ.Overloads) > 0 {
			newOverloads = make([]*FuncType, len(typ.Overloads))
			for i, ov := range typ.Overloads {
				subOv := substituteSelf(ov, selfType, active).(*FuncType)
				if subOv != ov {
					changed = true
				}
				newOverloads[i] = subOv
			}
		}
		if !changed {
			return typ
		}
		newF := &FuncType{
			TypeParams:    newTPs,
			TypeArgs:      typ.TypeArgs,
			Arg:           subArg,
			OverloadUnion: typ.OverloadUnion,
			Overloads:     newOverloads,
			MinArity:      typ.MinArity,
			MaxArity:      typ.MaxArity,
			BlockParam:    subBlock,
			BlockOpt:      typ.BlockOpt,
			Ret:           subRet,
		}
		if len(newF.Overloads) == 2 && typ.OverloadUnion != "" {
			newF.OverloadUnion = fmt.Sprintf("%s | %s", newF.Overloads[0].String(), newF.Overloads[1].String())
		}
		return newF
	case *UnionType:
		changed := false
		newMembers := make([]Type, len(typ.Members))
		for i, m := range typ.Members {
			subM := substituteSelf(m, selfType, active)
			if subM != m {
				changed = true
			}
			newMembers[i] = subM
		}
		if !changed {
			return typ
		}
		return NewUnionType(newMembers...)
	case *StructType:
		if len(typ.TypeArgs) > 0 {
			changed := false
			newArgs := make([]Type, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				subA := substituteSelf(a, selfType, active)
				if subA != a {
					changed = true
				}
				newArgs[i] = subA
			}
			if !changed {
				return typ
			}
			origin := typ.GenericOrigin
			if origin == nil {
				origin = typ
			}
			return InstantiateStruct(origin, newArgs)
		}
		return typ
	case *InterfaceType:
		if active[typ] {
			return typ
		}
		if active == nil {
			active = make(map[*InterfaceType]bool)
		}
		active[typ] = true
		defer delete(active, typ)
		var newArgs []Type
		changed := false
		if len(typ.TypeArgs) > 0 {
			newArgs = make([]Type, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				subA := substituteSelf(a, selfType, active)
				if subA != a {
					changed = true
				}
				newArgs[i] = subA
			}
		}
		newMethods := make(map[string]*FuncType, len(typ.Methods))
		for mName, mSig := range typ.Methods {
			subSig := substituteSelf(mSig, selfType, active).(*FuncType)
			if subSig != mSig {
				changed = true
			}
			newMethods[mName] = subSig
		}
		var newEmbedded []*InterfaceType
		if len(typ.Embedded) > 0 {
			newEmbedded = make([]*InterfaceType, len(typ.Embedded))
			for i, emb := range typ.Embedded {
				subEmb := substituteSelf(emb, selfType, active).(*InterfaceType)
				if subEmb != emb {
					changed = true
				}
				newEmbedded[i] = subEmb
			}
		}
		if !changed {
			return typ
		}
		return &InterfaceType{
			Name:          typ.Name,
			TypeParams:    typ.TypeParams,
			TypeArgs:      newArgs,
			GenericOrigin: typ.GenericOrigin,
			Methods:       newMethods,
			Embedded:      newEmbedded,
		}
	default:
		return t
	}
}

// ReplaceType recursively replaces all occurrences of target type with replacement in t.
func ReplaceType(t Type, target Type, replacement Type) Type {
	if t == nil || target == nil || replacement == nil {
		return t
	}
	if t.Equals(target) {
		return replacement
	}
	switch typ := t.(type) {
	case *TupleType:
		changed := false
		newElems := make([]Type, len(typ.Elems))
		for i, el := range typ.Elems {
			subEl := ReplaceType(el, target, replacement)
			if subEl != el {
				changed = true
			}
			newElems[i] = subEl
		}
		if !changed {
			return typ
		}
		return &TupleType{Elems: newElems, IsVariadic: typ.IsVariadic}
	case *DictType:
		subKey := ReplaceType(typ.Key, target, replacement)
		subVal := ReplaceType(typ.Value, target, replacement)
		if subKey == typ.Key && subVal == typ.Value {
			return typ
		}
		return &DictType{Key: subKey, Value: subVal}
	case *FuncType:
		subArg := ReplaceType(typ.Arg, target, replacement)
		subBlock := ReplaceType(typ.BlockParam, target, replacement)
		subRet := ReplaceType(typ.Ret, target, replacement)
		changed := subArg != typ.Arg || subBlock != typ.BlockParam || subRet != typ.Ret
		var newTPs []TypeParamDef
		if len(typ.TypeParams) > 0 {
			newTPs = make([]TypeParamDef, len(typ.TypeParams))
			for i, tp := range typ.TypeParams {
				subC := ReplaceType(tp.Constraint, target, replacement)
				subD := ReplaceType(tp.Default, target, replacement)
				if subC != tp.Constraint || subD != tp.Default {
					changed = true
				}
				newTPs[i] = TypeParamDef{
					Name:       tp.Name,
					Constraint: subC,
					Default:    subD,
				}
			}
		}
		var newOverloads []*FuncType
		if len(typ.Overloads) > 0 {
			newOverloads = make([]*FuncType, len(typ.Overloads))
			for i, ov := range typ.Overloads {
				subOv := ReplaceType(ov, target, replacement).(*FuncType)
				if subOv != ov {
					changed = true
				}
				newOverloads[i] = subOv
			}
		}
		if !changed {
			return typ
		}
		newF := &FuncType{
			TypeParams:    newTPs,
			TypeArgs:      typ.TypeArgs,
			Arg:           subArg,
			OverloadUnion: typ.OverloadUnion,
			Overloads:     newOverloads,
			MinArity:      typ.MinArity,
			MaxArity:      typ.MaxArity,
			BlockParam:    subBlock,
			BlockOpt:      typ.BlockOpt,
			Ret:           subRet,
		}
		if len(newF.Overloads) == 2 && typ.OverloadUnion != "" {
			newF.OverloadUnion = fmt.Sprintf("%s | %s", newF.Overloads[0].String(), newF.Overloads[1].String())
		}
		return newF
	case *UnionType:
		changed := false
		newMembers := make([]Type, len(typ.Members))
		for i, m := range typ.Members {
			subM := ReplaceType(m, target, replacement)
			if subM != m {
				changed = true
			}
			newMembers[i] = subM
		}
		if !changed {
			return typ
		}
		return NewUnionType(newMembers...)
	case *StructType:
		if len(typ.TypeArgs) > 0 {
			changed := false
			newArgs := make([]Type, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				subA := ReplaceType(a, target, replacement)
				if subA != a {
					changed = true
				}
				newArgs[i] = subA
			}
			if !changed {
				return typ
			}
			origin := typ.GenericOrigin
			if origin == nil {
				origin = typ
			}
			return InstantiateStruct(origin, newArgs)
		}
		return typ
	case *InterfaceType:
		var newArgs []Type
		changed := false
		if len(typ.TypeArgs) > 0 {
			newArgs = make([]Type, len(typ.TypeArgs))
			for i, a := range typ.TypeArgs {
				subA := ReplaceType(a, target, replacement)
				if subA != a {
					changed = true
				}
				newArgs[i] = subA
			}
		}
		newMethods := make(map[string]*FuncType, len(typ.Methods))
		for mName, mSig := range typ.Methods {
			subSig := ReplaceType(mSig, target, replacement).(*FuncType)
			if subSig != mSig {
				changed = true
			}
			newMethods[mName] = subSig
		}
		var newEmbedded []*InterfaceType
		if len(typ.Embedded) > 0 {
			newEmbedded = make([]*InterfaceType, len(typ.Embedded))
			for i, emb := range typ.Embedded {
				subEmb := ReplaceType(emb, target, replacement).(*InterfaceType)
				if subEmb != emb {
					changed = true
				}
				newEmbedded[i] = subEmb
			}
		}
		if !changed {
			return typ
		}
		return &InterfaceType{
			Name:          typ.Name,
			TypeParams:    typ.TypeParams,
			TypeArgs:      newArgs,
			GenericOrigin: typ.GenericOrigin,
			Methods:       newMethods,
			Embedded:      newEmbedded,
		}
	default:
		return t
	}
}

// InstantiateStruct specializes a generic StructType with concrete type arguments.
func InstantiateStruct(s *StructType, typeArgs []Type) *StructType {
	if s == nil || len(typeArgs) == 0 {
		return s
	}
	origin := s.GenericOrigin
	if origin == nil {
		origin = s
	}
	if len(typeArgs) < len(origin.TypeParams) {
		fullArgs := make([]Type, len(origin.TypeParams))
		copy(fullArgs, typeArgs)
		bindings := make(map[string]Type)
		for i := 0; i < len(typeArgs); i++ {
			bindings[origin.TypeParams[i].Name] = typeArgs[i]
		}
		for i := len(typeArgs); i < len(origin.TypeParams); i++ {
			if origin.TypeParams[i].Default != nil {
				fullArgs[i] = Substitute(origin.TypeParams[i].Default, bindings)
			} else {
				fullArgs[i] = TypeUnknown
			}
			bindings[origin.TypeParams[i].Name] = fullArgs[i]
		}
		typeArgs = fullArgs
	}
	cacheKey := instCacheKey(typeArgs)
	if origin.instCache != nil {
		if cached, ok := origin.instCache[cacheKey]; ok {
			return cached
		}
	}

	inst := &StructType{
		Name:            origin.Name,
		DeclID:          origin.DeclID,
		DeclModule:      origin.DeclModule,
		DeclModuleName:  origin.DeclModuleName,
		DeclFilename:    origin.DeclFilename,
		TypeParams:      origin.TypeParams,
		TypeArgs:        typeArgs,
		GenericOrigin:   origin,
		FieldOrder:      origin.FieldOrder,
		Fields:          make(map[string]Type),
		Methods:         make(map[string]*FuncType),
		DirectFields:    origin.DirectFields,
		AmbiguousFields: origin.AmbiguousFields,
	}
	if origin.instCache == nil {
		origin.instCache = make(map[string]*StructType)
	}
	origin.instCache[cacheKey] = inst

	bindings := make(map[string]Type)
	for i, tp := range origin.TypeParams {
		if i < len(typeArgs) {
			bindings[tp.Name] = typeArgs[i]
		}
	}

	for fName, fType := range origin.Fields {
		inst.Fields[fName] = Substitute(fType, bindings)
	}
	for mName, mType := range origin.Methods {
		inst.Methods[mName] = Substitute(mType, bindings).(*FuncType)
	}
	for _, emb := range origin.Embedded {
		inst.Embedded = append(inst.Embedded, Substitute(emb, bindings).(*StructType))
	}

	return inst
}

// InstantiateInterface specializes a generic InterfaceType with concrete type arguments.
func InstantiateInterface(i *InterfaceType, typeArgs []Type) *InterfaceType {
	if i == nil || len(typeArgs) == 0 {
		return i
	}
	origin := i.GenericOrigin
	if origin == nil {
		origin = i
	}
	if len(typeArgs) < len(origin.TypeParams) {
		fullArgs := make([]Type, len(origin.TypeParams))
		copy(fullArgs, typeArgs)
		bindings := make(map[string]Type)
		for idx := 0; idx < len(typeArgs); idx++ {
			bindings[origin.TypeParams[idx].Name] = typeArgs[idx]
		}
		for idx := len(typeArgs); idx < len(origin.TypeParams); idx++ {
			if origin.TypeParams[idx].Default != nil {
				fullArgs[idx] = Substitute(origin.TypeParams[idx].Default, bindings)
			} else {
				fullArgs[idx] = TypeUnknown
			}
			bindings[origin.TypeParams[idx].Name] = fullArgs[idx]
		}
		typeArgs = fullArgs
	}
	cacheKey := instCacheKey(typeArgs)
	if origin.instCache != nil {
		if cached, ok := origin.instCache[cacheKey]; ok {
			return cached
		}
	}

	inst := &InterfaceType{
		Name:          origin.Name,
		TypeParams:    origin.TypeParams,
		TypeArgs:      typeArgs,
		GenericOrigin: origin,
		Methods:       make(map[string]*FuncType),
	}
	if origin.instCache == nil {
		origin.instCache = make(map[string]*InterfaceType)
	}
	origin.instCache[cacheKey] = inst

	bindings := make(map[string]Type)
	for j, tp := range origin.TypeParams {
		if j < len(typeArgs) {
			bindings[tp.Name] = typeArgs[j]
		}
	}

	for mName, mType := range origin.Methods {
		inst.Methods[mName] = Substitute(mType, bindings).(*FuncType)
	}
	for _, emb := range origin.Embedded {
		inst.Embedded = append(inst.Embedded, Substitute(emb, bindings).(*InterfaceType))
	}

	return inst
}

// ValidateTypeConstraints validates type arguments against type parameter constraints.
func ValidateTypeConstraints(typeParams []TypeParamDef, typeArgs []Type) error {
	if len(typeArgs) > len(typeParams) {
		return fmt.Errorf("expected at most %d type arguments, got %d", len(typeParams), len(typeArgs))
	}
	if len(typeArgs) < len(typeParams) {
		for i := len(typeArgs); i < len(typeParams); i++ {
			if typeParams[i].Default == nil {
				return fmt.Errorf("expected %d type arguments, got %d", len(typeParams), len(typeArgs))
			}
		}
	}
	bindings := make(map[string]Type)
	fullArgs := make([]Type, len(typeParams))
	for i, tp := range typeParams {
		if i < len(typeArgs) {
			fullArgs[i] = typeArgs[i]
		} else {
			fullArgs[i] = Substitute(tp.Default, bindings)
		}
		bindings[tp.Name] = fullArgs[i]
	}
	for i, tp := range typeParams {
		if tp.Constraint != nil {
			subConstraint := Substitute(tp.Constraint, bindings)
			if !ContainsSelfOrParam(fullArgs[i]) && !ContainsSelfOrParam(subConstraint) {
				if !IsAssignableTo(fullArgs[i], subConstraint) {
					return fmt.Errorf("type %s does not satisfy constraint %s for type parameter %s", qual(fullArgs[i], subConstraint), qual(subConstraint, fullArgs[i]), shownName(tp.Name))
				}
			}
		}
	}
	return nil
}

// UnescapeRegexPattern unescapes \/ to / while preserving \\.
func UnescapeRegexPattern(rawPat string) string {
	return ast.UnescapeRegexPattern(rawPat)
}

// CanonicalizeRegexFlags validates and returns deduplicated, canonically sorted ('i', 'm', 's', 'U') flags.
func CanonicalizeRegexFlags(flags string) (string, error) {
	flagSet := make(map[rune]bool)
	for _, fl := range flags {
		switch fl {
		case 'i', 'm', 's', 'U':
			flagSet[fl] = true
		default:
			return "", fmt.Errorf("unknown regex flag: %c", fl)
		}
	}

	var sb strings.Builder
	for _, fl := range []rune{'i', 'm', 's', 'U'} {
		if flagSet[fl] {
			sb.WriteRune(fl)
		}
	}
	return sb.String(), nil
}

// ValidateRegex verifies pattern and flags compile under Go regexp syntax.
func ValidateRegex(pattern, flags string) error {
	canonFlags, err := CanonicalizeRegexFlags(flags)
	if err != nil {
		return err
	}

	var prefix strings.Builder
	if len(canonFlags) > 0 {
		prefix.WriteString("(?" + canonFlags + ")")
	}

	_, err = regexp.Compile(prefix.String() + pattern)
	if err != nil {
		return fmt.Errorf("invalid regex pattern: %w", err)
	}
	return nil
}

// TypesCanOverlap returns true if a runtime value could simultaneously belong to or match both t1 and t2.
func TypesCanOverlap(t1, t2 Type) bool {
	if t1 == nil || t2 == nil || t1 == TypeUnknown || t2 == TypeUnknown {
		return true
	}
	if u1, ok := t1.(*UnionType); ok {
		for _, m := range u1.Members {
			if TypesCanOverlap(m, t2) {
				return true
			}
		}
		return false
	}
	if u2, ok := t2.(*UnionType); ok {
		for _, m := range u2.Members {
			if TypesCanOverlap(t1, m) {
				return true
			}
		}
		return false
	}
	if IsAssignableTo(t1, t2) || IsAssignableTo(t2, t1) {
		return true
	}
	if tup1, ok := t1.(*TupleType); ok {
		if tup2, ok := t2.(*TupleType); ok {
			if tup1.IsVariadic && len(tup1.Elems) == 0 {
				tup1 = &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
			}
			if tup2.IsVariadic && len(tup2.Elems) == 0 {
				tup2 = &TupleType{Elems: []Type{TypeUnknown}, IsVariadic: true}
			}
			// Case 1: both fixed-length
			if !tup1.IsVariadic && !tup2.IsVariadic {
				if len(tup1.Elems) != len(tup2.Elems) {
					return false
				}
				for i := range tup1.Elems {
					if !TypesCanOverlap(tup1.Elems[i], tup2.Elems[i]) {
						return false
					}
				}
				return true
			}
			// Case 2: tup1 fixed, tup2 variadic
			if !tup1.IsVariadic && tup2.IsVariadic {
				minReq := len(tup2.Elems) - 1
				if len(tup1.Elems) < minReq {
					return false
				}
				lastIdx2 := len(tup2.Elems) - 1
				for i := range tup1.Elems {
					var el2 Type
					if i < lastIdx2 {
						el2 = tup2.Elems[i]
					} else {
						el2 = tup2.Elems[lastIdx2]
					}
					if !TypesCanOverlap(tup1.Elems[i], el2) {
						return false
					}
				}
				return true
			}
			// Case 3: tup1 variadic, tup2 fixed
			if tup1.IsVariadic && !tup2.IsVariadic {
				minReq := len(tup1.Elems) - 1
				if len(tup2.Elems) < minReq {
					return false
				}
				lastIdx1 := len(tup1.Elems) - 1
				for i := range tup2.Elems {
					var el1 Type
					if i < lastIdx1 {
						el1 = tup1.Elems[i]
					} else {
						el1 = tup1.Elems[lastIdx1]
					}
					if !TypesCanOverlap(el1, tup2.Elems[i]) {
						return false
					}
				}
				return true
			}
			// Case 4: both variadic
			maxPrefix := len(tup1.Elems)
			if len(tup2.Elems) > maxPrefix {
				maxPrefix = len(tup2.Elems)
			}
			lastIdx1 := len(tup1.Elems) - 1
			lastIdx2 := len(tup2.Elems) - 1
			for i := 0; i < maxPrefix; i++ {
				var el1, el2 Type
				if i < lastIdx1 {
					el1 = tup1.Elems[i]
				} else {
					el1 = tup1.Elems[lastIdx1]
				}
				if i < lastIdx2 {
					el2 = tup2.Elems[i]
				} else {
					el2 = tup2.Elems[lastIdx2]
				}
				if !TypesCanOverlap(el1, el2) {
					return false
				}
			}
			return true
		}
		return false
	}
	if d1, ok := t1.(*DictType); ok {
		if d2, ok := t2.(*DictType); ok {
			return TypesCanOverlap(d1.Key, d2.Key) && TypesCanOverlap(d1.Value, d2.Value)
		}
		return false
	}
	return false
}

// ContainsSelfOrParam returns true if t contains SelfType or TypeParamType.
func ContainsSelfOrParam(t Type) bool {
	switch t.(type) {
	case *SelfType, *TypeParamType:
		return true
	}
	return anyTypePart(t, ContainsSelfOrParam)
}

// anyTypePart reports whether f is true for a type that t is directly made of.
// Structs and interfaces are made of their type arguments.
func anyTypePart(t Type, f func(Type) bool) bool {
	switch typ := t.(type) {
	case *TupleType:
		return slices.ContainsFunc(typ.Elems, f)
	case *DictType:
		return f(typ.Key) || f(typ.Value)
	case *FuncType:
		return f(typ.Arg) || f(typ.BlockParam) || f(typ.Ret) ||
			slices.ContainsFunc(typ.Overloads, func(ov *FuncType) bool { return f(ov) }) ||
			slices.ContainsFunc(typ.TypeParams, func(tp TypeParamDef) bool { return f(tp.Constraint) || f(tp.Default) })
	case *UnionType:
		return slices.ContainsFunc(typ.Members, f)
	case *StructType:
		return slices.ContainsFunc(typ.TypeArgs, f)
	case *InterfaceType:
		return slices.ContainsFunc(typ.TypeArgs, f)
	}
	return false
}
