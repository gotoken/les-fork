package eval

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"les/pkg/ast"
	"les/pkg/types"
)

const maxCallDepth = 4096

func newSimpleError(env *Environment, msg string) Value {
	var errDef *StructDefValue
	if env != nil && env.ctrl != nil && env.ctrl.errorDef != nil {
		errDef = env.ctrl.errorDef
	} else {
		errorMethodFuncType := &types.FuncType{
			Arg: &types.TupleType{Elems: []types.Type{}},
			Ret: types.TypeString,
		}
		errDef = &StructDefValue{
			Name:          "SimpleError",
			FieldOrder:    []string{"message"},
			FieldDefaults: make(map[string]ast.Expr),
			EmbeddedNames: []string{},
			Methods: map[string]*ast.FuncDef{
				"Message": {Name: "Message", Body: []ast.Stmt{&ast.ReturnStmt{Value: &ast.Identifier{Name: "message"}}}},
				"Inspect": {Name: "Inspect", Body: []ast.Stmt{&ast.ReturnStmt{Value: &ast.BinaryExpr{Op: "+", Left: &ast.StringLit{Value: "Error: "}, Right: &ast.Identifier{Name: "message"}}}}},
				"Error":   {Name: "Error", Body: []ast.Stmt{&ast.ReturnStmt{Value: &ast.Identifier{Name: "message"}}}},
			},
			Env: NewEnvironment(nil),
			StructType: &types.StructType{
				Name:       "SimpleError",
				Fields:     map[string]types.Type{"message": types.TypeString},
				FieldOrder: []string{"message"},
				Methods: map[string]*types.FuncType{
					"Message": errorMethodFuncType,
					"Inspect": errorMethodFuncType,
					"Error":   errorMethodFuncType,
				},
			},
		}
	}
	return &StructInstance{
		Def:      errDef,
		Fields:   map[string]Value{"message": StringValue(msg)},
		Embedded: make(map[string]*StructInstance),
	}
}

func indexStringRune(s string, idxVal Value) (StringValue, error) {
	i, ok := idxVal.(IntValue)
	if !ok {
		return "", fmt.Errorf("string index must be Int, got %v", idxVal)
	}
	idx, ok := i.ToInt()
	if !ok {
		return "", fmt.Errorf("string index out of bounds: %s (len %d)", i.String(), utf8.RuneCountInString(s))
	}
	if idx < 0 {
		total := utf8.RuneCountInString(s)
		target := total + idx
		if target < 0 || target >= total {
			return "", fmt.Errorf("string index out of bounds: %s (len %d)", i.String(), total)
		}
		idx = target
	}
	pos := 0
	count := 0
	for pos < len(s) {
		r, size := utf8.DecodeRuneInString(s[pos:])
		if count == idx {
			return StringValue(string(r)), nil
		}
		pos += size
		count++
	}
	return "", fmt.Errorf("string index out of bounds: %s (len %d)", i.String(), count)
}

func clampSliceBounds(n int, args []Value, methodName string) (int, int, error) {
	if len(args) < 1 || len(args) > 2 {
		return 0, 0, fmt.Errorf("%s takes 1 or 2 arguments, got %d", methodName, len(args))
	}
	startVal := Force(args[0])
	sInt, ok := startVal.(IntValue)
	if !ok {
		return 0, 0, fmt.Errorf("%s start index must be an integer, got %s", methodName, typeNameOf(startVal))
	}
	sIdx, ok := sInt.ToInt()
	if !ok {
		if sInt.Cmp(NewIntValue(0)) < 0 {
			sIdx = 0
		} else {
			sIdx = n
		}
	} else {
		if sIdx < 0 {
			sIdx = n + sIdx
		}
		if sIdx < 0 {
			sIdx = 0
		}
		if sIdx > n {
			sIdx = n
		}
	}

	eIdx := n
	if len(args) == 2 {
		endVal := Force(args[1])
		eInt, ok := endVal.(IntValue)
		if !ok {
			return 0, 0, fmt.Errorf("%s end index must be an integer, got %s", methodName, typeNameOf(endVal))
		}
		eIdx64, ok := eInt.ToInt()
		if !ok {
			if eInt.Cmp(NewIntValue(0)) < 0 {
				eIdx64 = 0
			} else {
				eIdx64 = n
			}
		} else {
			if eIdx64 < 0 {
				eIdx64 = n + eIdx64
			}
			if eIdx64 < 0 {
				eIdx64 = 0
			}
			if eIdx64 > n {
				eIdx64 = n
			}
		}
		eIdx = eIdx64
	}
	if eIdx < sIdx {
		eIdx = sIdx
	}
	return sIdx, eIdx, nil
}

func sliceStringRunes(s string, args []Value) (StringValue, error) {
	runeLen := utf8.RuneCountInString(s)
	sIdx, eIdx, err := clampSliceBounds(runeLen, args, "Slice")
	if err != nil {
		return "", err
	}
	if sIdx == eIdx {
		return "", nil
	}
	startByte, endByte := len(s), len(s)
	pos := 0
	count := 0
	for pos < len(s) {
		if count == sIdx {
			startByte = pos
		}
		if count == eIdx {
			endByte = pos
			break
		}
		_, size := utf8.DecodeRuneInString(s[pos:])
		pos += size
		count++
	}
	if count == eIdx {
		endByte = pos
	}
	return StringValue(s[startByte:endByte]), nil
}

func parseStrictInt(s string, radix int) (IntValue, error) {
	if radix != 0 && radix != 2 && radix != 8 && radix != 10 && radix != 16 {
		return IntValue{}, fmt.Errorf("unsupported radix %d (supported: 0, 2, 8, 10, 16)", radix)
	}
	if len(s) == 0 {
		return IntValue{}, fmt.Errorf("invalid integer: empty string")
	}
	sign := ""
	rest := s
	if rest[0] == '+' || rest[0] == '-' {
		sign = rest[:1]
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return IntValue{}, fmt.Errorf("invalid integer: %q", s)
	}
	resolvedRadix := radix
	if radix == 0 {
		if len(rest) >= 2 && rest[0] == '0' {
			switch rest[1] {
			case 'b', 'B':
				resolvedRadix = 2
				rest = rest[2:]
			case 'o', 'O':
				resolvedRadix = 8
				rest = rest[2:]
			case 'x', 'X':
				resolvedRadix = 16
				rest = rest[2:]
			default:
				resolvedRadix = 10
			}
		} else {
			resolvedRadix = 10
		}
	}
	if len(rest) == 0 {
		return IntValue{}, fmt.Errorf("invalid integer: %q", s)
	}
	for i := 0; i < len(rest); i++ {
		if !isValidDigitForRadix(rest[i], resolvedRadix) {
			return IntValue{}, fmt.Errorf("invalid integer %q for radix %d", s, resolvedRadix)
		}
	}
	full := sign + rest
	v, err := strconv.ParseInt(full, resolvedRadix, 64)
	if err == nil {
		return NewIntValue(v), nil
	}
	if errors.Is(err, strconv.ErrRange) {
		if z, ok := new(big.Int).SetString(full, resolvedRadix); ok {
			return NewIntValueFromBig(z), nil
		}
	}
	return IntValue{}, fmt.Errorf("invalid integer %q: %v", s, err)
}

func decodeUTF16Bytes(data []byte, bigEndian bool) (StringValue, error) {
	if len(data)%2 != 0 {
		return "", fmt.Errorf("invalid UTF-16 byte length %d (must be even)", len(data))
	}
	var order binary.ByteOrder = binary.LittleEndian
	if bigEndian {
		order = binary.BigEndian
	}
	var sb strings.Builder
	sb.Grow(len(data))
	for i := 0; i < len(data); i += 2 {
		u := order.Uint16(data[i : i+2])
		if u >= 0xD800 && u <= 0xDBFF {
			if i+2 >= len(data) {
				return "", fmt.Errorf("unpaired high surrogate 0x%04X at byte offset %d", u, i)
			}
			lo := order.Uint16(data[i+2 : i+4])
			if lo < 0xDC00 || lo > 0xDFFF {
				return "", fmt.Errorf("invalid low surrogate 0x%04X following 0x%04X at byte offset %d", lo, u, i)
			}
			sb.WriteRune(utf16.DecodeRune(rune(u), rune(lo)))
			i += 2
		} else if u >= 0xDC00 && u <= 0xDFFF {
			return "", fmt.Errorf("unexpected low surrogate 0x%04X at byte offset %d", u, i)
		} else {
			sb.WriteRune(rune(u))
		}
	}
	return StringValue(sb.String()), nil
}

func decodeUTF32Bytes(data []byte, bigEndian bool) (StringValue, error) {
	if len(data)%4 != 0 {
		return "", fmt.Errorf("invalid UTF-32 byte length %d (must be multiple of 4)", len(data))
	}
	var order binary.ByteOrder = binary.LittleEndian
	if bigEndian {
		order = binary.BigEndian
	}
	var sb strings.Builder
	sb.Grow(len(data) / 2)
	for i := 0; i < len(data); i += 4 {
		cp := order.Uint32(data[i : i+4])
		if cp > 0x10FFFF || !utf8.ValidRune(rune(cp)) {
			return "", fmt.Errorf("invalid Unicode scalar value 0x%X at byte offset %d", cp, i)
		}
		sb.WriteRune(rune(cp))
	}
	return StringValue(sb.String()), nil
}

func invokeCallable(env *Environment, fnVal Value, callArgs []Value) (Value, error) {
	forced := Force(fnVal)
	switch fn := forced.(type) {
	case *Closure:
		if env != nil {
			return env.invokeClosure(fn, callArgs)
		}
		return fn.Env.invokeClosure(fn, callArgs)
	case *BuiltinFunc:
		return fn.Fn(callArgs)
	default:
		return nil, fmt.Errorf("expected callable function, got %s", typeNameOf(forced))
	}
}

func resolveStartOffset(n int, args []Value, methodName string) (int, error) {
	start := 0
	if len(args) == 2 {
		sVal := Force(args[1])
		sInt, ok := sVal.(IntValue)
		if !ok {
			return 0, fmt.Errorf("%s start index must be Int, got %s", methodName, typeNameOf(sVal))
		}
		idx, ok := sInt.ToInt()
		if !ok {
			if sInt.Cmp(NewIntValue(0)) < 0 {
				return 0, nil
			}
			return n + 1, nil
		}
		if idx < 0 {
			idx = n + idx
		}
		if idx < 0 {
			idx = 0
		}
		start = idx
	}
	return start, nil
}

func expectStringArg(args []Value, idx int, methodName string) (string, error) {
	v := Force(args[idx])
	sv, ok := v.(StringValue)
	if !ok {
		return "", fmt.Errorf("%s argument %d must be String, got %s", methodName, idx+1, typeNameOf(v))
	}
	return string(sv), nil
}

func expectBytesArg(args []Value, idx int, methodName string) ([]byte, error) {
	v := Force(args[idx])
	bv, ok := v.(BytesValue)
	if !ok {
		return nil, fmt.Errorf("%s argument %d must be Bytes, got %s", methodName, idx+1, typeNameOf(v))
	}
	return []byte(bv), nil
}

func expectIntArg(args []Value, idx int, methodName string) (int, error) {
	v := Force(args[idx])
	iv, ok := v.(IntValue)
	if !ok {
		return 0, fmt.Errorf("%s argument %d must be Int, got %s", methodName, idx+1, typeNameOf(v))
	}
	n, ok := iv.ToInt()
	if !ok {
		return 0, fmt.Errorf("%s argument %d integer out of range: %s", methodName, idx+1, iv.String())
	}
	return n, nil
}

func lookupStringMethod(sv StringValue, member string, env *Environment) (Value, bool) {
	s := string(sv)
	wrap := func(fn func([]Value) (Value, error)) Value {
		bf := &BuiltinFunc{Name: member, Fn: fn}
		if sig, ok := types.LookupBuiltinTypeMethod(types.TypeString, member); ok {
			bf.FuncType = sig
		}
		return bf
	}
	switch member {
	case "ByteLen":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("ByteLen takes 0 arguments, got %d", len(args))
			}
			return NewIntValue(int64(len(s))), nil
		}), true
	case "ByteAt":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("ByteAt takes 1 argument, got %d", len(args))
			}
			iv, ok := Force(args[0]).(IntValue)
			if !ok {
				return nil, fmt.Errorf("ByteAt index must be Int, got %s", typeNameOf(Force(args[0])))
			}
			idx, ok := iv.ToInt()
			if !ok {
				return nil, fmt.Errorf("string byte index out of bounds: %s (byte len %d)", iv.String(), len(s))
			}
			if idx < 0 {
				idx = len(s) + idx
			}
			if idx < 0 || idx >= len(s) {
				return nil, fmt.Errorf("string byte index out of bounds: %s (byte len %d)", iv.String(), len(s))
			}
			return NewIntValue(int64(s[idx])), nil
		}), true
	case "ByteSlice":
		return wrap(func(args []Value) (Value, error) {
			sIdx, eIdx, err := clampSliceBounds(len(s), args, "ByteSlice")
			if err != nil {
				return nil, err
			}
			if sIdx < len(s) && !utf8.RuneStart(s[sIdx]) {
				return newSimpleError(env, fmt.Sprintf("ByteSlice start offset %d is not on a UTF-8 boundary", sIdx)), nil
			}
			if eIdx < len(s) && !utf8.RuneStart(s[eIdx]) {
				return newSimpleError(env, fmt.Sprintf("ByteSlice end offset %d is not on a UTF-8 boundary", eIdx)), nil
			}
			sub := s[sIdx:eIdx]
			if !utf8.ValidString(sub) {
				return newSimpleError(env, "ByteSlice produced invalid UTF-8 sequence"), nil
			}
			return StringValue(sub), nil
		}), true
	case "ByteIndex":
		return wrap(func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("ByteIndex takes 1 or 2 arguments, got %d", len(args))
			}
			sub, err := expectStringArg(args, 0, "ByteIndex")
			if err != nil {
				return nil, err
			}
			start, err := resolveStartOffset(len(s), args, "ByteIndex")
			if err != nil {
				return nil, err
			}
			if start > len(s) {
				return NewIntValue(-1), nil
			}
			idx := strings.Index(s[start:], sub)
			if idx < 0 {
				return NewIntValue(-1), nil
			}
			return NewIntValue(int64(start + idx)), nil
		}), true
	case "RuneAt":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("RuneAt takes 1 argument, got %d", len(args))
			}
			iv, ok := Force(args[0]).(IntValue)
			if !ok {
				return nil, fmt.Errorf("RuneAt byte offset must be Int, got %s", typeNameOf(Force(args[0])))
			}
			off, ok := iv.ToInt()
			if !ok || off < 0 || off >= len(s) {
				return newSimpleError(env, fmt.Sprintf("RuneAt byte offset out of bounds: %s (byte len %d)", iv.String(), len(s))), nil
			}
			if !utf8.RuneStart(s[off]) {
				return newSimpleError(env, fmt.Sprintf("RuneAt byte offset %d is not on a UTF-8 boundary", off)), nil
			}
			r, size := utf8.DecodeRuneInString(s[off:])
			if r == utf8.RuneError && size <= 1 && !utf8.ValidString(s[off:off+size]) {
				return newSimpleError(env, fmt.Sprintf("RuneAt encountered invalid UTF-8 at byte offset %d", off)), nil
			}
			return &TupleValue{Elements: []Value{StringValue(string(r)), NewIntValue(int64(size))}}, nil
		}), true
	case "Slice":
		return wrap(func(args []Value) (Value, error) {
			return sliceStringRunes(s, args)
		}), true
	case "HasPrefix":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("HasPrefix takes 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "HasPrefix")
			if err != nil {
				return nil, err
			}
			return BoolValue(strings.HasPrefix(s, p)), nil
		}), true
	case "HasSuffix":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("HasSuffix takes 1 argument, got %d", len(args))
			}
			sfx, err := expectStringArg(args, 0, "HasSuffix")
			if err != nil {
				return nil, err
			}
			return BoolValue(strings.HasSuffix(s, sfx)), nil
		}), true
	case "Contains":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Contains takes 1 argument, got %d", len(args))
			}
			sub, err := expectStringArg(args, 0, "Contains")
			if err != nil {
				return nil, err
			}
			return BoolValue(strings.Contains(s, sub)), nil
		}), true
	case "Index":
		return wrap(func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("Index takes 1 or 2 arguments, got %d", len(args))
			}
			sub, err := expectStringArg(args, 0, "Index")
			if err != nil {
				return nil, err
			}
			runeLen := utf8.RuneCountInString(s)
			startRune, err := resolveStartOffset(runeLen, args, "Index")
			if err != nil {
				return nil, err
			}
			if startRune > runeLen {
				return NewIntValue(-1), nil
			}
			byteStart := 0
			for count := 0; count < startRune && byteStart < len(s); count++ {
				_, size := utf8.DecodeRuneInString(s[byteStart:])
				byteStart += size
			}
			idx := strings.Index(s[byteStart:], sub)
			if idx < 0 {
				return NewIntValue(-1), nil
			}
			return NewIntValue(int64(startRune + utf8.RuneCountInString(s[byteStart:byteStart+idx]))), nil
		}), true
	case "LastIndex":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("LastIndex takes 1 argument, got %d", len(args))
			}
			sub, err := expectStringArg(args, 0, "LastIndex")
			if err != nil {
				return nil, err
			}
			idx := strings.LastIndex(s, sub)
			if idx < 0 {
				return NewIntValue(-1), nil
			}
			return NewIntValue(int64(utf8.RuneCountInString(s[:idx]))), nil
		}), true
	case "Trim", "TrimLeft", "TrimRight":
		return wrap(func(args []Value) (Value, error) {
			if len(args) > 1 {
				return nil, fmt.Errorf("%s takes at most 1 argument, got %d", member, len(args))
			}
			if len(args) == 0 {
				switch member {
				case "Trim":
					return StringValue(strings.TrimSpace(s)), nil
				case "TrimLeft":
					return StringValue(strings.TrimLeftFunc(s, unicode.IsSpace)), nil
				default:
					return StringValue(strings.TrimRightFunc(s, unicode.IsSpace)), nil
				}
			}
			cutset, err := expectStringArg(args, 0, member)
			if err != nil {
				return nil, err
			}
			switch member {
			case "Trim":
				return StringValue(strings.Trim(s, cutset)), nil
			case "TrimLeft":
				return StringValue(strings.TrimLeft(s, cutset)), nil
			default:
				return StringValue(strings.TrimRight(s, cutset)), nil
			}
		}), true
	case "TrimSpace":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("TrimSpace takes 0 arguments, got %d", len(args))
			}
			return StringValue(strings.TrimSpace(s)), nil
		}), true
	case "TrimPrefix":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("TrimPrefix takes 1 argument, got %d", len(args))
			}
			p, err := expectStringArg(args, 0, "TrimPrefix")
			if err != nil {
				return nil, err
			}
			return StringValue(strings.TrimPrefix(s, p)), nil
		}), true
	case "TrimSuffix":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("TrimSuffix takes 1 argument, got %d", len(args))
			}
			sfx, err := expectStringArg(args, 0, "TrimSuffix")
			if err != nil {
				return nil, err
			}
			return StringValue(strings.TrimSuffix(s, sfx)), nil
		}), true
	case "Split":
		return wrap(func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("Split takes 1 or 2 arguments, got %d", len(args))
			}
			sep, err := expectStringArg(args, 0, "Split")
			if err != nil {
				return nil, err
			}
			count := -1
			if len(args) == 2 {
				c, err := expectIntArg(args, 1, "Split")
				if err != nil {
					return nil, err
				}
				count = c
			}
			parts := strings.SplitN(s, sep, count)
			elems := make([]Value, len(parts))
			for i, p := range parts {
				elems[i] = StringValue(p)
			}
			return &TupleValue{Elements: elems}, nil
		}), true
	case "Replace":
		return wrap(func(args []Value) (Value, error) {
			if len(args) < 2 || len(args) > 3 {
				return nil, fmt.Errorf("Replace takes 2 or 3 arguments, got %d", len(args))
			}
			oldStr, err := expectStringArg(args, 0, "Replace")
			if err != nil {
				return nil, err
			}
			newStr, err := expectStringArg(args, 1, "Replace")
			if err != nil {
				return nil, err
			}
			count := 1
			if len(args) == 3 {
				c, err := expectIntArg(args, 2, "Replace")
				if err != nil {
					return nil, err
				}
				count = c
			}
			return StringValue(strings.Replace(s, oldStr, newStr, count)), nil
		}), true
	case "ReplaceAll":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("ReplaceAll takes 2 arguments, got %d", len(args))
			}
			oldStr, err := expectStringArg(args, 0, "ReplaceAll")
			if err != nil {
				return nil, err
			}
			newStr, err := expectStringArg(args, 1, "ReplaceAll")
			if err != nil {
				return nil, err
			}
			return StringValue(strings.ReplaceAll(s, oldStr, newStr)), nil
		}), true
	case "ToLower":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("ToLower takes 0 arguments, got %d", len(args))
			}
			return StringValue(strings.ToLower(s)), nil
		}), true
	case "ToUpper":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("ToUpper takes 0 arguments, got %d", len(args))
			}
			return StringValue(strings.ToUpper(s)), nil
		}), true
	case "Repeat":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Repeat takes 1 argument, got %d", len(args))
			}
			n, err := expectIntArg(args, 0, "Repeat")
			if err != nil {
				return nil, err
			}
			if n < 0 {
				return nil, fmt.Errorf("Repeat count must be non-negative, got %d", n)
			}
			if len(s) > 0 && n > math.MaxInt/len(s) {
				return nil, fmt.Errorf("Repeat output length overflow")
			}
			return StringValue(strings.Repeat(s, n)), nil
		}), true
	case "ParseInt":
		return wrap(func(args []Value) (Value, error) {
			if len(args) > 1 {
				return nil, fmt.Errorf("ParseInt takes at most 1 argument, got %d", len(args))
			}
			radix := 10
			if len(args) == 1 {
				rv := Force(args[0])
				iv, ok := rv.(IntValue)
				if !ok {
					return nil, fmt.Errorf("ParseInt argument 1 must be Int, got %s", typeNameOf(rv))
				}
				r, ok := iv.ToInt()
				if !ok {
					return newSimpleError(env, fmt.Sprintf("unsupported radix %s (supported: 0, 2, 8, 10, 16)", iv.String())), nil
				}
				radix = r
			}
			v, err := parseStrictInt(s, radix)
			if err != nil {
				return newSimpleError(env, err.Error()), nil
			}
			return v, nil
		}), true
	case "ParseFloat":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("ParseFloat takes 0 arguments, got %d", len(args))
			}
			if strings.ContainsRune(s, '_') || strings.ContainsRune(s, 'x') || strings.ContainsRune(s, 'X') {
				return newSimpleError(env, fmt.Sprintf("invalid float %q", s)), nil
			}
			f, err := strconv.ParseFloat(s, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				if err != nil {
					return newSimpleError(env, err.Error()), nil
				}
				return newSimpleError(env, fmt.Sprintf("invalid float %q", s)), nil
			}
			return FloatValue(f), nil
		}), true
	}
	return nil, false
}

func lookupBytesMethod(bv BytesValue, member string, env *Environment) (Value, bool) {
	data := []byte(bv)
	wrap := func(fn func([]Value) (Value, error)) Value {
		bf := &BuiltinFunc{Name: member, Fn: fn}
		if sig, ok := types.LookupBuiltinTypeMethod(types.TypeBytes, member); ok {
			bf.FuncType = sig
		}
		return bf
	}
	switch member {
	case "Slice":
		return wrap(func(args []Value) (Value, error) {
			sIdx, eIdx, err := clampSliceBounds(len(data), args, "Slice")
			if err != nil {
				return nil, err
			}
			return BytesValue(string(data[sIdx:eIdx])), nil
		}), true
	case "HasPrefix":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("HasPrefix takes 1 argument, got %d", len(args))
			}
			p, err := expectBytesArg(args, 0, "HasPrefix")
			if err != nil {
				return nil, err
			}
			return BoolValue(bytes.HasPrefix(data, p)), nil
		}), true
	case "HasSuffix":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("HasSuffix takes 1 argument, got %d", len(args))
			}
			sfx, err := expectBytesArg(args, 0, "HasSuffix")
			if err != nil {
				return nil, err
			}
			return BoolValue(bytes.HasSuffix(data, sfx)), nil
		}), true
	case "Index":
		return wrap(func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("Index takes 1 or 2 arguments, got %d", len(args))
			}
			sub, err := expectBytesArg(args, 0, "Index")
			if err != nil {
				return nil, err
			}
			start, err := resolveStartOffset(len(data), args, "Index")
			if err != nil {
				return nil, err
			}
			if start > len(data) {
				return NewIntValue(-1), nil
			}
			idx := bytes.Index(data[start:], sub)
			if idx < 0 {
				return NewIntValue(-1), nil
			}
			return NewIntValue(int64(start + idx)), nil
		}), true
	case "DecodeUTF8":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("DecodeUTF8 takes 0 arguments, got %d", len(args))
			}
			if !utf8.Valid(data) {
				return newSimpleError(env, "invalid UTF-8 byte sequence"), nil
			}
			return StringValue(string(data)), nil
		}), true
	case "DecodeUTF16":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("DecodeUTF16 takes 1 argument, got %d", len(args))
			}
			beVal := Force(args[0])
			be, ok := beVal.(BoolValue)
			if !ok {
				return nil, fmt.Errorf("DecodeUTF16 bigEndian argument must be Bool, got %s", typeNameOf(beVal))
			}
			str, err := decodeUTF16Bytes(data, bool(be))
			if err != nil {
				return newSimpleError(env, err.Error()), nil
			}
			return str, nil
		}), true
	case "DecodeUTF32":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("DecodeUTF32 takes 1 argument, got %d", len(args))
			}
			beVal := Force(args[0])
			be, ok := beVal.(BoolValue)
			if !ok {
				return nil, fmt.Errorf("DecodeUTF32 bigEndian argument must be Bool, got %s", typeNameOf(beVal))
			}
			str, err := decodeUTF32Bytes(data, bool(be))
			if err != nil {
				return newSimpleError(env, err.Error()), nil
			}
			return str, nil
		}), true
	}
	return nil, false
}

func lookupDictMethod(dv *DictValue, member string, receiverType types.Type) (Value, bool) {
	wrap := func(fn func([]Value) (Value, error)) Value {
		bf := &BuiltinFunc{Name: member, Fn: fn}
		if sig, ok := types.LookupBuiltinTypeMethod(receiverType, member); ok {
			bf.FuncType = sig
		}
		return bf
	}
	switch member {
	case "Has":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Has takes 1 argument, got %d", len(args))
			}
			dk := MakeDictKey(Force(args[0]))
			_, ok := dv.Entries[dk]
			return BoolValue(ok), nil
		}), true
	case "Get":
		return wrap(func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("Get takes 1 or 2 arguments, got %d", len(args))
			}
			dk := MakeDictKey(Force(args[0]))
			if v, ok := dv.Entries[dk]; ok {
				return Force(v), nil
			}
			if len(args) == 2 {
				return Force(args[1]), nil
			}
			return NilValue{}, nil
		}), true
	case "Set":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("Set takes 2 arguments, got %d", len(args))
			}
			kVal := Force(args[0])
			dk := MakeDictKey(kVal)
			out := dv.Clone()
			out.Entries[dk] = args[1]
			out.KeyValues[dk] = kVal
			return out, nil
		}), true
	case "Delete":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Delete takes 1 argument, got %d", len(args))
			}
			dk := MakeDictKey(Force(args[0]))
			out := dv.Clone()
			delete(out.Entries, dk)
			delete(out.KeyValues, dk)
			return out, nil
		}), true
	case "Merge":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Merge takes 1 argument, got %d", len(args))
			}
			otherVal := Force(args[0])
			otherDict, ok := otherVal.(*DictValue)
			if !ok {
				return nil, fmt.Errorf("Merge argument must be Dict, got %s", typeNameOf(otherVal))
			}
			out := dv.Clone()
			for dk, v := range otherDict.Entries {
				out.Entries[dk] = v
				if origK, ok := otherDict.KeyValues[dk]; ok {
					out.KeyValues[dk] = origK
				}
			}
			return out, nil
		}), true
	case "Keys":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Keys takes 0 arguments, got %d", len(args))
			}
			keys := sortedDictKeys(dv.Entries)
			elems := make([]Value, len(keys))
			for i, dk := range keys {
				if origK, ok := dv.KeyValues[dk]; ok && origK != nil {
					elems[i] = origK
				} else {
					elems[i] = StringValue(dk.Key)
				}
			}
			return &TupleValue{Elements: elems}, nil
		}), true
	case "Values":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Values takes 0 arguments, got %d", len(args))
			}
			keys := sortedDictKeys(dv.Entries)
			elems := make([]Value, len(keys))
			for i, dk := range keys {
				elems[i] = dv.Entries[dk]
			}
			return &TupleValue{Elements: elems}, nil
		}), true
	case "Entries":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Entries takes 0 arguments, got %d", len(args))
			}
			keys := sortedDictKeys(dv.Entries)
			elems := make([]Value, len(keys))
			for i, dk := range keys {
				var kVal Value
				if origK, ok := dv.KeyValues[dk]; ok && origK != nil {
					kVal = origK
				} else {
					kVal = StringValue(dk.Key)
				}
				elems[i] = &TupleValue{Elements: []Value{kVal, dv.Entries[dk]}}
			}
			return &TupleValue{Elements: elems}, nil
		}), true
	}
	return nil, false
}

func lookupTupleMethod(tt *TupleValue, member string, receiverType types.Type, env *Environment) (Value, bool) {
	wrap := func(fn func([]Value) (Value, error)) Value {
		bf := &BuiltinFunc{Name: member, Fn: fn}
		if sig, ok := types.LookupBuiltinTypeMethod(receiverType, member); ok {
			bf.FuncType = sig
		}
		return bf
	}
	switch member {
	case "Join":
		return wrap(func(args []Value) (Value, error) {
			if len(args) > 1 {
				return nil, fmt.Errorf("Join takes at most 1 argument, got %d", len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call Join on infinite tuple")
			}
			sep := ""
			if len(args) == 1 {
				s, err := expectStringArg(args, 0, "Join")
				if err != nil {
					return nil, err
				}
				sep = s
			}
			var sb strings.Builder
			for i, el := range tt.Elements {
				if i > 0 && sep != "" {
					sb.WriteString(sep)
				}
				forced := Force(el)
				if !checkValueMatchesType(forced, "Show", env) {
					return nil, fmt.Errorf("Join element %d of type %s does not implement Show", i, typeNameOf(forced))
				}
				sb.WriteString(forced.String())
			}
			return StringValue(sb.String()), nil
		}), true
	case "Contains":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Contains takes 1 argument, got %d", len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call Contains on infinite tuple")
			}
			target := Force(args[0])
			for _, el := range tt.Elements {
				eq, err := valuesEqualWithVisited(Force(el), target, make(map[eqPair]bool), 0)
				if err != nil {
					return nil, err
				}
				if eq {
					return BoolValue(true), nil
				}
			}
			return BoolValue(false), nil
		}), true
	case "IndexOf":
		return wrap(func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("IndexOf takes 1 or 2 arguments, got %d", len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call IndexOf on infinite tuple")
			}
			target := Force(args[0])
			start, err := resolveStartOffset(len(tt.Elements), args, "IndexOf")
			if err != nil {
				return nil, err
			}
			for i := start; i < len(tt.Elements); i++ {
				eq, err := valuesEqualWithVisited(Force(tt.Elements[i]), target, make(map[eqPair]bool), 0)
				if err != nil {
					return nil, err
				}
				if eq {
					return NewIntValue(int64(i)), nil
				}
			}
			return NewIntValue(-1), nil
		}), true
	case "Reverse":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 0 {
				return nil, fmt.Errorf("Reverse takes 0 arguments, got %d", len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call Reverse on infinite tuple")
			}
			rev := make([]Value, len(tt.Elements))
			for i, el := range tt.Elements {
				rev[len(tt.Elements)-1-i] = el
			}
			return &TupleValue{Elements: rev}, nil
		}), true
	case "Map":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Map takes 1 argument, got %d", len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call Map on infinite tuple")
			}
			fnVal := args[0]
			out := make([]Value, len(tt.Elements))
			for i, el := range tt.Elements {
				res, err := invokeCallable(env, fnVal, []Value{el})
				if err != nil {
					return nil, err
				}
				out[i] = res
			}
			return &TupleValue{Elements: out}, nil
		}), true
	case "Filter":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Filter takes 1 argument, got %d", len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call Filter on infinite tuple")
			}
			fnVal := args[0]
			var out []Value
			for _, el := range tt.Elements {
				res, err := invokeCallable(env, fnVal, []Value{el})
				if err != nil {
					return nil, err
				}
				b, ok := Force(res).(BoolValue)
				if !ok {
					return nil, fmt.Errorf("Filter predicate must return Bool, got %s", typeNameOf(Force(res)))
				}
				if bool(b) {
					out = append(out, el)
				}
			}
			return &TupleValue{Elements: out}, nil
		}), true
	case "Fold":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("Fold takes 2 arguments, got %d", len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call Fold on infinite tuple")
			}
			acc := args[0]
			fnVal := args[1]
			for _, el := range tt.Elements {
				res, err := invokeCallable(env, fnVal, []Value{acc, el})
				if err != nil {
					return nil, err
				}
				acc = res
			}
			return Force(acc), nil
		}), true
	case "Any", "All":
		return wrap(func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("%s takes 1 argument, got %d", member, len(args))
			}
			if tt.IsVariadic {
				return nil, fmt.Errorf("cannot call %s on infinite tuple", member)
			}
			fnVal := args[0]
			isAny := member == "Any"
			for _, el := range tt.Elements {
				res, err := invokeCallable(env, fnVal, []Value{el})
				if err != nil {
					return nil, err
				}
				b, ok := Force(res).(BoolValue)
				if !ok {
					return nil, fmt.Errorf("%s predicate must return Bool, got %s", member, typeNameOf(Force(res)))
				}
				if isAny && bool(b) {
					return BoolValue(true), nil
				}
				if !isAny && !bool(b) {
					return BoolValue(false), nil
				}
			}
			return BoolValue(!isAny), nil
		}), true
	}
	return nil, false
}

func matchSpanMethod(mv *MatchValue, methodName string, byteMode bool, kind string) Value {
	bf := &BuiltinFunc{
		Name: methodName,
		Fn: func(args []Value) (Value, error) {
			if len(args) > 1 {
				return nil, fmt.Errorf("%s takes at most 1 argument, got %d", methodName, len(args))
			}
			var spans [][2]int
			if byteMode {
				spans = mv.ByteSpans
			} else {
				mv.EnsureSpans()
				spans = mv.Spans
			}
			failVal := func() Value {
				if kind == "Span" {
					return &TupleValue{Elements: []Value{NewIntValue(-1), NewIntValue(-1)}}
				}
				return NewIntValue(-1)
			}
			idx := 0
			if len(args) == 1 {
				kVal := Force(args[0])
				if iv, ok := kVal.(IntValue); ok {
					i64, ok := iv.ToInt()
					if !ok {
						return failVal(), nil
					}
					idx = i64
				} else if sv, ok := kVal.(StringValue); ok {
					found := false
					firstMatchIdx := -1
					for i, name := range mv.Regex.Re.SubexpNames() {
						if name != "" && name == string(sv) {
							if firstMatchIdx == -1 {
								firstMatchIdx = i
							}
							if i < len(spans) && spans[i][0] != -1 {
								idx = i
								found = true
								break
							}
						}
					}
					if !found {
						if firstMatchIdx != -1 {
							idx = firstMatchIdx
						} else {
							return failVal(), nil
						}
					}
				} else {
					return nil, fmt.Errorf("%s argument must be Int or String, got %s", methodName, typeNameOf(kVal))
				}
			}
			if idx < 0 {
				idx = len(spans) + idx
			}
			if idx < 0 || idx >= len(spans) {
				return failVal(), nil
			}
			switch kind {
			case "Start":
				return NewIntValue(int64(spans[idx][0])), nil
			case "End":
				return NewIntValue(int64(spans[idx][1])), nil
			default:
				return &TupleValue{Elements: []Value{NewIntValue(int64(spans[idx][0])), NewIntValue(int64(spans[idx][1]))}}, nil
			}
		},
	}
	if sig, ok := types.LookupBuiltinTypeMethod(types.TypeMatch, methodName); ok {
		bf.FuncType = sig
	}
	return bf
}
