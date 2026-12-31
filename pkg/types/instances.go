package types

import (
	"maps"
	"slices"
)

// completeInstances fills in the instances of s again. An instance made inside
// the declaration of s has only the members known at that point, so this is
// called when all fields and method signatures are known. The instances are
// changed in place because other types already refer to them. They are left as
// they are if filling them in would not end.
func (s *StructType) completeInstances() {
	if len(s.instCache) == 0 {
		return
	}
	s.expansion = newExpansion(s, s.TypeParams)
	if s.expansion.endless() {
		return
	}
	for _, inst := range slices.Collect(maps.Values(s.instCache)) {
		inst.fill()
	}
}

// updateMethod updates one method in the instances of s after its return type
// was inferred, except in self, which inference updates.
func (s *StructType) updateMethod(name string, self *StructType) {
	method := s.Methods[name]
	if s.expansion != nil {
		s.expansion.addReturnTypes(method)
	}
	if len(s.instCache) == 0 || len(s.instCache) == 1 && self != nil {
		return
	}
	if s.expansion == nil {
		s.expansion = newExpansion(s, s.TypeParams)
	}
	if s.expansion.endless() {
		return
	}
	for _, inst := range slices.Collect(maps.Values(s.instCache)) {
		if inst != self {
			inst.Methods[name] = Substitute(method, inst.typeBindings()).(*FuncType)
		}
	}
}

// completeInstances is the same as for a struct.
func (i *InterfaceType) completeInstances() {
	if len(i.instCache) == 0 {
		return
	}
	if newExpansion(i, i.TypeParams).endless() {
		return
	}
	for _, inst := range slices.Collect(maps.Values(i.instCache)) {
		inst.fill()
	}
}

// expansion records how the members of a generic declaration pass its type
// parameters on to the declaration itself. It tells whether filling in one
// instance requires ever larger ones, as in struct N[T] with a field of type
// N[N[T]]: a type parameter, followed through the type arguments that the
// members give to the declaration, comes back to its own position inside a
// larger type. Return types that are inferred later can be added.
type expansion struct {
	decl    Type
	params  []TypeParamDef
	flow    [][]int // from parameter, to position: 0, passedOn or enlarged
	visited map[Type]bool
}

const (
	passedOn = 1 // the parameter itself is passed on
	enlarged = 2 // a type that contains the parameter is passed on
)

func newExpansion(decl Type, params []TypeParamDef) *expansion {
	e := &expansion{decl: decl, params: params, flow: make([][]int, len(params)), visited: make(map[Type]bool)}
	for from := range e.flow {
		e.flow[from] = make([]int, len(params))
	}
	e.visit(decl)
	e.close()
	return e
}

// addReturnTypes adds the return types of a method. The method itself may have
// been visited before they were known.
func (e *expansion) addReturnTypes(method *FuncType) {
	e.visit(method.Ret)
	for _, ov := range method.Overloads {
		e.visit(ov.Ret)
	}
	e.close()
}

// visit records the arguments given to decl in t. It always returns false, so
// that anyTypePart visits every part.
func (e *expansion) visit(t Type) bool {
	if t == nil || e.visited[t] {
		return false
	}
	e.visited[t] = true
	var args []Type
	var origin Type
	switch typ := t.(type) {
	case *StructType:
		args, origin = typ.TypeArgs, typ.GenericOrigin
	case *InterfaceType:
		args, origin = typ.TypeArgs, typ.GenericOrigin
	default:
		return anyTypePart(t, e.visit)
	}
	open := t == e.decl
	for to, a := range args {
		e.visit(a)
		for from, tp := range e.params {
			if !mentionsParam(a, tp.Name) {
				continue
			}
			open = true
			if origin != e.decl || to >= len(e.params) {
				continue
			}
			if growsParam(a, tp.Name) {
				e.flow[from][to] = enlarged
			} else {
				e.flow[from][to] = max(e.flow[from][to], passedOn)
			}
		}
	}
	// Only the members of an instance that depends on the parameters change
	// with them.
	if !open {
		return false
	}
	if st, ok := t.(*StructType); ok {
		for _, f := range st.Fields {
			e.visit(f)
		}
		for _, m := range st.Methods {
			e.visit(m)
		}
		return false
	}
	return anyTypePart(t, e.visit)
}

// close adds to flow what is passed on through other parameters.
func (e *expansion) close() {
	for via := range e.params {
		for from := range e.params {
			for to := range e.params {
				if e.flow[from][via] != 0 && e.flow[via][to] != 0 {
					e.flow[from][to] = max(e.flow[from][to], e.flow[from][via], e.flow[via][to])
				}
			}
		}
	}
}

// endless reports whether filling in one instance requires ever larger ones.
func (e *expansion) endless() bool {
	for i := range e.params {
		if e.flow[i][i] == enlarged {
			return true
		}
	}
	return false
}

// mentionsParam reports whether Substitute replaces a type parameter called
// name in t.
func mentionsParam(t Type, name string) bool {
	var params []TypeParamDef
	switch typ := t.(type) {
	case nil:
		return false
	case *TypeParamType:
		return typ.Name == name
	case *StructType:
		if len(typ.TypeArgs) == 0 {
			params = typ.TypeParams
		}
	case *InterfaceType:
		for _, a := range typ.TypeArgs {
			if mentionsParam(a, name) {
				return true
			}
		}
		if len(typ.TypeArgs) == 0 {
			params = typ.TypeParams
		}
		return hasParam(params, name)
	}
	return hasParam(params, name) || anyTypePart(t, func(part Type) bool { return mentionsParam(part, name) })
}

func hasParam(params []TypeParamDef, name string) bool {
	for _, tp := range params {
		if tp.Name == name {
			return true
		}
	}
	return false
}

// growsParam reports whether t, which mentions the type parameter called name,
// contains it inside a larger type. A union does not grow if it is made of the
// same members again.
func growsParam(t Type, name string) bool {
	switch typ := t.(type) {
	case *TypeParamType:
		return false
	case *UnionType:
		for _, m := range typ.Members {
			if mentionsParam(m, name) && growsParam(m, name) {
				return true
			}
		}
		return false
	}
	return true
}
