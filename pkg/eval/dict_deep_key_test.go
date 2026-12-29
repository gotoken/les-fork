package eval

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// The depth of a value below is the number of nested containers, counting the
// outermost one; the leaf is not counted. Keys may have at most 4096 levels.

const deepKeyErrorText = "dictionary key nesting depth exceeded (4096)"

type deepShape func(level int, inner Value) Value

var (
	deepBoxDef    = &StructDefValue{Name: "DeepBox", FieldOrder: []string{"next"}}
	deepHandleDef = &StructDefValue{Name: "DeepHandle"}
)

func deepTupleShape(_ int, inner Value) Value {
	return &TupleValue{Elements: []Value{inner}}
}

func deepDictShape(_ int, inner Value) Value {
	k := NewIntValue(0)
	return NewEmptyDict().Set(MakeDictKey(k), k, inner)
}

func deepStructShape(_ int, inner Value) Value {
	return &StructInstance{Def: deepBoxDef, Fields: map[string]Value{"next": inner}}
}

func deepMixedShape(level int, inner Value) Value {
	return []deepShape{deepTupleShape, deepDictShape, deepStructShape}[level%3](level, inner)
}

func deepValue(shape deepShape, depth int, leaf Value) Value {
	v := leaf
	for i := 0; i < depth; i++ {
		v = shape(i, v)
	}
	return v
}

func deepInt(depth int, leaf int64) Value {
	return deepValue(deepTupleShape, depth, NewIntValue(leaf))
}

func wantDictInt(t *testing.T, d *DictValue, k DictKey, want int64) {
	t.Helper()
	v, ok := d.Get(k)
	if !ok {
		t.Fatalf("key not found, want value %d (Len=%d)", want, d.Len())
	}
	if iv, isInt := v.(IntValue); !isInt || !iv.Equal(NewIntValue(want)) {
		t.Fatalf("got value %v, want %d", v, want)
	}
}

// runLesWithVars runs code with Go-built values bound to global names.
func runLesWithVars(vars map[string]Value, code string) (string, error) {
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		return "", fmt.Errorf("%s", errs[0])
	}
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	for name, v := range vars {
		ev.globalEnv.Set(name, v)
	}
	if _, err := ev.EvalProgram(prog); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

func wantLesOutput(t *testing.T, vars map[string]Value, code, want string) {
	t.Helper()
	out, err := runLesWithVars(vars, code)
	if err != nil {
		t.Fatalf("run failed: %.300v", err)
	}
	if out != want {
		t.Fatalf("expected %q, got %.300q", want, out)
	}
}

func TestDictDeepKeyOperations(t *testing.T) {
	shapes := []struct {
		name  string
		shape deepShape
	}{
		{"tuple", deepTupleShape},
		{"dict", deepDictShape},
		{"struct", deepStructShape},
		{"mixed", deepMixedShape},
	}
	for _, s := range shapes {
		for _, depth := range []int{99, 100, 101, 102, 103, 200, 1000, 4096} {
			t.Run(fmt.Sprintf("%s/%d", s.name, depth), func(t *testing.T) {
				a := MakeDictKey(deepValue(s.shape, depth, NewIntValue(1)))
				b := MakeDictKey(deepValue(s.shape, depth, NewIntValue(2)))
				rebuiltA := MakeDictKey(deepValue(s.shape, depth, NewIntValue(1)))
				if a == b {
					t.Fatal("keys with different leaves collide")
				}
				if a != rebuiltA {
					t.Fatal("separately built equal values have different keys")
				}

				one := NewEmptyDict().Set(a, nil, NewIntValue(10))
				if one.Has(b) {
					t.Fatal("Has found an absent key")
				}
				if _, ok := one.Get(b); ok {
					t.Fatal("Get found an absent key")
				}
				same := one.Delete(b)
				if same.Len() != 1 {
					t.Fatalf("Delete of an absent key changed Len to %d", same.Len())
				}
				wantDictInt(t, same, a, 10)

				two := one.Set(b, nil, NewIntValue(20))
				wantDictInt(t, two, rebuiltA, 10)
				wantDictInt(t, two, b, 20)

				over := two.Set(rebuiltA, nil, NewIntValue(30))
				if over.Len() != 2 {
					t.Fatalf("overwrite: Len=%d, want 2", over.Len())
				}
				wantDictInt(t, over, a, 30)
				wantDictInt(t, over, b, 20)

				deleted := over.Delete(rebuiltA)
				if deleted.Has(a) || deleted.Len() != 1 {
					t.Fatalf("delete failed: Len=%d", deleted.Len())
				}
				wantDictInt(t, deleted, b, 20)

				// Earlier versions are unchanged.
				wantDictInt(t, one, a, 10)
				wantDictInt(t, two, a, 10)
				wantDictInt(t, two, b, 20)
				if one.Len() != 1 || two.Len() != 2 {
					t.Fatalf("earlier versions changed: Len=%d, %d", one.Len(), two.Len())
				}
			})
		}
	}
}

// deepLiteral returns Les source for a tuple literal of 102 levels.
func deepLiteral(leaf string) string {
	return strings.Repeat("(", 102) + leaf + strings.Repeat(", 0)", 102)
}

func TestDictDeepKeyLesTupleLiterals(t *testing.T) {
	a, b := deepLiteral("0.5"), deepLiteral("0.25")
	code := fmt.Sprintf(`d = {%s: 1, %s: 2}
print d.Len(), " ", d[%s], " ", d[%s]`, a, b, a, b)
	wantLesOutput(t, nil, code, "2 1 2")
}

func TestDictDeepKeyLesLinkedList(t *testing.T) {
	code := `
struct Node:
    v: Int
    next: Node | Nil

def build(n: Int, acc: Node | Nil) -> Node | Nil:
    if n == 0:
        acc
    else:
        build(n - 1, Node(0, acc)!)!

a = build(101, Node(1, nil))
b = build(101, Node(2, nil))
d = {a: 10, b: 20}
e = d.Set(build(101, Node(1, nil)), 30)
f = e.Delete(build(101, Node(2, nil)))
print d.Len(), " ", d[build(101, Node(1, nil))], " ", d[build(101, Node(2, nil))], "|"
print e.Len(), " ", e[a], " ", e[b], "|"
print f.Len(), " ", f[a], " ", f.Has(b)
`
	wantLesOutput(t, nil, code, "2 10 20|2 30 20|1 30 false")
}

func TestDictDeepKeyDictEquality(t *testing.T) {
	code := fmt.Sprintf(`a = {%s: 1}
b = {%s: 1}
c = {%s: 1}
print a == b, " ", a != b, " ", a == c`, deepLiteral("1"), deepLiteral("2"), deepLiteral("1"))
	wantLesOutput(t, nil, code, "false true true")
}

// deepKeyOperations covers every way a program makes a dict key. Each
// expression uses the key K, a separately built equal key K2 and a dict d.
// atLimit reads the result back to check the stored value. In overLimit only
// the operation under test makes a key from K, so that no later or earlier
// operation can report the error in its place.
var deepKeyOperations = []struct {
	name      string
	atLimit   string
	want      string // output of atLimit when K has exactly 4096 levels
	overLimit string
}{
	{"Dict()", `Dict(((K, 7),))[K2]`, "7", `Dict(((K, 7),)).Len()`},
	{"literal", `{K: 7}[K2]`, "7", `{K: 7}.Len()`},
	{"index", `d.Set(K, 7)[K2]`, "7", `d[K]`},
	{"index method", `(d.Set(K, 7).[])(K2)`, "7", `(d.[])(K)`},
	{"Has", `d.Has(K)`, "false", `d.Has(K)`},
	{"Get", `d.Get(K, 9)`, "9", `d.Get(K, 9)`},
	{"Set", `d.Set(K, 7).Len()`, "2", `d.Set(K, 7).Len()`},
	{"Delete", `d.Delete(K).Len()`, "1", `d.Delete(K).Len()`},
}

func TestDictDeepKeyAtLimit(t *testing.T) {
	vars := map[string]Value{"K": deepInt(4096, 1), "K2": deepInt(4096, 1)}
	for _, op := range deepKeyOperations {
		t.Run(op.name, func(t *testing.T) {
			wantLesOutput(t, vars, "d = {(1,): 5}\nprint "+op.atLimit, op.want)
		})
	}
}

func TestDictDeepKeyOverLimit(t *testing.T) {
	vars := map[string]Value{"K": deepInt(4097, 1), "K2": deepInt(4097, 1)}
	for _, dict := range []struct{ name, src string }{
		{"empty", "Dict()"},
		{"tuple keys", "{(1,): 5}"},
	} {
		for _, op := range deepKeyOperations {
			t.Run(dict.name+"/"+op.name, func(t *testing.T) {
				out, err := runLesWithVars(vars, "d = "+dict.src+"\nprint "+op.overLimit)
				if err == nil {
					t.Fatalf("expected an error, got output %.100q", out)
				}
				if msg := err.Error(); !strings.HasPrefix(msg, "2: "+deepKeyErrorText+" at col ") {
					t.Fatalf("unexpected error: %.300s", msg)
				}
			})
		}
	}
}

// Chains and rings of a single shape are covered by the API and ring tests.
func TestDictDeepKeyOverLimitMixed(t *testing.T) {
	v := deepValue(deepMixedShape, 4097, NewIntValue(1))
	if _, err := TryMakeDictKey(v); !errors.Is(err, ErrDictKeyTooDeep) {
		t.Fatalf("got %v, want ErrDictKeyTooDeep", err)
	}
}

func TestDictDeepKeyInfiniteStructures(t *testing.T) {
	runExpectingError := func(t *testing.T, code string, wantAny ...string) {
		t.Helper()
		out, err := runLesCode(code)
		if err == nil {
			t.Fatalf("expected an error, got output %.100q", out)
		}
		for _, want := range wantAny {
			if strings.Contains(err.Error(), want) {
				return
			}
		}
		t.Fatalf("unexpected error: %.300v", err)
	}

	// Which limit is reached first depends on the calls made per level.
	t.Run("Les stream", func(t *testing.T) {
		if !inDictKeyChild(t) {
			return
		}
		runExpectingError(t, `def nats(n: Int):
    (n, nats(n+1))
d = {nats(0): 1}
print d.Len()`, "maximum call depth exceeded (4096)", deepKeyErrorText)
	})
	t.Run("Les stream with two levels per call", func(t *testing.T) {
		if !inDictKeyChild(t) {
			return
		}
		runExpectingError(t, `def nats(n: Int):
    (n, (n, nats(n+1)))
d = Dict()
print d.Has(nats(0))`, deepKeyErrorText)
	})
}

func TestDictDeepKeyCyclesAndSharing(t *testing.T) {
	t.Run("self-referencing tuple and struct", func(t *testing.T) {
		if !inDictKeyChild(t) {
			return
		}
		tuple := func() Value {
			v := &TupleValue{Elements: []Value{NewIntValue(1), nil}}
			v.Elements[1] = v
			return v
		}
		box := func() Value {
			v := &StructInstance{Def: deepBoxDef, Fields: map[string]Value{}}
			v.Fields["next"] = v
			return v
		}
		for _, build := range []func() Value{tuple, box} {
			d := NewEmptyDict().Set(MakeDictKey(build()), nil, NewIntValue(1))
			wantDictInt(t, d, MakeDictKey(build()), 1)
		}
	})

	t.Run("Les cyclic struct", func(t *testing.T) {
		if !inDictKeyChild(t) {
			return
		}
		wantLesOutput(t, nil, `struct Node:
    v: Int
    next: Node | Nil

n1 = Node(1, n1)
n2 = Node(1, n2)
d = {n1: "one"}
print d[n2]`, "one")
	})

	t.Run("cycle below a deep path", func(t *testing.T) {
		if !inDictKeyChild(t) {
			return
		}
		build := func(leaf int64) Value {
			v := &TupleValue{Elements: []Value{NewIntValue(leaf), nil}}
			v.Elements[1] = v
			return deepValue(deepTupleShape, 200, v)
		}
		d := NewEmptyDict().
			Set(MakeDictKey(build(1)), nil, NewIntValue(10)).
			Set(MakeDictKey(build(2)), nil, NewIntValue(20))
		wantDictInt(t, d, MakeDictKey(build(1)), 10)
		wantDictInt(t, d, MakeDictKey(build(2)), 20)
	})

	t.Run("sharing does not change the key", func(t *testing.T) {
		for _, shape := range []deepShape{deepTupleShape, deepDictShape, deepStructShape} {
			build := func() Value { return deepValue(shape, 200, NewIntValue(1)) }
			shared := build()
			a := MakeDictKey(&TupleValue{Elements: []Value{shared, shared}})
			b := MakeDictKey(&TupleValue{Elements: []Value{build(), build()}})
			if a != b {
				t.Fatalf("shared and unshared equal %s values have different keys", a.Type)
			}
		}
	})
}

// Each ring function returns a cycle through n containers.
var deepRings = []struct {
	name string
	ring func(n int) Value
}{
	{"tuple", func(n int) Value {
		last := &TupleValue{Elements: []Value{nil}}
		root := deepValue(deepTupleShape, n-1, last)
		last.Elements[0] = root
		return root
	}},
	{"dict", func(n int) Value {
		// A DictValue is immutable, so a thunk closes the ring.
		var root Value
		back := NewActionThunk(func() (Value, error) { return root, nil })
		root = deepValue(deepDictShape, n, back)
		return root
	}},
	{"struct", func(n int) Value {
		last := &StructInstance{Def: deepBoxDef, Fields: map[string]Value{}}
		root := deepValue(deepStructShape, n-1, last)
		last.Fields["next"] = root
		return root
	}},
}

// Returning to an ancestor is not a further level: a ring of exactly 4096
// containers is within the limit.
func TestDictDeepKeyRingAtLimit(t *testing.T) {
	for _, c := range deepRings {
		t.Run(c.name, func(t *testing.T) {
			if !inDictKeyChild(t) {
				return
			}
			if _, err := TryMakeDictKey(c.ring(4096)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDictDeepKeyRingOverLimit(t *testing.T) {
	for _, c := range deepRings {
		t.Run(c.name, func(t *testing.T) {
			if !inDictKeyChild(t) {
				return
			}
			if _, err := TryMakeDictKey(c.ring(4097)); !errors.Is(err, ErrDictKeyTooDeep) {
				t.Fatalf("got %v, want ErrDictKeyTooDeep", err)
			}
		})
	}
}

// Making a key forces every element, so an error deep inside one is reported
// instead of being cut off with the rest of the value.
func TestDictDeepKeyLazyElementError(t *testing.T) {
	code := "d = {" + strings.Repeat("(", 150) + "1 / 0" + strings.Repeat(", 0)", 150) + ": 1}\nprint d.Len()"
	out, err := runLesCode(code)
	if err == nil {
		t.Fatalf("expected an error, got output %.100q", out)
	}
	if !strings.Contains(err.Error(), "division by zero") {
		t.Fatalf("unexpected error: %.300v", err)
	}
}

// The digests of DictKey.Key were recorded from the implementation that
// preceded the depth limit. Keys containing pointers are left out.
func TestDictDeepKeyRepresentationUnchanged(t *testing.T) {
	cycle := &TupleValue{Elements: []Value{NewIntValue(1), nil}}
	cycle.Elements[1] = cycle
	str := StringValue("k")
	cases := []struct {
		name string
		v    Value
		typ  string
		sum  string
	}{
		{"empty tuple", &TupleValue{}, "Tuple",
			"5feceb66ffc86f38d952786c6d696c79c2dbc239dd4e91b46729d73a27fb57e9"},
		{"variadic tuple", &TupleValue{Elements: []Value{NewIntValue(1), str}, IsVariadic: true}, "Tuple",
			"4b6eab47f3fcfe5796c821c939e61fd2e5283f8d48bb458d3b8f2e5bc58b33da"},
		{"scalars", &TupleValue{Elements: []Value{NewIntValue(-3), FloatValue(0.5), str, BytesValue("b"), BoolValue(true), NilValue{}}}, "Tuple",
			"3fa21841a048706660a5f37df1b28f9c57a7a43298f922583870b7ecced752be"},
		{"dict", NewEmptyDict().Set(MakeDictKey(str), str, &TupleValue{Elements: []Value{str}}), "Dict",
			"cd2d13c86ce0c843b9240ad093f53f16d3414f1b958e6da2c9e065371859790f"},
		{"cycle", cycle, "Tuple",
			"6fad79731a12058605834035bb6f9a4823b38711e527d1ee8191a61714118132"},
		{"tuple of 101 levels", deepInt(101, 1), "Tuple",
			"dae97411b1f5e1d4ce21fc11cebcbe215903166e71c39a8b30e364f07893e6b8"},
		{"dict of 101 levels", deepValue(deepDictShape, 101, NewIntValue(1)), "Dict",
			"fd43e35bf910b4df3d087f0aa7a7612f80828eb62ba37f6c678d779f5abdbad8"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k := MakeDictKey(c.v)
			sum := sha256.Sum256([]byte(k.Key))
			if got := hex.EncodeToString(sum[:]); k.Type != c.typ || got != c.sum {
				t.Fatalf("key changed: type %q, digest %s", k.Type, got)
			}
		})
	}
}

// deepFrame precedes s with its byte length, as dictionary keys do.
func deepFrame(s string) string { return fmt.Sprintf("%d:%s", len(s), s) }

// Every nested type and payload is preceded by its byte length. The expected
// keys are put together level by level, for payload lengths on both sides of
// each change in the number of digits. Each level has a second container after
// the deep one; its payload is exactly 10 bytes long.
func TestDictDeepKeyLengthPrefixes(t *testing.T) {
	check := func(n int) {
		leaf := strings.Repeat("x", n)
		var v Value = StringValue(leaf)
		typ, want := "String", leaf
		for depth := 1; depth <= 4; depth++ {
			sibling := &TupleValue{Elements: []Value{NewIntValue(10)}}
			v = &TupleValue{Elements: []Value{v, sibling}}
			typ, want = "Tuple", "0"+deepFrame(typ)+deepFrame(want)+deepFrame("Tuple")+deepFrame("0"+deepFrame("Int")+deepFrame("10"))
			if k := MakeDictKey(v); k.Type != typ || k.Key != want {
				t.Fatalf("leaf of %d bytes, %d levels: got %.80q, want %.80q", n, depth, k.Key, want)
			}
		}
	}
	for n := 0; n <= 1000; n++ {
		check(n)
	}
	for _, limit := range []int{10000, 100000} {
		for n := limit - 100; n <= limit; n++ {
			check(n)
		}
	}
}

// Long type arguments are put in place after the traversal; the key must be the
// same as if they had been written in order.
func TestDictDeepKeyLongTypeArguments(t *testing.T) {
	def := &StructDefValue{Name: "DeepGeneric", FieldOrder: []string{"v"}}
	head := deepFrame(fmt.Sprintf("%p", def)) + "2:"
	var v Value = NewIntValue(1)
	typ, want := "Int", "1"
	for n := 0; n <= 130; n++ {
		arg := strings.Repeat("x", n)
		v = &StructInstance{Def: def, TypeArgs: []string{arg, "Int"}, Fields: map[string]Value{"v": v}}
		typ, want = "Struct", "val:"+head+deepFrame(arg)+deepFrame("Int")+"1:"+deepFrame("v")+"1"+deepFrame(typ)+deepFrame(want)
		if k := MakeDictKey(v); k.Type != typ || k.Key != want {
			t.Fatalf("type argument of %d bytes: got %.80q, want %.80q", n, k.Key, want)
		}
	}

	// A specialized definition used as a key writes its type arguments too.
	long := strings.Repeat("x", 100)
	specialized := &StructDefValue{Name: def.Name, Origin: def, TypeArgs: []string{long, "Int"}}
	if k, want := MakeDictKey(specialized), head+deepFrame(long)+deepFrame("Int"); k.Key != want {
		t.Fatalf("definition: got %.80q, want %.80q", k.Key, want)
	}
}

// A field without a value is marked as absent, and the fields after it are
// still part of the key.
func TestDictDeepKeyAbsentField(t *testing.T) {
	def := &StructDefValue{Name: "DeepGap", FieldOrder: []string{"a", "b", "c"}}
	v := &StructInstance{Def: def, Fields: map[string]Value{"b": nil, "c": NewIntValue(7)}}
	want := "val:" + deepFrame(fmt.Sprintf("%p", def)) + "0:3:1:a0" + "1:b0" + "1:c1" + deepFrame("Int") + deepFrame("7")
	if k := MakeDictKey(v); k.Key != want {
		t.Fatalf("got %q, want %q", k.Key, want)
	}
}

// Go code that runs while an element is forced can change the container. As
// with a range loop, the slice of elements or field names is the one the
// traversal started with, and each of them is read when its turn comes.
func TestDictDeepKeySliceReplaced(t *testing.T) {
	num := func(n int64) Value { return NewIntValue(n) }

	// The first element of the tuple (1, 2) changes it.
	for name, c := range map[string]struct {
		change func(v *TupleValue)
		second int64
	}{
		"shortened":        {func(v *TupleValue) { v.Elements = v.Elements[:1] }, 2},
		"replaced":         {func(v *TupleValue) { v.Elements = []Value{num(3), num(4)} }, 2},
		"nil":              {func(v *TupleValue) { v.Elements = nil }, 2},
		"extended":         {func(v *TupleValue) { v.Elements = append(v.Elements, num(3)) }, 2},
		"written in place": {func(v *TupleValue) { v.Elements[1] = num(3) }, 3},
	} {
		t.Run("tuple "+name, func(t *testing.T) {
			v := &TupleValue{}
			v.Elements = []Value{NewActionThunk(func() (Value, error) { c.change(v); return num(1), nil }), num(2)}
			want := MakeDictKey(&TupleValue{Elements: []Value{num(1), num(c.second)}})
			if k := MakeDictKey(v); k != want {
				t.Fatalf("got %q, want %q", k.Key, want.Key)
			}
		})
	}

	// The field a of a struct with the fields a and b changes it.
	for name, c := range map[string]struct {
		change func(v *StructInstance)
		second string // name and value of the second field in the key
		value  int64
	}{
		"shortened":        {func(v *StructInstance) { v.Def.FieldOrder = v.Def.FieldOrder[:1] }, "b", 2},
		"replaced":         {func(v *StructInstance) { v.Def.FieldOrder = []string{"c", "d"} }, "b", 2},
		"nil":              {func(v *StructInstance) { v.Def.FieldOrder = nil }, "b", 2},
		"extended":         {func(v *StructInstance) { v.Def.FieldOrder = append(v.Def.FieldOrder, "c") }, "b", 2},
		"written in place": {func(v *StructInstance) { v.Def.FieldOrder[1] = "c" }, "c", 4},
		"definition":       {func(v *StructInstance) { v.Def = &StructDefValue{Name: "Other"} }, "b", 2},
		"value":            {func(v *StructInstance) { v.Fields["b"] = num(3) }, "b", 3},
		"field map":        {func(v *StructInstance) { v.Fields = map[string]Value{"b": num(3)} }, "b", 3},
	} {
		t.Run("struct "+name, func(t *testing.T) {
			def := &StructDefValue{Name: "DeepPair", FieldOrder: []string{"a", "b"}}
			v := &StructInstance{Def: def, Fields: map[string]Value{"b": num(2), "c": num(4)}}
			v.Fields["a"] = NewActionThunk(func() (Value, error) { c.change(v); return num(1), nil })
			field := func(name string, n int64) string {
				return deepFrame(name) + "1" + deepFrame("Int") + deepFrame(fmt.Sprint(n))
			}
			want := "val:" + deepFrame(fmt.Sprintf("%p", def)) + "0:2:" + field("a", 1) + field(c.second, c.value)
			if k := MakeDictKey(v); k.Key != want {
				t.Fatalf("got %q, want %q", k.Key, want)
			}
		})
	}
}

// Display truncation is separate from key identity and stays as it was.
func TestDictDeepKeyDisplayUnchanged(t *testing.T) {
	v := deepInt(150, 1)
	want := strings.Repeat("(", 101) + "(...)" + strings.Repeat(",)", 101)
	if got := InspectValue(v); got != want {
		t.Fatalf("Inspect changed: %q", got)
	}
	if got := v.String(); got != want {
		t.Fatalf("String changed: %q", got)
	}
}

func TestDictDeepKeyEmbeddedAndGenericStructs(t *testing.T) {
	vars := map[string]Value{"a": deepInt(200, 1), "b": deepInt(200, 2), "a2": deepInt(200, 1), "b2": deepInt(200, 2)}

	t.Run("embedded", func(t *testing.T) {
		wantLesOutput(t, vars, `struct Base:
    v: (...)

struct Outer:
    Base
    n: Int

d = {Outer(Base(a), 0): 1, Outer(Base(b), 0): 2}
print d.Len(), " ", d[Outer(Base(a2), 0)], " ", d[Outer(Base(b2), 0)]`, "2 1 2")
	})

	t.Run("generic with uninferred type arguments", func(t *testing.T) {
		wantLesOutput(t, vars, `struct Box[T]:
    v: T

def wrap(n: Int, acc):
    if n == 0:
        acc
    else:
        wrap(n - 1, Box(acc)!)!

d = {wrap(110, 1): 1, wrap(110, 2): 2, Box(a): 3, Box(b): 4}
print d.Len(), " ", d[wrap(110, 1)], " ", d[wrap(110, 2)], " ", d[Box(a2)], " ", d[Box(b2)]`, "4 1 2 3 4")
	})
}

func TestDictDeepKeyOpaqueHandleAndVariadic(t *testing.T) {
	handle := func() Value {
		return &StructInstance{Def: deepHandleDef, Fields: map[string]Value{"m": NilValue{}}}
	}
	h1, h2 := handle(), handle()
	k1 := MakeDictKey(deepValue(deepTupleShape, 200, h1))
	k2 := MakeDictKey(deepValue(deepTupleShape, 200, h2))
	d := NewEmptyDict().Set(k1, nil, NewIntValue(1)).Set(k2, nil, NewIntValue(2))
	wantDictInt(t, d, MakeDictKey(deepValue(deepTupleShape, 200, h1)), 1)
	wantDictInt(t, d, MakeDictKey(deepValue(deepTupleShape, 200, h2)), 2)

	build := func(variadic bool) Value {
		return deepValue(deepTupleShape, 200, &TupleValue{Elements: []Value{NewIntValue(1)}, IsVariadic: variadic})
	}
	d = NewEmptyDict().
		Set(MakeDictKey(build(false)), nil, NewIntValue(1)).
		Set(MakeDictKey(build(true)), nil, NewIntValue(2))
	wantDictInt(t, d, MakeDictKey(build(false)), 1)
	wantDictInt(t, d, MakeDictKey(build(true)), 2)
}

// A dict stores the keys of its keys, so their depth does not add to the depth
// of an enclosing key.
func TestDictDeepKeyNestedDictKeys(t *testing.T) {
	build := func(leaf int64) Value {
		inner := deepInt(4096, leaf)
		d := NewEmptyDict().Set(MakeDictKey(inner), inner, NewIntValue(0))
		return deepValue(deepTupleShape, 10, d)
	}
	a, b := MakeDictKey(build(1)), MakeDictKey(build(2))
	d := NewEmptyDict().Set(a, nil, NewIntValue(1)).Set(b, nil, NewIntValue(2))
	wantDictInt(t, d, MakeDictKey(build(1)), 1)
	wantDictInt(t, d, MakeDictKey(build(2)), 2)
}
