package eval

import (
	"fmt"
	"reflect"
)

// diagString renders v for the text of a runtime error. It gives the same text
// as v.String(), except that it never evaluates anything and calls neither Les
// code nor functions of the host program: an element that is not evaluated yet
// is shown as <thunk>, a struct whose Inspect is not that of a built-in handle
// as Name(...), and a value of a Go type defined by the host as <type>.
//
// A host program can make values that cannot be rendered, such as a nil pointer
// or a struct with no Def. They are shown as <nil> or <type>, so that the error
// keeps its text and position.
func diagString(v Value) (s string) {
	defer func() {
		if recover() == nil {
			return
		}
		if p := reflect.ValueOf(v); p.Kind() == reflect.Pointer && p.IsNil() {
			s = "<nil>"
		} else {
			s = fmt.Sprintf("<%T>", v)
		}
	}()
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
		if h := si.handleOf(fn, make(map[*StructInstance]bool)); h != nil {
			return h.text(), true
		}
	case *Closure:
	default:
		return "", false
	}
	return si.Def.Name + "(...)", true
}

// handleInspect is the Inspect method, written in Go, of a built-in handle.
// Diagnostics call text, never fn: a host program can also put functions in
// Fields, or replace the Fn of an existing one.
type handleInspect struct {
	fn   *BuiltinFunc
	text func() string
}

// handleOf returns the handle, si or a struct embedded in it, whose Inspect is
// fn, or nil if there is none.
func (si *StructInstance) handleOf(fn *BuiltinFunc, visited map[*StructInstance]bool) *handleInspect {
	if si == nil || visited[si] {
		return nil
	}
	visited[si] = true
	if si.handle != nil && si.handle.fn == fn {
		return si.handle
	}
	for _, emb := range si.Embedded {
		if h := emb.handleOf(fn, visited); h != nil {
			return h
		}
	}
	return nil
}

// diagLeaf is diagString for an evaluated value that is not a container.
func diagLeaf(v Value) string {
	switch val := v.(type) {
	case nil:
		return "<nil>"
	case IntValue, FloatValue, StringValue, BytesValue, BoolValue, NilValue, *RegexValue,
		*Closure, *BuiltinFunc, *ModuleValue, *StructDefValue, *InterfaceDefValue:
		return val.String()
	case *MatchValue:
		// Its String inspects the groups, which a host program can set.
		for _, g := range val.Groups {
			switch g.(type) {
			case StringValue, NilValue:
			default:
				return "<Match ...>"
			}
		}
		return val.String()
	default:
		return fmt.Sprintf("<%T>", v)
	}
}
