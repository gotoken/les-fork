package eval

import (
	"fmt"
	"strconv"
	"strings"
)

// Reference implementations: baseKeyV before any fix, prevKeyV the first fix.

// refStructDefKey is writeStructDefKey as it was in both, with the type
// arguments written in order.
func refStructDefKey(sb *strings.Builder, def *StructDefValue, typeArgs []string) {
	defOrigin := def
	if defOrigin.Origin != nil {
		defOrigin = defOrigin.Origin
	}
	writeFramedDictField(sb, fmt.Sprintf("%p", defOrigin))
	sb.WriteString(strconv.Itoa(len(typeArgs)))
	sb.WriteByte(':')
	for _, ta := range typeArgs {
		writeFramedDictField(sb, ta)
	}
}

func baseKeyV(v Value, visited map[any]bool, depth int) DictKey {
	v = Force(v)
	if v == nil {
		return DictKey{Type: "Nil", Key: "nil"}
	}
	switch val := v.(type) {
	case IntValue:
		return DictKey{Type: "Int", Key: val.String()}
	case FloatValue:
		if val == 0 {
			return DictKey{Type: "Float", Key: "0"}
		}
		return DictKey{Type: "Float", Key: fmt.Sprintf("%g", float64(val))}
	case StringValue:
		return DictKey{Type: "String", Key: string(val)}
	case BytesValue:
		return DictKey{Type: "Bytes", Key: string(val)}
	case BoolValue:
		if val {
			return DictKey{Type: "Bool", Key: "true"}
		}
		return DictKey{Type: "Bool", Key: "false"}
	case NilValue:
		return DictKey{Type: "Nil", Key: "nil"}
	case *RegexValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}
		}
		return DictKey{Type: "Regex", Key: fmt.Sprintf("%d:%s:%s", len(val.Pattern), val.Pattern, val.Flags)}
	case *MatchValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}
		}
		var sb strings.Builder
		writeFramedDictField(&sb, val.Target)
		if val.Regex != nil {
			sb.WriteByte('1')
			writeFramedDictField(&sb, val.Regex.Pattern)
			writeFramedDictField(&sb, val.Regex.Flags)
		} else {
			sb.WriteByte('0')
		}
		sb.WriteByte(':')
		val.EnsureSpans()
		for _, sp := range val.Spans {
			sb.WriteString(fmt.Sprintf("[%d,%d]", sp[0], sp[1]))
		}
		return DictKey{Type: "Match", Key: sb.String()}
	case *TupleValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}
		}
		if visited[val] || depth > maxInspectDepth {
			return DictKey{Type: "Tuple", Key: "(...)"}
		}
		visited[val] = true
		defer delete(visited, val)

		var sb strings.Builder
		if val.IsVariadic {
			sb.WriteByte('1')
		} else {
			sb.WriteByte('0')
		}
		// Frame each type and payload by byte length, including nested tuple keys.
		for _, el := range val.Elements {
			elemKey := baseKeyV(el, visited, depth+1)
			writeFramedDictField(&sb, elemKey.Type)
			writeFramedDictField(&sb, elemKey.Key)
		}
		return DictKey{Type: "Tuple", Key: sb.String()}
	case *DictValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}
		}
		if visited[val] || depth > maxInspectDepth {
			return DictKey{Type: "Dict", Key: "{...}"}
		}
		visited[val] = true
		defer delete(visited, val)

		entries := val.SortedEntries()
		var sb strings.Builder
		sb.WriteString(strconv.Itoa(len(entries)))
		sb.WriteByte(':')
		for _, e := range entries {
			writeFramedDictField(&sb, e.key.Type)
			writeFramedDictField(&sb, e.key.Key)
			valKey := baseKeyV(e.val, visited, depth+1)
			writeFramedDictField(&sb, valKey.Type)
			writeFramedDictField(&sb, valKey.Key)
		}
		return DictKey{Type: "Dict", Key: sb.String()}
	case *StructInstance:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}
		}
		if visited[val] || depth > maxInspectDepth {
			return DictKey{Type: "Struct", Key: "(...)"}
		}
		visited[val] = true
		defer delete(visited, val)

		// Opaque handles (e.g. signal constants, term streams/states, rand, bufio) attach
		// instance-specific methods without declared fields and rely on pointer identity.
		if val.Def == nil || (len(val.Def.FieldOrder) == 0 && len(val.Def.EmbeddedNames) == 0 && len(val.Fields) > 0) {
			return DictKey{Type: "Struct", Key: fmt.Sprintf("ptr:%p", val)}
		}

		if len(val.TypeArgs) == 0 && len(val.Def.TypeParams) > 0 {
			inferStructInstanceTypeArgs(val)
		}

		var sb strings.Builder
		sb.WriteString("val:")
		refStructDefKey(&sb, val.Def, val.TypeArgs)
		sb.WriteString(strconv.Itoa(len(val.Def.FieldOrder)))
		sb.WriteByte(':')
		for _, fName := range val.Def.FieldOrder {
			writeFramedDictField(&sb, fName)
			if fVal, ok := val.Fields[fName]; ok && fVal != nil {
				sb.WriteByte('1')
				fKey := baseKeyV(fVal, visited, depth+1)
				writeFramedDictField(&sb, fKey.Type)
				writeFramedDictField(&sb, fKey.Key)
			} else {
				sb.WriteByte('0')
			}
		}
		return DictKey{Type: "Struct", Key: sb.String()}
	case *StructDefValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}
		}
		var sb strings.Builder
		refStructDefKey(&sb, val, val.TypeArgs)
		return DictKey{Type: fmt.Sprintf("%T", val), Key: sb.String()}
	case *Closure, *BuiltinFunc, *ModuleValue, *InterfaceDefValue:
		return DictKey{Type: fmt.Sprintf("%T", val), Key: fmt.Sprintf("%p", val)}
	default:
		return DictKey{Type: fmt.Sprintf("%T", val), Key: val.String()}
	}
}

func prevKeyV(v Value, visited map[any]bool, depth int) (DictKey, error) {
	v = Force(v)
	if v == nil {
		return DictKey{Type: "Nil", Key: "nil"}, nil
	}
	switch val := v.(type) {
	case IntValue:
		return DictKey{Type: "Int", Key: val.String()}, nil
	case FloatValue:
		if val == 0 {
			return DictKey{Type: "Float", Key: "0"}, nil
		}
		return DictKey{Type: "Float", Key: fmt.Sprintf("%g", float64(val))}, nil
	case StringValue:
		return DictKey{Type: "String", Key: string(val)}, nil
	case BytesValue:
		return DictKey{Type: "Bytes", Key: string(val)}, nil
	case BoolValue:
		if val {
			return DictKey{Type: "Bool", Key: "true"}, nil
		}
		return DictKey{Type: "Bool", Key: "false"}, nil
	case NilValue:
		return DictKey{Type: "Nil", Key: "nil"}, nil
	case *RegexValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}, nil
		}
		return DictKey{Type: "Regex", Key: fmt.Sprintf("%d:%s:%s", len(val.Pattern), val.Pattern, val.Flags)}, nil
	case *MatchValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}, nil
		}
		var sb strings.Builder
		writeFramedDictField(&sb, val.Target)
		if val.Regex != nil {
			sb.WriteByte('1')
			writeFramedDictField(&sb, val.Regex.Pattern)
			writeFramedDictField(&sb, val.Regex.Flags)
		} else {
			sb.WriteByte('0')
		}
		sb.WriteByte(':')
		val.EnsureSpans()
		for _, sp := range val.Spans {
			sb.WriteString(fmt.Sprintf("[%d,%d]", sp[0], sp[1]))
		}
		return DictKey{Type: "Match", Key: sb.String()}, nil
	case *TupleValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}, nil
		}
		if visited[val] {
			return DictKey{Type: "Tuple", Key: "(...)"}, nil
		}
		if depth >= maxDictKeyDepth {
			return DictKey{}, ErrDictKeyTooDeep
		}
		visited[val] = true
		defer delete(visited, val)

		var sb strings.Builder
		if val.IsVariadic {
			sb.WriteByte('1')
		} else {
			sb.WriteByte('0')
		}
		// Frame each type and payload by byte length, including nested tuple keys.
		for _, el := range val.Elements {
			elemKey, err := prevKeyV(el, visited, depth+1)
			if err != nil {
				return DictKey{}, err
			}
			writeFramedDictField(&sb, elemKey.Type)
			writeFramedDictField(&sb, elemKey.Key)
		}
		return DictKey{Type: "Tuple", Key: sb.String()}, nil
	case *DictValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}, nil
		}
		if visited[val] {
			return DictKey{Type: "Dict", Key: "{...}"}, nil
		}
		if depth >= maxDictKeyDepth {
			return DictKey{}, ErrDictKeyTooDeep
		}
		visited[val] = true
		defer delete(visited, val)

		entries := val.SortedEntries()
		var sb strings.Builder
		sb.WriteString(strconv.Itoa(len(entries)))
		sb.WriteByte(':')
		for _, e := range entries {
			// Dict keys were built when inserted; copying them restarts their depth count.
			writeFramedDictField(&sb, e.key.Type)
			writeFramedDictField(&sb, e.key.Key)
			valKey, err := prevKeyV(e.val, visited, depth+1)
			if err != nil {
				return DictKey{}, err
			}
			writeFramedDictField(&sb, valKey.Type)
			writeFramedDictField(&sb, valKey.Key)
		}
		return DictKey{Type: "Dict", Key: sb.String()}, nil
	case *StructInstance:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}, nil
		}
		if visited[val] {
			return DictKey{Type: "Struct", Key: "(...)"}, nil
		}
		if depth >= maxDictKeyDepth {
			return DictKey{}, ErrDictKeyTooDeep
		}
		visited[val] = true
		defer delete(visited, val)

		// Opaque handles (e.g. signal constants, term streams/states, rand, bufio) attach
		// instance-specific methods without declared fields and rely on pointer identity.
		if val.Def == nil || (len(val.Def.FieldOrder) == 0 && len(val.Def.EmbeddedNames) == 0 && len(val.Fields) > 0) {
			return DictKey{Type: "Struct", Key: fmt.Sprintf("ptr:%p", val)}, nil
		}

		if len(val.TypeArgs) == 0 && len(val.Def.TypeParams) > 0 {
			inferStructInstanceTypeArgs(val)
		}

		var sb strings.Builder
		sb.WriteString("val:")
		refStructDefKey(&sb, val.Def, val.TypeArgs)
		sb.WriteString(strconv.Itoa(len(val.Def.FieldOrder)))
		sb.WriteByte(':')
		for _, fName := range val.Def.FieldOrder {
			writeFramedDictField(&sb, fName)
			if fVal, ok := val.Fields[fName]; ok && fVal != nil {
				sb.WriteByte('1')
				fKey, err := prevKeyV(fVal, visited, depth+1)
				if err != nil {
					return DictKey{}, err
				}
				writeFramedDictField(&sb, fKey.Type)
				writeFramedDictField(&sb, fKey.Key)
			} else {
				sb.WriteByte('0')
			}
		}
		return DictKey{Type: "Struct", Key: sb.String()}, nil
	case *StructDefValue:
		if val == nil {
			return DictKey{Type: "Nil", Key: "nil"}, nil
		}
		var sb strings.Builder
		refStructDefKey(&sb, val, val.TypeArgs)
		return DictKey{Type: fmt.Sprintf("%T", val), Key: sb.String()}, nil
	case *Closure, *BuiltinFunc, *ModuleValue, *InterfaceDefValue:
		return DictKey{Type: fmt.Sprintf("%T", val), Key: fmt.Sprintf("%p", val)}, nil
	default:
		return DictKey{Type: fmt.Sprintf("%T", val), Key: val.String()}, nil
	}
}

func baseKey(v Value) (DictKey, error) { return baseKeyV(v, make(map[any]bool), 0), nil }
func prevKey(v Value) (DictKey, error) { return prevKeyV(v, make(map[any]bool), 0) }
