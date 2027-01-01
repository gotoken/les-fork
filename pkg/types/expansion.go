package types

// A method of List[T] may return List[List[T]], whose method returns
// List[List[List[T]]], and so on. Substituting the members of every instance as
// soon as it is made would not end, so such instances are expanded on first use.

// expansions records the type arguments of the instances of one generic struct
// whose members are being substituted, innermost last.
type expansions [][]Type

// defers reports whether the members of an instance with args must wait until
// they are used. An instance reached from the members of a smaller one may be
// the start of an endless sequence. Instances that are no larger than the
// innermost one are finite in number, so they are expanded at once.
func (e expansions) defers(args []Type) bool {
	return len(e) > 0 && typeArgsSize(args) > typeArgsSize(e[len(e)-1])
}

// Expand substitutes the members of an instance that InstantiateStruct left
// for later. It does nothing for other structs.
func (s *StructType) Expand() {
	if !s.pending {
		return
	}
	s.pending = false
	origin := s.GenericOrigin
	origin.expanding = append(origin.expanding, s.TypeArgs)
	bindings := make(map[string]Type)
	for i, tp := range origin.TypeParams {
		if i < len(s.TypeArgs) {
			bindings[tp.Name] = s.TypeArgs[i]
		}
	}
	// An instance made while the fields were being declared has a short list.
	s.FieldOrder = origin.FieldOrder
	for fName, fType := range origin.Fields {
		s.Fields[fName] = Substitute(fType, bindings)
	}
	for mName, mType := range origin.Methods {
		s.Methods[mName] = Substitute(mType, bindings).(*FuncType)
	}
	for _, emb := range origin.Embedded {
		s.Embedded = append(s.Embedded, Substitute(emb, bindings).(*StructType))
	}
	origin.expanding = origin.expanding[:len(origin.expanding)-1]
}

// typeArgsSize returns the number of types written in args. Types can share
// their parts, so each part is counted once and its size reused.
func typeArgsSize(args []Type) float64 {
	sizes := make(map[Type]float64)
	var size func(Type) float64
	size = func(t Type) float64 {
		if t == nil {
			return 0
		}
		if n, ok := sizes[t]; ok {
			return n
		}
		n := 1.0
		for _, part := range writtenParts(t) {
			n += size(part)
		}
		sizes[t] = n
		return n
	}
	total := 0.0
	for _, a := range args {
		total += size(a)
	}
	return total
}

// writtenParts returns the types that t is directly written with. Those of a
// struct or an interface are its type arguments, not its members.
func writtenParts(t Type) []Type {
	switch typ := t.(type) {
	case *TupleType:
		return typ.Elems
	case *DictType:
		return []Type{typ.Key, typ.Value}
	case *UnionType:
		return typ.Members
	case *StructType:
		return typ.TypeArgs
	case *InterfaceType:
		return typ.TypeArgs
	case *FuncType:
		parts := []Type{typ.Arg, typ.BlockParam, typ.Ret}
		for _, tp := range typ.TypeParams {
			parts = append(parts, tp.Constraint, tp.Default)
		}
		for _, ov := range typ.Overloads {
			parts = append(parts, ov)
		}
		return parts
	}
	return nil
}
