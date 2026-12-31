package eval

import "slices"

// diagString renders v for the text of a runtime error. It gives the same text
// as v.String(), except that it never evaluates anything: an element that is
// not evaluated yet is shown as <thunk>, and a struct whose Inspect is written
// in Les as Name(...).
func diagString(v Value) string {
	return stringElement(v, make(map[any]bool), 0, true)
}

// diagInspect is what diagString shows for a struct with an Inspect method. It
// reports false if the fields are to be listed instead.
func (si *StructInstance) diagInspect() (string, bool) {
	if si.Def.isSimpleError {
		// What its Inspect returns.
		return "Error: " + diagString(si.Fields["message"]), true
	}
	m, err := si.LookupMember("Inspect")
	if err != nil {
		return "", false
	}
	m, _ = PeekEvaluated(m)
	switch fn := m.(type) {
	case *BuiltinFunc:
		if si.hasHandleInspect(fn) {
			if res, err := fn.Fn(nil); err == nil {
				return diagString(res), true
			}
		}
	case *Closure:
	default:
		return "", false
	}
	return si.Def.Name + "(...)", true
}

// hasHandleInspect reports whether fn is the Inspect, written in Go, of si or
// of a struct embedded in it that is a built-in handle: one with such a method
// attached and no declared field named Inspect. Calling it evaluates nothing.
func (si *StructInstance) hasHandleInspect(fn *BuiltinFunc) bool {
	if own, ok := PeekEvaluated(si.Fields["Inspect"]); ok && own == Value(fn) && !slices.Contains(si.Def.FieldOrder, "Inspect") {
		return true
	}
	for _, emb := range si.Embedded {
		if emb != nil && emb.hasHandleInspect(fn) {
			return true
		}
	}
	return false
}
