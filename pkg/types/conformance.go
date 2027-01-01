package types

import "slices"

// anyTypePart reports whether f is true for a direct component of t. The
// components of a struct are its type arguments.
func anyTypePart(t Type, f func(Type) bool) bool {
	switch typ := t.(type) {
	case *TupleType:
		for _, el := range typ.Elems {
			if f(el) {
				return true
			}
		}
	case *DictType:
		return f(typ.Key) || f(typ.Value)
	case *FuncType:
		for _, tp := range typ.TypeParams {
			if f(tp.Constraint) || f(tp.Default) {
				return true
			}
		}
		for _, ov := range typ.Overloads {
			if f(ov) {
				return true
			}
		}
		return f(typ.Arg) || f(typ.BlockParam) || f(typ.Ret)
	case *UnionType:
		for _, m := range typ.Members {
			if f(m) {
				return true
			}
		}
	case *StructType:
		for _, a := range typ.TypeArgs {
			if f(a) {
				return true
			}
		}
	case *InterfaceType:
		for _, a := range typ.TypeArgs {
			if f(a) {
				return true
			}
		}
		for _, m := range typ.Methods {
			if f(m) {
				return true
			}
		}
		for _, emb := range typ.Embedded {
			if f(emb) {
				return true
			}
		}
	}
	return false
}

// A recursive interface can require ever larger types, such as J[Self],
// J[J[Self]], ..., or the longer tuples that the built-in method Append
// returns, and such a check would not end. So a type met during a check may be
// at most maxTypeGrowth larger, in typeSize, than the largest type written in
// the declarations reachable from the first pair, or than that pair; otherwise
// the check fails. Both depend only on the first pair, so the answer does not
// depend on the order of the methods.
const maxTypeGrowth = 32

// A type can share its parts and be exponentially larger than its
// representation, so sizes are counted only up to a limit: maxFirstSize for
// the first pair and maxWrittenSize for written types.
const (
	maxFirstSize   = 1 << 10
	maxWrittenSize = 1 << 12
)

type conformancePair struct {
	src    any // see conformanceKey
	target *InterfaceType
}

// conformance holds the interface checks met while answering one
// assignability question. A pair met again while its own methods are being
// checked is assumed to hold, so interfaces that refer to themselves or to
// each other fail to conform only if some method really differs, or a type
// grows too large.
type conformance struct {
	results map[conformancePair]bool
	assumed []conformancePair // true results, in the order they were assumed
	src     Type              // the first pair
	target  *InterfaceType
	maxSize int  // size allowed for any type
	widened bool // whether maxSize covers the written types
}

func (c *conformance) check(src Type, target *InterfaceType) bool {
	var key any = src
	if c.results == nil {
		c.results = make(map[conformancePair]bool)
		c.src, c.target = src, target
		size := typeSize(src, maxFirstSize) + typeSize(target, maxFirstSize)
		c.maxSize = min(size, maxFirstSize) + maxTypeGrowth
		// Only the first pair can be too large to be keyed by content.
		if size <= maxFirstSize {
			key = conformanceKey(src)
		}
	} else {
		if !c.allows(src) || !c.allows(target) {
			return false
		}
		key = conformanceKey(src)
	}
	pair := conformancePair{key, target}
	if ok, seen := c.results[pair]; seen {
		return ok
	}

	mark := len(c.assumed)
	c.results[pair] = true
	c.assumed = append(c.assumed, pair)
	if hasInterfaceMethods(src, target, c) {
		return true
	}
	// Results found since then may rely on the failed assumption. A failure
	// never does: assuming more pairs cannot make a check fail.
	for _, p := range c.assumed[mark:] {
		delete(c.results, p)
	}
	c.assumed = c.assumed[:mark]
	c.results[pair] = false
	return false
}

// conformanceKey returns a comparable key for t. Declared types and their
// instances are shared, so they are compared by pointer. Other types can be
// rebuilt on every lookup, so they are compared by content.
func conformanceKey(t Type) any {
	var key any
	switch typ := t.(type) {
	case *TupleType:
		key = typ.IsVariadic
		for _, el := range typ.Elems {
			key = [2]any{key, conformanceKey(el)}
		}
	case *DictType:
		key = [3]any{"dict", conformanceKey(typ.Key), conformanceKey(typ.Value)}
	case *UnionType:
		key = "union"
		for _, m := range typ.Members {
			key = [2]any{key, conformanceKey(m)}
		}
	case *TypeParamType:
		key = [4]any{"param", typ.ParamID, typ.Name, typ.Constraint}
	default:
		key = t
	}
	return key
}

// allows reports whether t is not too large to be checked.
func (c *conformance) allows(t Type) bool {
	if typeSize(t, c.maxSize) <= c.maxSize {
		return true
	}
	if !c.widened {
		c.widened = true
		c.maxSize = max(c.maxSize, largestWritten(c.src, c.target)+maxTypeGrowth)
	}
	return typeSize(t, c.maxSize) <= c.maxSize
}

// largestWritten returns the size of the largest type that the declarations
// reachable from roots write.
func largestWritten(roots ...Type) int {
	largest := 0
	visited := make(map[Type]bool)
	var visit func(Type) bool
	visit = func(t Type) bool {
		if t == nil || visited[t] {
			return false
		}
		visited[t] = true
		largest = max(largest, typeSize(t, maxWrittenSize))
		var params []TypeParamDef
		switch typ := t.(type) {
		case *TypeParamType:
			visit(typ.Constraint)
		case *StructType:
			for _, f := range typ.Fields {
				visit(f)
			}
			for _, m := range typ.Methods {
				visit(m)
			}
			for _, emb := range typ.Embedded {
				visit(emb)
			}
			params = typ.TypeParams
		case *InterfaceType:
			params = typ.TypeParams
		}
		for _, tp := range params {
			visit(tp.Constraint)
			visit(tp.Default)
		}
		return anyTypePart(t, visit)
	}
	for _, t := range roots {
		visit(t)
	}
	return largest
}

// typeSize returns the number of types written in t: t itself, type arguments
// and the parts of tuple, dict, function and union types, but not the methods
// of an interface. It stops counting once the number exceeds limit.
func typeSize(t Type, limit int) int {
	size := 0
	var count func(Type) bool // reports whether to stop
	count = func(t Type) bool {
		if t == nil {
			return false
		}
		size++
		if size > limit {
			return true
		}
		if iface, ok := t.(*InterfaceType); ok {
			return slices.ContainsFunc(iface.TypeArgs, count)
		}
		return anyTypePart(t, count)
	}
	count(t)
	return size
}

// mentionsType reports whether target occurs in t or in the method types of
// an interface reachable from t.
func mentionsType(t Type, target Type) bool {
	visited := make(map[*InterfaceType]bool)
	var visit func(Type) bool
	visit = func(t Type) bool {
		if t == nil {
			return false
		}
		if t.Equals(target) {
			return true
		}
		if iface, ok := t.(*InterfaceType); ok {
			if visited[iface] {
				return false
			}
			visited[iface] = true
		}
		return anyTypePart(t, visit)
	}
	return visit(t)
}
