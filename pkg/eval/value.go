package eval

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"les/pkg/ast"
	"les/pkg/elab"
	"les/pkg/typerep"
	"les/pkg/types"
)

// Value represents evaluated runtime value in Les.
type Value interface {
	String() string
}

// IntValue represents an arbitrary-precision integer in Les.
// If the value fits in [math.MinInt64, math.MaxInt64], it is stored in small and big is nil.
// If the value overflows int64, big stores the *big.Int and small is 0.
type IntValue struct {
	small int64
	big   *big.Int
}

// NewIntValue creates an IntValue from an int64.
func NewIntValue(n int64) IntValue {
	return IntValue{small: n}
}

// NewIntValueFromBig creates an IntValue from a *big.Int, automatically demoting to int64 if it fits.
func NewIntValueFromBig(z *big.Int) IntValue {
	if z == nil {
		return IntValue{}
	}
	if z.IsInt64() {
		return IntValue{small: z.Int64()}
	}
	return IntValue{big: new(big.Int).Set(z)}
}

// IsBig reports whether the integer exceeds the int64 range.
func (v IntValue) IsBig() bool {
	return v.big != nil
}

// Int64 returns the int64 value if it fits, or (0, false) if it is a multi-precision integer.
func (v IntValue) Int64() (int64, bool) {
	if v.big != nil {
		return 0, false
	}
	return v.small, true
}

// ToInt returns the Go int value if it fits in int, or (0, false) otherwise.
func (v IntValue) ToInt() (int, bool) {
	if v.big != nil {
		return 0, false
	}
	const maxInt = int(^uint(0) >> 1)
	const minInt = -maxInt - 1
	if v.small < int64(minInt) || v.small > int64(maxInt) {
		return 0, false
	}
	return int(v.small), true
}

// ToBig returns a *big.Int representing the value.
func (v IntValue) ToBig() *big.Int {
	if v.big != nil {
		return new(big.Int).Set(v.big)
	}
	return big.NewInt(v.small)
}

func (v IntValue) String() string {
	if v.big != nil {
		return v.big.String()
	}
	return strconv.FormatInt(v.small, 10)
}

// Format formats the integer in the specified radix (2 to 36).
func (v IntValue) Format(radix int) (string, error) {
	if radix < 2 || radix > 36 {
		return "", fmt.Errorf("unsupported radix %d", radix)
	}
	if v.big != nil {
		return v.big.Text(radix), nil
	}
	return strconv.FormatInt(v.small, radix), nil
}

// ToFloat returns the float64 representation of the IntValue.
func (v IntValue) ToFloat() float64 {
	if v.big != nil {
		f, _ := new(big.Float).SetInt(v.big).Float64()
		return f
	}
	return float64(v.small)
}

// Abs returns the absolute value of the IntValue.
func (v IntValue) Abs() IntValue {
	if v.big == nil {
		if v.small == math.MinInt64 {
			return NewIntValueFromBig(new(big.Int).Abs(big.NewInt(math.MinInt64)))
		}
		if v.small < 0 {
			return NewIntValue(-v.small)
		}
		return v
	}
	if v.big.Sign() < 0 {
		return NewIntValueFromBig(new(big.Int).Abs(v.big))
	}
	return v
}

// Equal reports whether two IntValue instances have equal value.
func (v IntValue) Equal(other IntValue) bool {
	if v.big == nil && other.big == nil {
		return v.small == other.small
	}
	if (v.big == nil) != (other.big == nil) {
		return false
	}
	return v.big.Cmp(other.big) == 0
}

// Cmp compares v and other and returns:
// -1 if v <  other
//
//	0 if v == other
//
// +1 if v >  other
func (v IntValue) Cmp(other IntValue) int {
	if v.big == nil && other.big == nil {
		if v.small < other.small {
			return -1
		} else if v.small > other.small {
			return 1
		}
		return 0
	}
	return v.ToBig().Cmp(other.ToBig())
}

// Neg negates the integer value, promoting to big.Int if -math.MinInt64.
func (v IntValue) Neg() IntValue {
	if v.big == nil {
		if v.small == math.MinInt64 {
			return NewIntValueFromBig(new(big.Int).Neg(big.NewInt(math.MinInt64)))
		}
		return NewIntValue(-v.small)
	}
	return NewIntValueFromBig(new(big.Int).Neg(v.big))
}

// Add returns v + other.
func (v IntValue) Add(other IntValue) IntValue {
	if v.big == nil && other.big == nil {
		res := v.small + other.small
		if (res^v.small)&(res^other.small) >= 0 {
			return NewIntValue(res)
		}
	}
	return NewIntValueFromBig(new(big.Int).Add(v.ToBig(), other.ToBig()))
}

// Sub returns v - other.
func (v IntValue) Sub(other IntValue) IntValue {
	if v.big == nil && other.big == nil {
		res := v.small - other.small
		if (res^v.small)&^(res^other.small) >= 0 {
			return NewIntValue(res)
		}
	}
	return NewIntValueFromBig(new(big.Int).Sub(v.ToBig(), other.ToBig()))
}

// Mul returns v * other.
func (v IntValue) Mul(other IntValue) IntValue {
	if v.big == nil && other.big == nil {
		if v.small == 0 || other.small == 0 {
			return NewIntValue(0)
		}
		res := v.small * other.small
		if res/other.small == v.small && !(v.small == -1 && other.small == math.MinInt64) && !(other.small == -1 && v.small == math.MinInt64) {
			return NewIntValue(res)
		}
	}
	return NewIntValueFromBig(new(big.Int).Mul(v.ToBig(), other.ToBig()))
}

// Quo returns v / other (integer truncated division).
func (v IntValue) Quo(other IntValue) (IntValue, error) {
	if other.big == nil && other.small == 0 {
		return IntValue{}, fmt.Errorf("division by zero")
	}
	if v.big == nil && other.big == nil {
		if v.small == math.MinInt64 && other.small == -1 {
			return NewIntValueFromBig(new(big.Int).Quo(big.NewInt(math.MinInt64), big.NewInt(-1))), nil
		}
		return NewIntValue(v.small / other.small), nil
	}
	return NewIntValueFromBig(new(big.Int).Quo(v.ToBig(), other.ToBig())), nil
}

// Rem returns v % other (integer remainder).
func (v IntValue) Rem(other IntValue) (IntValue, error) {
	if other.big == nil && other.small == 0 {
		return IntValue{}, fmt.Errorf("division by zero")
	}
	if v.big == nil && other.big == nil {
		if v.small == math.MinInt64 && other.small == -1 {
			return NewIntValue(0), nil
		}
		return NewIntValue(v.small % other.small), nil
	}
	return NewIntValueFromBig(new(big.Int).Rem(v.ToBig(), other.ToBig())), nil
}

// Not returns ^v (bitwise NOT / two's complement complement).
func (v IntValue) Not() IntValue {
	if v.big == nil {
		return NewIntValue(^v.small)
	}
	return NewIntValueFromBig(new(big.Int).Not(v.big))
}

// And returns v & other.
func (v IntValue) And(other IntValue) IntValue {
	if v.big == nil && other.big == nil {
		return NewIntValue(v.small & other.small)
	}
	return NewIntValueFromBig(new(big.Int).And(v.ToBig(), other.ToBig()))
}

// Or returns v | other.
func (v IntValue) Or(other IntValue) IntValue {
	if v.big == nil && other.big == nil {
		return NewIntValue(v.small | other.small)
	}
	return NewIntValueFromBig(new(big.Int).Or(v.ToBig(), other.ToBig()))
}

// Xor returns v ^ other.
func (v IntValue) Xor(other IntValue) IntValue {
	if v.big == nil && other.big == nil {
		return NewIntValue(v.small ^ other.small)
	}
	return NewIntValueFromBig(new(big.Int).Xor(v.ToBig(), other.ToBig()))
}

// Lsh returns v << shift with Ruby semantics (negative shift acts as Rsh).
func (v IntValue) Lsh(shift IntValue) (IntValue, error) {
	if shift.Cmp(NewIntValue(0)) < 0 {
		return v.Rsh(shift.Neg())
	}
	if (v.big == nil && v.small == 0) || (shift.big == nil && shift.small == 0) {
		return v, nil
	}
	if shift.big != nil || shift.small > 1<<26 {
		return IntValue{}, fmt.Errorf("shift count too large: %s", shift.String())
	}
	vBitLen := int64(v.ToBig().BitLen())
	if vBitLen+shift.small > 1<<26 {
		return IntValue{}, fmt.Errorf("shift count too large: %s", shift.String())
	}
	z := new(big.Int).Lsh(v.ToBig(), uint(shift.small))
	return NewIntValueFromBig(z), nil
}

// Rsh returns v >> shift with Ruby semantics (negative shift acts as Lsh).
func (v IntValue) Rsh(shift IntValue) (IntValue, error) {
	if shift.Cmp(NewIntValue(0)) < 0 {
		return v.Lsh(shift.Neg())
	}
	if shift.big == nil && shift.small == 0 {
		return v, nil
	}
	if v.big == nil && v.small == 0 {
		return v, nil
	}
	vBitLen := int64(64)
	if v.big != nil {
		vBitLen = int64(v.big.BitLen())
	}
	if shift.big != nil || shift.small >= vBitLen {
		if v.Cmp(NewIntValue(0)) < 0 {
			return NewIntValue(-1), nil
		}
		return NewIntValue(0), nil
	}
	z := new(big.Int).Rsh(v.ToBig(), uint(shift.small))
	return NewIntValueFromBig(z), nil
}

type FloatValue float64

func (v FloatValue) String() string { return fmt.Sprintf("%g", v) }

func floatToRoundedIntValue(f float64, fnName string) (IntValue, error) {
	if math.IsNaN(f) {
		return IntValue{}, fmt.Errorf("cannot convert NaN to Int in %s()", fnName)
	}
	if math.IsInf(f, 0) {
		return IntValue{}, fmt.Errorf("cannot convert Inf to Int in %s()", fnName)
	}
	if f >= math.MinInt64 && f < math.MaxInt64 {
		return NewIntValue(int64(f)), nil
	}
	bf := new(big.Float).SetFloat64(f)
	bi, _ := bf.Int(nil)
	return NewIntValueFromBig(bi), nil
}

// ToInt converts FloatValue to IntValue truncating towards zero.
func (v FloatValue) ToInt() (IntValue, error) {
	f := float64(v)
	trunc := math.Trunc(f)
	return floatToRoundedIntValue(trunc, "Int")
}

// Floor converts FloatValue to IntValue rounded down towards -infinity.
func (v FloatValue) Floor() (IntValue, error) {
	f := float64(v)
	floor := math.Floor(f)
	return floatToRoundedIntValue(floor, "Floor")
}

// Ceil converts FloatValue to IntValue rounded up towards +infinity.
func (v FloatValue) Ceil() (IntValue, error) {
	f := float64(v)
	ceil := math.Ceil(f)
	return floatToRoundedIntValue(ceil, "Ceil")
}

// Round converts FloatValue to IntValue rounded half away from zero.
func (v FloatValue) Round() (IntValue, error) {
	f := float64(v)
	round := math.Round(f)
	return floatToRoundedIntValue(round, "Round")
}

// Abs returns the absolute value of FloatValue.
func (v FloatValue) Abs() FloatValue {
	return FloatValue(math.Abs(float64(v)))
}

// IsNaN returns true if FloatValue is IEEE 754 NaN.
func (v FloatValue) IsNaN() BoolValue {
	return BoolValue(math.IsNaN(float64(v)))
}

// IsInfinite returns true if FloatValue is positive or negative infinity.
func (v FloatValue) IsInfinite() BoolValue {
	return BoolValue(math.IsInf(float64(v), 0))
}

// IsFinite returns true if FloatValue is neither NaN nor infinity.
func (v FloatValue) IsFinite() BoolValue {
	f := float64(v)
	return BoolValue(!math.IsNaN(f) && !math.IsInf(f, 0))
}

type StringValue string

func (v StringValue) String() string { return string(v) }

type BytesValue string

func (v BytesValue) String() string { return hex.EncodeToString([]byte(v)) }

type BoolValue bool

func (v BoolValue) String() string {
	if v {
		return "true"
	}
	return "false"
}

type NilValue struct{}

func (v NilValue) String() string { return "nil" }

// maxInspectDepth defines maximum recursion depth for Inspect and String to prevent
// infinite recursion in infinite acyclic streams or generator structures.
const maxInspectDepth = 100

// InspectValue returns the LES inspect string representation of val,
// recursively inspecting elements of tuples and dicts, and detecting cycles.
func InspectValue(val Value) string {
	visited := make(map[any]bool)
	return inspectValueWithContext(val, visited, 0)
}

func inspectValueWithContext(v Value, visited map[any]bool, depth int) string {
	v = Force(v)
	if v == nil {
		return "nil"
	}

	switch val := v.(type) {
	case StringValue:
		return inspectString(string(val))

	case *TupleValue:
		if visited[val] || depth > maxInspectDepth {
			return "(...)"
		}
		visited[val] = true
		defer delete(visited, val)

		var sb strings.Builder
		sb.WriteString("(")
		for i, el := range val.Elements {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(inspectValueWithContext(el, visited, depth+1))
		}
		if val.IsVariadic {
			if len(val.Elements) > 0 {
				sb.WriteString(", ...")
			} else {
				sb.WriteString("...")
			}
		} else if len(val.Elements) == 1 {
			sb.WriteString(",")
		}
		sb.WriteString(")")
		return sb.String()

	case *DictValue:
		if visited[val] || depth > maxInspectDepth {
			return "{...}"
		}
		visited[val] = true
		defer delete(visited, val)

		entries := val.SortedEntries()

		var sb strings.Builder
		sb.WriteString("{")
		for i, e := range entries {
			if i > 0 {
				sb.WriteString(", ")
			}
			var kStr string
			if e.keyVal != nil {
				kStr = inspectValueWithContext(e.keyVal, visited, depth+1)
			} else {
				if e.key.Type == "String" {
					kStr = inspectString(e.key.Key)
				} else {
					kStr = e.key.Key
				}
			}
			vStr := inspectValueWithContext(e.val, visited, depth+1)
			sb.WriteString(fmt.Sprintf("%s: %s", kStr, vStr))
		}
		sb.WriteString("}")
		return sb.String()

	case *RegexValue:
		return val.String()

	case *MatchValue:
		return val.String()

	case *StructInstance:
		if visited[val] || depth > maxInspectDepth {
			return fmt.Sprintf("%s(...)", val.Def.Name)
		}
		visited[val] = true
		defer delete(visited, val)

		if m, err := val.LookupMember("Inspect"); err == nil {
			forced := Force(m)
			if fn, isClosure := forced.(*Closure); isClosure {
				if res, err := fn.Env.invokeClosure(fn, nil); err == nil {
					return Force(res).String()
				}
			} else if bf, isBF := forced.(*BuiltinFunc); isBF {
				if res, err := bf.Fn(nil); err == nil {
					return Force(res).String()
				}
			}
		}

		var sb strings.Builder
		sb.WriteString(val.Def.Name)
		sb.WriteString("(")
		for i, fName := range val.Def.FieldOrder {
			if i > 0 {
				sb.WriteString(", ")
			}
			fVal := val.Fields[fName]
			if fVal != nil {
				sb.WriteString(fmt.Sprintf("%s: %s", fName, inspectValueWithContext(fVal, visited, depth+1)))
			} else {
				sb.WriteString(fmt.Sprintf("%s: ()", fName))
			}
		}
		sb.WriteString(")")
		return sb.String()

	default:
		return val.String()
	}
}

// TupleValue holds lazy values (Thunks or direct values).
type TupleValue struct {
	Elements   []Value
	IsVariadic bool
}

func (t *TupleValue) Inspect() string {
	return InspectValue(t)
}

func (t *TupleValue) String() string {
	visited := make(map[any]bool)
	return t.stringWithVisited(visited, 0)
}

func (t *TupleValue) stringWithVisited(visited map[any]bool, depth int) string {
	if visited[t] || depth > maxInspectDepth {
		return "(...)"
	}
	visited[t] = true
	defer delete(visited, t)

	var sb strings.Builder
	sb.WriteString("(")
	for i, el := range t.Elements {
		if i > 0 {
			sb.WriteString(", ")
		}
		val := Force(el)
		if innerT, ok := val.(*TupleValue); ok {
			sb.WriteString(innerT.stringWithVisited(visited, depth+1))
		} else if innerD, ok := val.(*DictValue); ok {
			sb.WriteString(innerD.stringWithVisited(visited, depth+1))
		} else if innerS, ok := val.(*StructInstance); ok {
			sb.WriteString(innerS.stringWithVisited(visited, depth+1))
		} else {
			sb.WriteString(val.String())
		}
	}
	if t.IsVariadic {
		if len(t.Elements) > 0 {
			sb.WriteString(", ...")
		} else {
			sb.WriteString("...")
		}
	} else if len(t.Elements) == 1 {
		sb.WriteString(",")
	}
	sb.WriteString(")")
	return sb.String()
}

// DictKey uniquely identifies a dictionary key while strictly preserving its type and value.
type DictKey struct {
	Type string // Type tag: "Int", "Float", "String", "Bytes", "Bool", "Nil", "Tuple", etc.
	Key  string // Representation preserving the value within that type
}

// MakeDictKey converts a runtime Value into a typed DictKey.
func MakeDictKey(v Value) DictKey {
	visited := make(map[any]bool)
	return makeDictKeyWithVisited(v, visited, 0)
}

func writeFramedDictField(sb *strings.Builder, s string) {
	sb.WriteString(strconv.Itoa(len(s)))
	sb.WriteByte(':')
	sb.WriteString(s)
}

func writeStructDefKey(sb *strings.Builder, def *StructDefValue, typeArgs []string) {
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

func makeDictKeyWithVisited(v Value, visited map[any]bool, depth int) DictKey {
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
			elemKey := makeDictKeyWithVisited(el, visited, depth+1)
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
			valKey := makeDictKeyWithVisited(e.val, visited, depth+1)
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
		writeStructDefKey(&sb, val.Def, val.TypeArgs)
		sb.WriteString(strconv.Itoa(len(val.Def.FieldOrder)))
		sb.WriteByte(':')
		for _, fName := range val.Def.FieldOrder {
			writeFramedDictField(&sb, fName)
			if fVal, ok := val.Fields[fName]; ok && fVal != nil {
				sb.WriteByte('1')
				fKey := makeDictKeyWithVisited(fVal, visited, depth+1)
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
		writeStructDefKey(&sb, val, val.TypeArgs)
		return DictKey{Type: fmt.Sprintf("%T", val), Key: sb.String()}
	case *Closure, *BuiltinFunc, *ModuleValue, *InterfaceDefValue:
		return DictKey{Type: fmt.Sprintf("%T", val), Key: fmt.Sprintf("%p", val)}
	default:
		return DictKey{Type: fmt.Sprintf("%T", val), Key: val.String()}
	}
}

// DictValue holds an immutable persistent key-value mapping backed by a 32-way HAMT.
type DictValue struct {
	root hamtNode
	size int
}

// NewDictValue constructs a persistent HAMT-backed DictValue from entries and optional keyValues.
func NewDictValue(entries map[DictKey]Value, keyValues ...map[DictKey]Value) *DictValue {
	if len(entries) == 0 {
		return NewEmptyDict()
	}
	var kv map[DictKey]Value
	if len(keyValues) > 0 && keyValues[0] != nil {
		kv = keyValues[0]
	}
	d := NewEmptyDict()
	for dk, v := range entries {
		var kVal Value
		if kv != nil {
			kVal = kv[dk]
		}
		if kVal == nil && dk.Type == "String" {
			kVal = StringValue(dk.Key)
		}
		d = d.Set(dk, kVal, v)
	}
	return d
}

// Clone returns d directly in O(1) because HAMT-backed DictValue is strictly immutable.
func (d *DictValue) Clone() *DictValue {
	if d == nil {
		return NewEmptyDict()
	}
	return d
}

func (d *DictValue) Inspect() string {
	return InspectValue(d)
}

func (d *DictValue) String() string {
	visited := make(map[any]bool)
	return d.stringWithVisited(visited, 0)
}

func (d *DictValue) stringWithVisited(visited map[any]bool, depth int) string {
	if visited[d] || depth > maxInspectDepth {
		return "{...}"
	}
	visited[d] = true
	defer delete(visited, d)

	entries := d.SortedEntries()

	var sb strings.Builder
	sb.WriteString("{")
	for idx, e := range entries {
		if idx > 0 {
			sb.WriteString(", ")
		}
		var kStr string
		if e.keyVal != nil {
			if _, isStr := e.keyVal.(StringValue); isStr {
				kStr = fmt.Sprintf("%q", e.keyVal.String())
			} else {
				kStr = e.keyVal.String()
			}
		} else {
			if e.key.Type == "String" {
				kStr = fmt.Sprintf("%q", e.key.Key)
			} else {
				kStr = e.key.Key
			}
		}
		v := Force(e.val)
		var vStr string
		if innerT, ok := v.(*TupleValue); ok {
			vStr = innerT.stringWithVisited(visited, depth+1)
		} else if innerD, ok := v.(*DictValue); ok {
			vStr = innerD.stringWithVisited(visited, depth+1)
		} else if innerS, ok := v.(*StructInstance); ok {
			vStr = innerS.stringWithVisited(visited, depth+1)
		} else {
			vStr = v.String()
		}
		sb.WriteString(fmt.Sprintf("%s: %s", kStr, vStr))
	}
	sb.WriteString("}")
	return sb.String()
}

// Closure represents user defined function with closure environment.
type Closure struct {
	typeParamsRep   *elab.FuncInfo
	typeArgsRep     []typerep.Rep
	TypeParams      []ast.TypeParam
	TypeArgs        []string
	Params          []ast.FuncParam
	BlockParam      *ast.FuncParam
	Body            []ast.Stmt
	Env             *Environment
	IsFuncDef       bool
	EnclosingFuncID uint64
	FuncType        any // types.Type if known, for type reflection
}

func (c *Closure) String() string { return "<function>" }

// BuiltinFunc represents built-in effect / primitive functions.
type BuiltinFunc struct {
	Name     string
	Fn       func(args []Value) (Value, error)
	TypeDef  Value // optional underlying StructDefValue or InterfaceDefValue (for type checking / constructors)
	FuncType any   // types.Type if known, for type reflection
}

func (b *BuiltinFunc) String() string { return fmt.Sprintf("<builtin %s>", b.Name) }

// ModuleValue represents an imported or registered module namespace.
type ModuleValue struct {
	Name    string
	Exports map[string]Value
	Types   map[string]Value

	// Set on the copy that an import binds to a name.
	written bool         // the import wrote this name; it is not just the module's own
	since   ast.Position // the import, or the first one that wrote this name
	before  *ModuleValue // what the name meant in this scope before that
}

func (m *ModuleValue) String() string { return fmt.Sprintf("<module %s>", m.Name) }

// StructDefValue represents struct type definition (usable as constructor).
type StructDefValue struct {
	registry        *typerep.Registry
	declRep         typerep.Key
	typeParamsRep   []typerep.ID
	Name            string
	TypeParams      []ast.TypeParam
	TypeArgs        []string
	FieldOrder      []string
	FieldDefaults   map[string]ast.Expr
	FieldTypes      map[string]string
	EmbeddedNames   []string
	DirectFields    map[string]bool
	AmbiguousFields map[string]bool
	Methods         map[string]*ast.FuncDef
	AllMethods      map[string][]*ast.FuncDef
	Env             *Environment
	StructType      any // Inferred *types.StructType
	Origin          *StructDefValue
	pos             ast.Position // of the declaration
}

func (s *StructDefValue) String() string {
	return fmt.Sprintf("<struct %s>", s.Name)
}

// InterfaceDefValue represents interface type definition.
type InterfaceDefValue struct {
	Name       string
	ModuleName string
	TypeParams []ast.TypeParam
	TypeArgs   []string
	Embedded   []string
	Methods    map[string]ast.MethodSig
	env        *Environment // declaring scope, nil for built-in interfaces
	pos        ast.Position // of the declaration
}

func (i *InterfaceDefValue) String() string {
	return fmt.Sprintf("<interface %s>", i.Name)
}

// StructInstance represents an instantiated struct value.
type StructInstance struct {
	typeArgsRep    []typerep.Rep
	Def            *StructDefValue
	TypeArgs       []string
	Fields         map[string]Value
	Embedded       map[string]*StructInstance
	IsInitializing bool
}

// typeRep returns optional observed identity, not a runtime type check.
func (si *StructInstance) typeRep() typerep.Rep {
	if si.Def == nil || !si.Def.declRep.Valid() || len(si.typeArgsRep) != len(si.Def.TypeParams) {
		return typerep.Rep{}
	}
	return si.Def.registry.NamedRep(si.Def.declRep, si.typeArgsRep)
}

func (si *StructInstance) Inspect() string {
	return InspectValue(si)
}

func (si *StructInstance) String() string {
	visited := make(map[any]bool)
	return si.stringWithVisited(visited, 0)
}

func (si *StructInstance) stringWithVisited(visited map[any]bool, depth int) string {
	if visited[si] || depth > maxInspectDepth {
		return fmt.Sprintf("%s(...)", si.Def.Name)
	}
	visited[si] = true
	defer delete(visited, si)

	if m, err := si.LookupMember("Inspect"); err == nil {
		forced := Force(m)
		if fn, isClosure := forced.(*Closure); isClosure {
			if res, err := fn.Env.invokeClosure(fn, nil); err == nil {
				return Force(res).String()
			}
		} else if bf, isBF := forced.(*BuiltinFunc); isBF {
			if res, err := bf.Fn(nil); err == nil {
				return Force(res).String()
			}
		}
	}

	var sb strings.Builder
	sb.WriteString(si.Def.Name)
	sb.WriteString("(")
	for i, fName := range si.Def.FieldOrder {
		if i > 0 {
			sb.WriteString(", ")
		}
		val := si.Fields[fName]
		if val != nil {
			fVal := Force(val)
			var fStr string
			if innerT, ok := fVal.(*TupleValue); ok {
				fStr = innerT.stringWithVisited(visited, depth+1)
			} else if innerD, ok := fVal.(*DictValue); ok {
				fStr = innerD.stringWithVisited(visited, depth+1)
			} else if innerS, ok := fVal.(*StructInstance); ok {
				fStr = innerS.stringWithVisited(visited, depth+1)
			} else {
				fStr = fVal.String()
			}
			sb.WriteString(fmt.Sprintf("%s: %s", fName, fStr))
		} else {
			sb.WriteString(fmt.Sprintf("%s: ()", fName))
		}
	}
	sb.WriteString(")")
	return sb.String()
}

func (si *StructInstance) bindMethod(m *ast.FuncDef) *Closure {
	methodEnv := NewEnvironment(si.Def.Env)
	methodEnv.isFieldScope = true
	methodEnv.extendTypeBindings(si.Def.typeParamsRep, si.typeArgsRep)
	methodEnv.Set("self", si)
	if len(si.Def.TypeParams) > 0 {
		if len(si.TypeArgs) == 0 {
			inferStructInstanceTypeArgs(si)
		}
		methodEnv.typeArgs = typeParamBindings(si.Def.TypeParams, si.TypeArgs, methodEnv)
	}

	// Populate promoted fields from embedded structs
	var populateEmbeddedFields func(target *StructInstance)
	populateEmbeddedFields = func(target *StructInstance) {
		if target.Def != nil {
			for _, embName := range target.Def.EmbeddedNames {
				lookupName := embName
				if base, _, isGen := parseGenericTypeAnnot(embName); isGen {
					lookupName = base
				}
				if emb, ok := target.Embedded[lookupName]; ok && emb != nil {
					populateEmbeddedFields(emb)
					for fName, fVal := range emb.Fields {
						methodEnv.Set(fName, fVal)
					}
				}
			}
		}
	}
	populateEmbeddedFields(si)

	// Populate own fields (overriding embedded fields)
	for fName, fVal := range si.Fields {
		methodEnv.Set(fName, fVal)
	}

	params := m.Params
	if len(params) > 0 && params[0].Name == "self" {
		params = params[1:]
	}

	closure := &Closure{
		typeParamsRep:   methodEnv.typeInfo().FuncParams(m),
		TypeParams:      m.TypeParams,
		Params:          params,
		BlockParam:      m.BlockParam,
		Body:            m.Body,
		Env:             methodEnv,
		IsFuncDef:       true,
		EnclosingFuncID: methodEnv.EnclosingFuncID,
	}
	if si.Def != nil && si.Def.StructType != nil {
		if st, ok := si.Def.StructType.(*types.StructType); ok {
			if mType, ok := st.Methods[m.Name]; ok {
				if len(mType.Overloads) > 0 {
					for _, ov := range mType.Overloads {
						if ov.MinArity == len(params) && ov.MaxArity == len(params) {
							mType = ov
							break
						}
					}
				}
				closure.FuncType = mType
				if len(si.TypeArgs) == 0 && len(si.Def.TypeParams) > 0 {
					inferStructInstanceTypeArgs(si)
				}
				if len(si.TypeArgs) > 0 && len(si.Def.TypeParams) > 0 {
					bindings := make(map[string]types.Type)
					for i, argStr := range si.TypeArgs {
						if i < len(si.Def.TypeParams) {
							if t, err := parseTypeAnnotInEnv(argStr, si.Def.Env); err == nil && t != nil {
								bindings[si.Def.TypeParams[i].Name] = t
							}
						}
					}
					if len(bindings) > 0 {
						closure.FuncType = types.Substitute(mType, bindings)
					}
				}
			}
		}
	}

	return closure
}

func nonSelfParamCount(m *ast.FuncDef) int {
	count := 0
	for _, p := range m.Params {
		if p.Name != "self" {
			count++
		}
	}
	if m.BlockParam != nil {
		count++
	}
	return count
}

func (si *StructInstance) makeDispatcher(name string, methods []*ast.FuncDef) Value {
	if len(methods) == 1 {
		return si.bindMethod(methods[0])
	}
	bf := &BuiltinFunc{
		Name: name,
		Fn: func(args []Value) (Value, error) {
			for _, m := range methods {
				if nonSelfParamCount(m) == len(args) {
					c := si.bindMethod(m)
					return c.Env.invokeClosure(c, args)
				}
			}
			return nil, fmt.Errorf("method %s on %s called with %d arguments", name, si.Def.Name, len(args))
		},
	}
	if si.Def != nil && si.Def.StructType != nil {
		if st, ok := si.Def.StructType.(*types.StructType); ok {
			if mType, ok := st.Methods[name]; ok {
				bf.FuncType = mType
				if len(si.TypeArgs) == 0 && len(si.Def.TypeParams) > 0 {
					inferStructInstanceTypeArgs(si)
				}
				if len(si.TypeArgs) > 0 && len(si.Def.TypeParams) > 0 {
					bindings := make(map[string]types.Type)
					for i, argStr := range si.TypeArgs {
						if i < len(si.Def.TypeParams) {
							if t, err := parseTypeAnnotInEnv(argStr, si.Def.Env); err == nil && t != nil {
								bindings[si.Def.TypeParams[i].Name] = t
							}
						}
					}
					if len(bindings) > 0 {
						bf.FuncType = types.Substitute(mType, bindings)
					}
				}
			}
		}
	}
	return bf
}

// LookupMethod searches for method on StructInstance matching arity.
func (si *StructInstance) LookupMethod(name string, arity int) (*Closure, error) {
	if si.Def != nil && si.Def.AllMethods != nil {
		for _, m := range si.Def.AllMethods[name] {
			if nonSelfParamCount(m) == arity {
				return si.bindMethod(m), nil
			}
		}
	} else if si.Def != nil && si.Def.Methods != nil {
		if m, ok := si.Def.Methods[name]; ok && nonSelfParamCount(m) == arity {
			return si.bindMethod(m), nil
		}
	}

	currentLevel := make([]*StructInstance, 0, len(si.Embedded))
	if si.Def != nil {
		for _, embName := range si.Def.EmbeddedNames {
			lookupName := embName
			if base, _, isGen := parseGenericTypeAnnot(embName); isGen {
				lookupName = base
			}
			if emb, ok := si.Embedded[lookupName]; ok && emb != nil {
				currentLevel = append(currentLevel, emb)
			}
		}
	}

	visited := make(map[*StructDefValue]bool)
	if si.Def != nil {
		visited[si.Def] = true
	}

	for len(currentLevel) > 0 {
		type candidate struct {
			closure *Closure
			origin  string
		}
		var candidates []candidate
		var nextLevel []*StructInstance

		for _, emb := range currentLevel {
			if emb.Def != nil {
				if visited[emb.Def] {
					continue
				}
				visited[emb.Def] = true
			}

			if emb.Def != nil && emb.Def.AllMethods != nil {
				for _, m := range emb.Def.AllMethods[name] {
					if nonSelfParamCount(m) == arity {
						candidates = append(candidates, candidate{closure: emb.bindMethod(m), origin: emb.Def.Name})
					}
				}
			} else if emb.Def != nil && emb.Def.Methods != nil {
				if m, ok := emb.Def.Methods[name]; ok && nonSelfParamCount(m) == arity {
					candidates = append(candidates, candidate{closure: emb.bindMethod(m), origin: emb.Def.Name})
				}
			}

			if emb.Def != nil {
				for _, subName := range emb.Def.EmbeddedNames {
					lookupName := subName
					if base, _, isGen := parseGenericTypeAnnot(subName); isGen {
						lookupName = base
					}
					if sub, ok := emb.Embedded[lookupName]; ok && sub != nil {
						nextLevel = append(nextLevel, sub)
					}
				}
			}
		}

		if len(candidates) == 1 {
			return candidates[0].closure, nil
		}
		if len(candidates) > 1 {
			origins := make([]string, len(candidates))
			for i, c := range candidates {
				origins[i] = c.origin
			}
			return nil, fmt.Errorf("ambiguous selector '%s' on type %s (candidates in %s)", name, si.Def.Name, strings.Join(origins, ", "))
		}

		currentLevel = nextLevel
	}

	return nil, fmt.Errorf("type %s has no method '%s' with arity %d", si.Def.Name, name, arity)
}

// LookupMember searches for field or method on StructInstance with Go-style promotion rules.
func (si *StructInstance) LookupMember(name string) (Value, error) {
	if si.Def != nil && si.Def.AmbiguousFields != nil && si.Def.AmbiguousFields[name] {
		if si.Def.DirectFields == nil || !si.Def.DirectFields[name] {
			return nil, fmt.Errorf("ambiguous selector '%s' on type %s", name, si.Def.Name)
		}
	}

	// 1. Direct fields
	if v, ok := si.Fields[name]; ok {
		return v, nil
	}

	// 2. Direct methods
	if si.Def != nil {
		if ms, ok := si.Def.AllMethods[name]; ok && len(ms) > 0 {
			return si.makeDispatcher(name, ms), nil
		}
		if m, ok := si.Def.Methods[name]; ok {
			return si.bindMethod(m), nil
		}
	}

	// 3. BFS over embedded structs
	currentLevel := make([]*StructInstance, 0, len(si.Embedded))
	if si.Def != nil {
		for _, embName := range si.Def.EmbeddedNames {
			lookupName := embName
			if base, _, isGen := parseGenericTypeAnnot(embName); isGen {
				lookupName = base
			}
			if emb, ok := si.Embedded[lookupName]; ok && emb != nil {
				currentLevel = append(currentLevel, emb)
			}
		}
	}

	visited := make(map[*StructDefValue]bool)
	if si.Def != nil {
		visited[si.Def] = true
	}

	for len(currentLevel) > 0 {
		type candidate struct {
			val    Value
			origin string
		}
		var candidates []candidate
		var nextLevel []*StructInstance

		for _, emb := range currentLevel {
			if emb.Def != nil {
				if visited[emb.Def] {
					continue
				}
				visited[emb.Def] = true
			}

			if v, ok := emb.Fields[name]; ok {
				candidates = append(candidates, candidate{val: v, origin: emb.Def.Name})
			} else if emb.Def != nil && emb.Def.AllMethods != nil {
				if ms, ok := emb.Def.AllMethods[name]; ok && len(ms) > 0 {
					candidates = append(candidates, candidate{val: emb.makeDispatcher(name, ms), origin: emb.Def.Name})
				}
			} else if emb.Def != nil && emb.Def.Methods != nil {
				if m, ok := emb.Def.Methods[name]; ok {
					candidates = append(candidates, candidate{val: emb.bindMethod(m), origin: emb.Def.Name})
				}
			}

			if emb.Def != nil {
				for _, subName := range emb.Def.EmbeddedNames {
					lookupName := subName
					if base, _, isGen := parseGenericTypeAnnot(subName); isGen {
						lookupName = base
					}
					if sub, ok := emb.Embedded[lookupName]; ok && sub != nil {
						nextLevel = append(nextLevel, sub)
					}
				}
			}
		}

		if len(candidates) == 1 {
			return candidates[0].val, nil
		}
		if len(candidates) > 1 {
			origins := make([]string, len(candidates))
			for i, c := range candidates {
				origins[i] = c.origin
			}
			return nil, fmt.Errorf("ambiguous selector '%s' on type %s (candidates in %s)", name, si.Def.Name, strings.Join(origins, ", "))
		}

		currentLevel = nextLevel
	}

	if name == "Type" {
		return &BuiltinFunc{
			Name: "Type",
			Fn: func(args []Value) (Value, error) {
				if len(args) != 0 {
					return nil, fmt.Errorf("Type() takes 0 arguments, got %d", len(args))
				}
				return StringValue(typeNameWithDepth(si, 0)), nil
			},
		}, nil
	}

	return nil, fmt.Errorf("type %s has no field or method '%s'", si.Def.Name, name)
}

// Thunk implements aggressive lazy evaluation (memoized call-by-need).
type Thunk struct {
	staticType   typerep.Deferred // static evidence, not the dynamic type of Value
	Evaluated    bool
	Value        Value
	Expr         ast.Expr
	Env          *Environment
	Producer     func() (Value, error) // for dynamic/I/O thunks not bound to AST Expr
	Evaluating   bool                  // for detecting recursive blackholes/cycles
	InferredType any                   // types.Type if known, for non-forcing type checks
}

func NewThunk(expr ast.Expr, env *Environment) *Thunk {
	if val, ok := evalLiteral(expr); ok {
		return &Thunk{
			Evaluated: true,
			Value:     val,
			Expr:      expr,
			Env:       env,
		}
	}
	return &Thunk{
		Evaluated: false,
		Expr:      expr,
		Env:       env,
	}
}

// NewActionThunk creates a lazy Thunk whose value is produced by an action when demanded.
func NewActionThunk(producer func() (Value, error)) *Thunk {
	return &Thunk{
		Evaluated: false,
		Producer:  producer,
	}
}

func (t *Thunk) String() string {
	if t.Evaluated {
		return t.Value.String()
	}
	return "<thunk>"
}

// PeekEvaluated returns the evaluated value if v is a non-Thunk or an already-evaluated Thunk.
// If v is an unevaluated Thunk, it returns (nil, false).
func PeekEvaluated(v Value) (Value, bool) {
	for {
		thunk, ok := v.(*Thunk)
		if !ok {
			return v, true
		}
		if !thunk.Evaluated {
			return nil, false
		}
		v = thunk.Value
	}
}

// FormatRuntimeError attaches file and position information to a runtime error if not already formatted.
func FormatRuntimeError(filename string, pos ast.Position, err error) error {
	if err == nil {
		return nil
	}
	errStr := err.Error()
	if strings.Contains(errStr, " at col ") {
		return err
	}
	if pos.Line > 0 {
		if filename != "" {
			return fmt.Errorf("%s:%d: %v at col %d", filename, pos.Line, err, pos.Col)
		}
		return fmt.Errorf("%d: %v at col %d", pos.Line, err, pos.Col)
	}
	if filename != "" {
		return fmt.Errorf("%s: %v", filename, err)
	}
	return err
}

// thunkRuntimePanic builds the panic message for an error raised while forcing
// a thunk, attaching the file and position of the thunk's expression.
func thunkRuntimePanic(thunk *Thunk, err error) string {
	pos := ast.Position{}
	if thunk.Expr != nil {
		pos = thunk.Expr.Pos()
	}
	fn := ""
	if thunk.Env != nil {
		fn = thunk.Env.Filename
	}
	return fmt.Sprintf("runtime error in thunk: %v", FormatRuntimeError(fn, pos, err))
}

// Force drives evaluation of Thunk until a concrete non-Thunk value is reached.
func Force(v Value) Value {
	for {
		thunk, ok := v.(*Thunk)
		if !ok {
			return v
		}
		if thunk.Evaluated {
			v = thunk.Value
			continue
		}
		if thunk.Evaluating {
			panic(thunkRuntimePanic(thunk, errors.New("blackhole: circular reference detected in lazy thunk")))
		}
		thunk.Evaluating = true
		var val Value
		var err error
		if thunk.Producer != nil {
			val, err = thunk.Producer()
		} else if thunk.Expr != nil && thunk.Env != nil {
			val, err = thunk.Env.evalExpr(thunk.Expr)
		} else {
			val = &TupleValue{Elements: []Value{}}
		}
		if err != nil {
			panic(thunkRuntimePanic(thunk, err))
		}
		thunk.Value = val // do not force lazily wrapped container elements
		thunk.Evaluated = true
		thunk.Evaluating = false
		thunk.Env = nil // release the captured scope (and the old bindings it holds)
		v = thunk.Value
	}
}

// Environment stores bindings in current scope.
type Environment struct {
	evidence           *evidenceScope
	store              map[string]Value
	modules            map[string]*ModuleValue // by name before '::'
	loaded             map[string]*ModuleValue // by import path
	parent             *Environment
	Inferencer         any                                     // *types.Inferencer if available
	RawStdin           io.Reader                               // raw standard input
	RawStdout          io.Writer                               // raw standard output
	RawStderr          io.Writer                               // raw standard error
	StdinReader        *bufio.Reader                           // shared buffered reader for input
	StdoutWriter       *bufio.Writer                           // shared buffered writer for output
	ActiveBufioWriters []*bufio.Writer                         // all active bufio.Writers created in this environment tree
	bufioUnderlying    map[*bufio.Writer]io.Writer             // underlying target writer for custom bufio writers
	Loader             func(path string) (*ModuleValue, error) // module loader callback
	EnclosingFuncID    uint64                                  // 0 means top-level
	ActiveClosureID    uint64                                  // 0 means not directly inside a closure call
	ActiveLoopID       uint64                                  // 0 means not inside a loop
	Filename           string                                  // source file name for error reporting
	typeArgs           map[string]string                       // type parameters introduced by this scope -> runtime type arguments
	isFieldScope       bool                                    // holds the fields of a struct instance for its methods (see calleeBeyondFields)
	fieldScopes        map[string]*Environment                 // for captured field snapshots: maps field name to its originating field scope
	ctrl               *evalControl                            // shared execution control for interrupt/signal cancellation
	callDepth          int                                     // dynamic closure invocation depth for stack overflow protection
}

func NewEnvironment(parent *Environment) *Environment {
	env := &Environment{
		store:           make(map[string]Value),
		modules:         make(map[string]*ModuleValue),
		parent:          parent,
		bufioUnderlying: make(map[*bufio.Writer]io.Writer),
	}
	if parent != nil {
		env.Loader = parent.Loader
		env.Inferencer = parent.Inferencer
		env.evidence = parent.evidence
		env.EnclosingFuncID = parent.EnclosingFuncID
		env.ActiveClosureID = parent.ActiveClosureID
		env.ActiveLoopID = parent.ActiveLoopID
		env.Filename = parent.Filename
		env.ctrl = parent.ctrl
		env.callDepth = parent.callDepth
	}
	return env
}

// ReturnSignal carries the returned value and the target function call ID.
type ReturnSignal struct {
	FuncID   uint64
	Value    Value
	Pos      ast.Position
	Filename string
}

// BreakSignal carries the break value and the target closure/loop call ID.
type BreakSignal struct {
	ClosureID uint64
	LoopID    uint64
	Value     Value
	Pos       ast.Position
	Filename  string
}

// ContinueSignal signals skipping to the next iteration of the loop.
type ContinueSignal struct {
	ClosureID uint64
	LoopID    uint64
	Pos       ast.Position
	Filename  string
}

// lookupTypeArg returns the runtime type argument bound to the type parameter
// name in the nearest enclosing scope that introduces it.
func (env *Environment) lookupTypeArg(name string) (string, bool) {
	for cur := env; cur != nil; cur = cur.parent {
		if arg, ok := cur.typeArgs[name]; ok {
			return arg, true
		}
	}
	return "", false
}

// hasTypeArgs reports whether any enclosing scope binds type parameters.
func (env *Environment) hasTypeArgs() bool {
	for cur := env; cur != nil; cur = cur.parent {
		if len(cur.typeArgs) > 0 {
			return true
		}
	}
	return false
}

// visibleTypeArgs returns all type parameter bindings visible from env; inner
// scopes shadow outer ones.
func (env *Environment) visibleTypeArgs() map[string]string {
	var res map[string]string
	for cur := env; cur != nil; cur = cur.parent {
		for name, arg := range cur.typeArgs {
			if res == nil {
				res = make(map[string]string)
			}
			if _, exists := res[name]; !exists {
				res[name] = arg
			}
		}
	}
	return res
}

func (env *Environment) Get(name string) (Value, bool) {
	if v, ok := env.store[name]; ok {
		return v, true
	}
	if env.parent != nil {
		return env.parent.Get(name)
	}
	return nil, false
}

// getWithScope is like Get and also returns the scope holding the binding.
func (env *Environment) getWithScope(name string) (Value, *Environment, bool) {
	for cur := env; cur != nil; cur = cur.parent {
		if v, ok := cur.store[name]; ok {
			return v, cur, true
		}
	}
	return nil, nil, false
}

func isCallableRuntimeValue(v Value) bool {
	switch v.(type) {
	case *BuiltinFunc, *Closure, *StructDefValue:
		return true
	default:
		return false
	}
}

func isStaticallyCallableType(t types.Type) bool {
	if t == nil || t == types.TypeUnknown {
		return true
	}
	switch v := t.(type) {
	case *types.FuncType:
		return true
	case *types.UnionType:
		for _, m := range v.Members {
			if isStaticallyCallableType(m) {
				return true
			}
		}
		return false
	case *types.TypeParamType:
		if v.Constraint != nil {
			return isStaticallyCallableType(v.Constraint)
		}
		return true
	default:
		return false
	}
}

func fieldDeclaredType(scope *Environment, name string) (types.Type, bool) {
	if scope == nil {
		return nil, false
	}
	if scope.fieldScopes != nil {
		if orig, ok := scope.fieldScopes[name]; ok {
			scope = orig
		}
	}
	selfVal, ok := scope.Get("self")
	if !ok || selfVal == nil {
		return nil, false
	}
	if ev, evaluated := PeekEvaluated(selfVal); evaluated {
		selfVal = ev
	}
	si, ok := selfVal.(*StructInstance)
	if !ok || si.Def == nil || si.Def.StructType == nil {
		return nil, false
	}
	st, ok := si.Def.StructType.(*types.StructType)
	if !ok {
		return nil, false
	}
	t, err := st.LookupMember(name)
	if err != nil {
		return nil, false
	}
	return t, true
}

// calleeBeyondFields resolves a call target beyond receiver field scopes,
// returning the first callable binding or stopping when a non-field binding is
// not callable. Static field types are inspected before forcing thunks so
// unused non-callable fields remain lazy.
func (env *Environment) calleeBeyondFields(name string) (Value, bool) {
	for cur := env; cur != nil; cur = cur.parent {
		v, ok := cur.store[name]
		if !ok {
			continue
		}
		if !cur.isFieldScope {
			fv := Force(v)
			if isCallableRuntimeValue(fv) {
				return fv, true
			}
			return nil, false
		}
		if ev, evaluated := PeekEvaluated(v); evaluated {
			if isCallableRuntimeValue(ev) {
				return ev, true
			}
			continue
		}
		if ft, hasType := fieldDeclaredType(cur, name); hasType && !isStaticallyCallableType(ft) {
			continue
		}
		fv := Force(v)
		if isCallableRuntimeValue(fv) {
			return fv, true
		}
	}
	return nil, false
}

func (env *Environment) Set(name string, val Value) {
	env.store[name] = val
}

func (env *Environment) Update(name string, val Value) bool {
	if _, ok := env.store[name]; ok {
		env.store[name] = val
		return true
	}
	if env.parent != nil {
		return env.parent.Update(name, val)
	}
	return false
}

func (env *Environment) RegisterModule(mod *ModuleValue) {
	env.modules[mod.Name] = mod
	env.setLoadedModule(mod.Name, mod)
}

func (env *Environment) setLoadedModule(path string, mod *ModuleValue) {
	if env.loaded == nil {
		env.loaded = make(map[string]*ModuleValue)
	}
	env.loaded[path] = mod
}

// loadedModule returns the module registered or imported under path. A name
// that an import binds, such as an alias, is not a path.
func (env *Environment) loadedModule(path string) (*ModuleValue, bool) {
	for cur := env; cur != nil; cur = cur.parent {
		if mod, ok := cur.loaded[path]; ok {
			return mod, true
		}
	}
	return nil, false
}

// bindModule makes mod usable as name in this scope, for an import at pos. A
// module's own name that the import did not write leaves a written one alone.
func (env *Environment) bindModule(name string, mod *ModuleValue, pos ast.Position, written bool) {
	old := env.modules[name]
	if old != nil && old.written && !written {
		return
	}
	bound := &ModuleValue{Name: name, Exports: mod.Exports, Types: mod.Types, written: written, since: pos, before: old}
	if old != nil && old.written {
		// Writing the name again rebinds it for its earlier uses too.
		bound.since, bound.before = old.since, old.before
	}
	for m := bound; m.before != nil; m = m.before {
		if m.before.since == pos { // the same import, run again by a loop
			m.before = m.before.before
			break
		}
	}
	env.modules[name] = bound
}

// moduleAt resolves the name before '::' for an expression at pos. The
// expression may run after later imports, so in each scope only the imports
// that precede it count: the written one, else the latest. A scope whose
// imports all follow pos is passed over. If every scope is, the name means
// what GetModule says.
func (env *Environment) moduleAt(name string, pos ast.Position) (*ModuleValue, bool) {
	after := func(a, b ast.Position) bool { return a.Line > b.Line || a.Line == b.Line && a.Col > b.Col }
	for cur := env; cur != nil; cur = cur.parent {
		var best *ModuleValue
		for mod := cur.modules[name]; mod != nil; mod = mod.before {
			if !after(mod.since, pos) && (best == nil || !best.written && after(mod.since, best.since)) {
				best = mod
			}
		}
		if best != nil {
			return best, true
		}
	}
	return env.GetModule(name)
}

func (env *Environment) GetModule(name string) (*ModuleValue, bool) {
	if m, ok := env.modules[name]; ok {
		return m, true
	}
	if env.parent != nil {
		return env.parent.GetModule(name)
	}
	return nil, false
}

// GetRawStdin returns the raw stdin reader, falling back to os.Stdin.
func (env *Environment) GetRawStdin() io.Reader {
	if env.parent != nil {
		return env.parent.GetRawStdin()
	}
	if env.RawStdin == nil {
		return os.Stdin
	}
	return env.RawStdin
}

// GetRawStdout returns the raw stdout writer, falling back to os.Stdout.
func (env *Environment) GetRawStdout() io.Writer {
	if env.parent != nil {
		return env.parent.GetRawStdout()
	}
	if env.RawStdout == nil {
		return os.Stdout
	}
	return env.RawStdout
}

// GetRawStderr returns the raw stderr writer, falling back to os.Stderr.
func (env *Environment) GetRawStderr() io.Writer {
	if env.parent != nil {
		return env.parent.GetRawStderr()
	}
	if env.RawStderr == nil {
		return os.Stderr
	}
	return env.RawStderr
}

// GetStdinReader returns the shared buffered stdin reader, initializing with RawStdin if nil.
func (env *Environment) GetStdinReader() *bufio.Reader {
	if env.parent != nil {
		return env.parent.GetStdinReader()
	}
	if env.StdinReader == nil {
		env.StdinReader = bufio.NewReader(env.GetRawStdin())
	}
	return env.StdinReader
}

// GetStdoutWriter returns the shared buffered stdout writer, initializing with RawStdout if nil.
func (env *Environment) GetStdoutWriter() *bufio.Writer {
	if env.parent != nil {
		return env.parent.GetStdoutWriter()
	}
	if env.StdoutWriter == nil {
		env.StdoutWriter = bufio.NewWriter(env.GetRawStdout())
		env.RegisterBufioWriter(env.StdoutWriter, env.GetRawStdout())
	}
	return env.StdoutWriter
}

// RegisterBufioWriter tracks a bufio.Writer to be flushed at program termination.
func (env *Environment) RegisterBufioWriter(bw *bufio.Writer, underlying io.Writer) {
	if env.parent != nil {
		env.parent.RegisterBufioWriter(bw, underlying)
		return
	}
	if bw == nil {
		return
	}
	if env.bufioUnderlying == nil {
		env.bufioUnderlying = make(map[*bufio.Writer]io.Writer)
	}
	if underlying != nil {
		env.bufioUnderlying[bw] = underlying
	}
	for _, existing := range env.ActiveBufioWriters {
		if existing == bw {
			return
		}
	}
	env.ActiveBufioWriters = append(env.ActiveBufioWriters, bw)
}

// UnregisterBufioWriter removes a bufio.Writer from active flush tracking and underlying map.
func (env *Environment) UnregisterBufioWriter(bw *bufio.Writer) {
	if env.parent != nil {
		env.parent.UnregisterBufioWriter(bw)
		return
	}
	if bw == nil {
		return
	}
	var retained []*bufio.Writer
	for _, existing := range env.ActiveBufioWriters {
		if existing != bw {
			retained = append(retained, existing)
		}
	}
	env.ActiveBufioWriters = retained
	if env.bufioUnderlying != nil {
		delete(env.bufioUnderlying, bw)
	}
}

// GetActiveBufioWriters returns the active bufio writers tracked in the root environment.
func (env *Environment) GetActiveBufioWriters() []*bufio.Writer {
	if env.parent != nil {
		return env.parent.GetActiveBufioWriters()
	}
	return env.ActiveBufioWriters
}

// FlushAllBufioWriters flushes all tracked bufio.Writers iteratively until all buffered
// data is completely drained, properly handling writers whose Write method refills other writers
// (e.g. custom writer writing to Stdout) or dynamically registers new writers.
// Writers that fail or panic during flush are recorded and skipped on subsequent rounds.
func (env *Environment) FlushAllBufioWriters() error {
	if env.parent != nil {
		return env.parent.FlushAllBufioWriters()
	}
	var firstErr error
	failed := make(map[*bufio.Writer]bool)
	const maxRounds = 100 // protect against infinite refill cycles

	for round := 0; round < maxRounds; round++ {
		progress := false
		// Read slice index by index since env.ActiveBufioWriters might grow dynamically during callbacks
		for i := 0; i < len(env.ActiveBufioWriters); i++ {
			bw := env.ActiveBufioWriters[i]
			if failed[bw] {
				continue
			}
			beforeBuf := bw.Buffered()
			var roundErr error
			func() {
				defer func() {
					if r := recover(); r != nil {
						if exitErr, ok := r.(*ExitError); ok {
							roundErr = exitErr
						} else {
							roundErr = fmt.Errorf("panic during flush: %v", r)
						}
						failed[bw] = true
						if firstErr == nil {
							firstErr = roundErr
						}
					}
				}()
				if err := bw.Flush(); err != nil {
					roundErr = err
					failed[bw] = true
					if firstErr == nil {
						firstErr = err
					}
				}
			}()
			if roundErr == nil && beforeBuf > 0 && bw.Buffered() < beforeBuf {
				progress = true
			}
		}
		// Check if any non-failed writer still has buffered data or if new writers were added
		anyRemaining := false
		for _, bw := range env.ActiveBufioWriters {
			if !failed[bw] && bw.Buffered() > 0 {
				anyRemaining = true
				break
			}
		}
		if !anyRemaining {
			break
		}
		if !progress {
			// No bytes were successfully flushed in this round by remaining writers; break to avoid infinite loop
			break
		}
	}
	// If non-failed writers still have buffered data (e.g. infinite refill cycle or stuck progress), report error
	if firstErr == nil {
		for _, bw := range env.ActiveBufioWriters {
			if !failed[bw] && bw.Buffered() > 0 {
				firstErr = fmt.Errorf("buffered output remained unflushed after drain limit")
				break
			}
		}
	}
	// Clean up fully drained custom writers so they do not leak memory or outlive the evaluation.
	// Only retain StdoutWriter or writers that still have buffered data.
	var retained []*bufio.Writer
	for _, bw := range env.ActiveBufioWriters {
		if bw == env.StdoutWriter || bw.Buffered() > 0 {
			retained = append(retained, bw)
		} else {
			delete(env.bufioUnderlying, bw)
		}
	}
	env.ActiveBufioWriters = retained
	return firstErr
}

// ResetBufioWritersOnError discards any unflushed buffered data from StdoutWriter and
// resets all custom bufio writers back to their underlying targets while discarding unflushed data.
// Used after evaluation errors or flush failures to prevent abandoned buffers from leaking into subsequent program runs.
func (env *Environment) ResetBufioWritersOnError() {
	if env.parent != nil {
		env.parent.ResetBufioWritersOnError()
		return
	}
	for _, bw := range env.ActiveBufioWriters {
		if bw != env.StdoutWriter {
			if underlying := env.bufioUnderlying[bw]; underlying != nil {
				bw.Reset(underlying)
			} else {
				bw.Reset(io.Discard)
			}
		}
	}
	if env.StdoutWriter != nil {
		env.StdoutWriter.Reset(env.GetRawStdout())
		env.ActiveBufioWriters = []*bufio.Writer{env.StdoutWriter}
	} else {
		env.ActiveBufioWriters = nil
	}
	env.bufioUnderlying = make(map[*bufio.Writer]io.Writer)
}

// ClearCustomBufioWriters is an alias for ResetBufioWritersOnError.
func (env *Environment) ClearCustomBufioWriters() {
	env.ResetBufioWritersOnError()
}

// RegexValue represents a compiled regular expression in Les.
type RegexValue struct {
	Pattern      string
	Flags        string
	Re           *regexp.Regexp
	anchoredOnce sync.Once
	anchoredRe   *regexp.Regexp
	anchoredErr  error
}

func (rv *RegexValue) getAnchoredRe() (*regexp.Regexp, error) {
	rv.anchoredOnce.Do(func() {
		var prefix strings.Builder
		if len(rv.Flags) > 0 {
			prefix.WriteString("(?" + rv.Flags + ")")
		}
		rv.anchoredRe, rv.anchoredErr = regexp.Compile(prefix.String() + `\A(?:` + rv.Pattern + `)`)
	})
	return rv.anchoredRe, rv.anchoredErr
}

func (rv *RegexValue) String() string {
	var sb strings.Builder
	sb.WriteByte('/')
	for i := 0; i < len(rv.Pattern); i++ {
		if rv.Pattern[i] == '\\' && i+1 < len(rv.Pattern) {
			sb.WriteByte('\\')
			sb.WriteByte(rv.Pattern[i+1])
			i++
		} else if rv.Pattern[i] == '/' {
			sb.WriteString("\\/")
		} else {
			sb.WriteByte(rv.Pattern[i])
		}
	}
	sb.WriteByte('/')
	sb.WriteString(rv.Flags)
	return sb.String()
}

// CompileRegex compiles a regex pattern with optional flags into a RegexValue.
func CompileRegex(pattern, flags string) (*RegexValue, error) {
	canonFlags, err := types.CanonicalizeRegexFlags(flags)
	if err != nil {
		return nil, err
	}

	var prefix strings.Builder
	if len(canonFlags) > 0 {
		prefix.WriteString("(?" + canonFlags + ")")
	}

	compiled, err := regexp.Compile(prefix.String() + pattern)
	if err != nil {
		return nil, fmt.Errorf("invalid regex pattern: %w", err)
	}

	return &RegexValue{
		Pattern: pattern,
		Flags:   canonFlags,
		Re:      compiled,
	}, nil
}

// MatchValue represents a successful match result in Les.
type MatchValue struct {
	Target    string
	Regex     *RegexValue
	Groups    []Value          // 0: full match, 1..n: capture groups (StringValue or NilValue)
	Names     map[string]Value // named capture mapping
	Spans     [][2]int         // rune-based [start, end] for each group, or [-1, -1] if unmatched (lazy for MatchAt)
	ByteSpans [][2]int         // 0-based byte [start, end] for each group, or [-1, -1] if unmatched
}

// EnsureSpans materializes rune-based Spans from ByteSpans if not yet populated.
func (mv *MatchValue) EnsureSpans() {
	if mv == nil || mv.Spans != nil || len(mv.ByteSpans) == 0 {
		return
	}
	spans := make([][2]int, len(mv.ByteSpans))
	for i, bs := range mv.ByteSpans {
		if bs[0] == -1 || bs[1] == -1 {
			spans[i] = [2]int{-1, -1}
		} else {
			spans[i] = [2]int{
				byteIndexToRuneIndex(mv.Target, bs[0]),
				byteIndexToRuneIndex(mv.Target, bs[1]),
			}
		}
	}
	mv.Spans = spans
}

func (mv *MatchValue) String() string {
	var groupsSlice []Value
	if len(mv.Groups) > 1 {
		groupsSlice = mv.Groups[1:]
	} else {
		groupsSlice = []Value{}
	}
	var textStr string
	if len(mv.Groups) > 0 {
		if sv, ok := mv.Groups[0].(StringValue); ok {
			textStr = inspectString(string(sv))
		} else {
			textStr = "nil"
		}
	} else {
		textStr = `""`
	}
	return fmt.Sprintf("<Match %s groups=%s>", textStr, InspectValue(&TupleValue{Elements: groupsSlice}))
}

// byteIndexToRuneIndex converts a byte offset in s to a 0-based rune index.
func byteIndexToRuneIndex(s string, byteOffset int) int {
	if byteOffset < 0 {
		return -1
	}
	if byteOffset > len(s) {
		byteOffset = len(s)
	}
	return utf8.RuneCountInString(s[:byteOffset])
}

func buildMatchValue(rv *RegexValue, s string, locs []int, byteOffset int, computeRuneSpans bool) *MatchValue {
	numGroups := len(locs) / 2
	groups := make([]Value, numGroups)
	byteSpans := make([][2]int, numGroups)
	var spans [][2]int
	if computeRuneSpans {
		spans = make([][2]int, numGroups)
	}

	for i := 0; i < numGroups; i++ {
		start := locs[2*i]
		end := locs[2*i+1]
		if start == -1 || end == -1 {
			groups[i] = NilValue{}
			byteSpans[i] = [2]int{-1, -1}
			if computeRuneSpans {
				spans[i] = [2]int{-1, -1}
			}
		} else {
			absStart := byteOffset + start
			absEnd := byteOffset + end
			groups[i] = StringValue(s[absStart:absEnd])
			byteSpans[i] = [2]int{absStart, absEnd}
			if computeRuneSpans {
				spans[i] = [2]int{byteIndexToRuneIndex(s, absStart), byteIndexToRuneIndex(s, absEnd)}
			}
		}
	}

	names := make(map[string]Value)
	subexpNames := rv.Re.SubexpNames()
	for i, name := range subexpNames {
		if name != "" && i < len(groups) {
			if existing, ok := names[name]; !ok || existing == (NilValue{}) {
				names[name] = groups[i]
			}
		}
	}

	return &MatchValue{
		Target:    s,
		Regex:     rv,
		Groups:    groups,
		Names:     names,
		Spans:     spans,
		ByteSpans: byteSpans,
	}
}

// ExecMatch executes regex matching against target string s.
func (rv *RegexValue) ExecMatch(s string) Value {
	locs := rv.Re.FindStringSubmatchIndex(s)
	if locs == nil {
		return NilValue{}
	}
	return buildMatchValue(rv, s, locs, 0, true)
}

// ExecMatchAt matches rv anchored at byteOffset in s without copying the tail string.
func (rv *RegexValue) ExecMatchAt(s string, byteOffset int) (Value, error) {
	if byteOffset < 0 || byteOffset > len(s) {
		return nil, fmt.Errorf("MatchAt byte offset out of bounds: %d (byte len %d)", byteOffset, len(s))
	}
	if byteOffset < len(s) && !utf8.RuneStart(s[byteOffset]) {
		return nil, fmt.Errorf("MatchAt byte offset %d is not on a UTF-8 rune boundary", byteOffset)
	}
	anchored, err := rv.getAnchoredRe()
	if err != nil {
		return nil, fmt.Errorf("invalid regex pattern for MatchAt: %w", err)
	}
	locs := anchored.FindStringSubmatchIndex(s[byteOffset:])
	if locs == nil {
		return NilValue{}, nil
	}
	return buildMatchValue(rv, s, locs, byteOffset, false), nil
}

// ExecFindAll executes FindAll regex matching against target string s.
func (rv *RegexValue) ExecFindAll(s string, n int) *TupleValue {
	allLocs := rv.Re.FindAllStringSubmatchIndex(s, n)
	if allLocs == nil {
		return &TupleValue{Elements: []Value{}}
	}

	matches := make([]Value, len(allLocs))
	for mIdx, locs := range allLocs {
		matches[mIdx] = buildMatchValue(rv, s, locs, 0, true)
	}

	return &TupleValue{Elements: matches}
}

// ReplaceFirst replaces only the first occurrence of match in s using replacement repl.
func (rv *RegexValue) ReplaceFirst(s, repl string) string {
	loc := rv.Re.FindStringSubmatchIndex(s)
	if loc == nil {
		return s
	}
	var buf []byte
	buf = rv.Re.ExpandString(buf, repl, s, loc)
	return s[:loc[0]] + string(buf) + s[loc[1]:]
}
