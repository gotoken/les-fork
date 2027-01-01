package types

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A type whose parts are shared is exponentially larger than its
// representation. The functions below must follow the representation.

var sharedPair = &StructType{Name: "P", TypeParams: []TypeParamDef{{Name: "A"}, {Name: "B"}}}

var sharedKinds = map[string]func(Type) Type{
	"tuple": func(x Type) Type { return &TupleType{Elems: []Type{x, x}} },
	"dict":  func(x Type) Type { return &DictType{Key: x, Value: x} },
	"func":  func(x Type) Type { return &FuncType{Arg: &TupleType{Elems: []Type{x}}, Ret: x} },
	"block": func(x Type) Type { return &FuncType{Arg: &TupleType{}, BlockParam: x, Ret: x} },
	"union": func(x Type) Type {
		return &UnionType{Members: []Type{
			&TupleType{Elems: []Type{x, TypeInt}},
			&TupleType{Elems: []Type{x, TypeString}},
		}}
	},
	"struct": func(x Type) Type {
		return &StructType{Name: "P", TypeParams: sharedPair.TypeParams, GenericOrigin: sharedPair, TypeArgs: []Type{x, x}}
	},
	"interface": func(x Type) Type { return &InterfaceType{Name: "J", TypeArgs: []Type{x, x}} },
}

func sharedChain(kind string, leaf Type, levels int) Type {
	for i := 0; i < levels; i++ {
		leaf = sharedKinds[kind](leaf)
	}
	return leaf
}

// inChild runs walk in a child process, since a walk of the expanded type
// would never finish.
func inChild(t *testing.T, walk func()) {
	if os.Getenv("LES_SHARED_TYPES_CHILD") == t.Name() {
		walk()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "LES_SHARED_TYPES_CHILD="+t.Name())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child process: %v\n%.2000s", err, out)
	}
}

const sharedLevels = 64

func TestSharedTypesEquals(t *testing.T) {
	inChild(t, func() {
		for kind := range sharedKinds {
			a := sharedChain(kind, TypeInt, sharedLevels)
			if !a.Equals(a) || !a.Equals(sharedChain(kind, TypeInt, sharedLevels)) {
				t.Errorf("%s: a type differs from its copy", kind)
			}
			if a.Equals(sharedChain(kind, TypeString, sharedLevels)) {
				t.Errorf("%s: types with different leaves are equal", kind)
			}
		}
	})
}

func TestSharedTypesContains(t *testing.T) {
	inChild(t, func() {
		for kind := range sharedKinds {
			x := sharedChain(kind, TypeInt, sharedLevels)
			if ContainsSelfOrParam(x) {
				t.Errorf("%s: ContainsSelfOrParam is true", kind)
			}
			// containsUnknown does not look into structs and interfaces.
			if containsUnknown(x) {
				t.Errorf("%s: containsUnknown is true", kind)
			}
		}
	})
}

func TestSharedTypesUnify(t *testing.T) {
	inChild(t, func() {
		param := &TypeParamType{Name: "T"}
		for kind := range sharedKinds {
			bindings := map[string]Type{}
			unifyTypeParams(sharedChain(kind, param, sharedLevels), sharedChain(kind, TypeInt, sharedLevels), bindings)
			if bindings["T"] != TypeInt {
				t.Errorf("%s: T = %v, want Int", kind, bindings["T"])
			}
		}

		// With two leaf types, later visits find them already bound. Only a
		// binding that gains members may make pairs be visited again.
		bindings := map[string]Type{}
		leaves := &TupleType{Elems: []Type{TypeInt, TypeString}}
		unifyTypeParams(sharedChain("tuple", param, sharedLevels), sharedChain("tuple", leaves, sharedLevels-1), bindings)
		if got := fmt.Sprint(bindings["T"]); got != "Int | String" {
			t.Errorf("two leaves: T = %s, want Int | String", got)
		}
	})
}

// Substitute and ReplaceType allocate as they walk, so the tests count
// allocations at a depth that a walk of the expanded type can still finish.
// Structs and interfaces are left out of Substitute: instantiating them writes
// the text of their arguments, which is still expanded.
func TestSharedTypesRewrite(t *testing.T) {
	const levels, limit = 14, 5000
	param := &TypeParamType{Name: "T"}
	absent := &TypeParamType{Name: "Absent"}
	for kind := range sharedKinds {
		x := sharedChain(kind, param, levels)
		var got Type
		n := testing.AllocsPerRun(1, func() { got = ReplaceType(x, absent, TypeInt) })
		if n > limit || got != x {
			t.Errorf("%s: ReplaceType of nothing: %.0f allocations, unchanged = %v", kind, n, got == x)
		}
		if kind == "struct" || kind == "interface" {
			continue
		}
		want := sharedChain(kind, TypeInt, levels)
		for name, rewrite := range map[string]func() Type{
			"Substitute":  func() Type { return Substitute(x, map[string]Type{"T": TypeInt}) },
			"ReplaceType": func() Type { return ReplaceType(x, param, TypeInt) },
		} {
			n := testing.AllocsPerRun(1, func() { got = rewrite() })
			if n > limit {
				t.Errorf("%s: %s: %.0f allocations, want at most %d", kind, name, n, limit)
			} else if !got.Equals(want) {
				t.Errorf("%s: %s: wrong result", kind, name)
			}
		}
	}
}

// A pair of types can bind more when it is unified again after the bindings
// have changed, because function types with unknown parts compare loosely. The
// repeated element comes after enough results for the walk to be recording.
func TestSharedTypesUnifyAfterBindingChange(t *testing.T) {
	var code strings.Builder
	code.WriteString(`
def k(c: Bool):
  if c: return true
  |x|: 1
def first[T](xs: (T, ...)) -> T: xs[0]
a = k(true)
m1 = |x: Int|: 1
m2 = |x: String|: 1
p0 = (m1, m1)
`)
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&code, "p%d = (...p%d, ...p%d)\n", i, i-1, i-1)
	}
	code.WriteString(`t = (...p9, m2, a, "s", a)
r = first(t)
`)
	if _, err := inferCallTest(t, code.String()); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// The bindings can change during the visit of a pair, which then has to be
// visited again: here between the two elements of one (T, T).
func TestSharedTypesUnifyChangeDuringVisit(t *testing.T) {
	param := &TypeParamType{Name: "T"}
	fn := func(a Type) Type { return &FuncType{Arg: &TupleType{Elems: []Type{a}}, Ret: TypeInt} }
	pattern := &TupleType{Elems: []Type{param, param}}
	value := &TupleType{Elems: []Type{NewUnionType(TypeBool, fn(TypeUnknown)), TypeString}}
	params, args := &TupleType{}, &TupleType{}
	add := func(p, a Type) {
		params.Elems = append(params.Elems, p)
		args.Elems = append(args.Elems, a)
	}
	// enough results for the walk to be recording
	for i := 0; i < 1100; i++ {
		add(param, fn(TypeInt))
	}
	add(param, fn(TypeString))
	add(pattern, value)
	add(pattern, value)
	bindings := map[string]Type{}
	unifyTypeParams(params, args, bindings)
	want := "(Int) -> Int | (String) -> Int | String | Bool"
	if got := fmt.Sprint(bindings["T"]); got != want {
		t.Errorf("T = %s, want %s", got, want)
	}
}

// A type parameter of a function type hides the binding of the same name, so
// its constraint and default cannot take results recorded outside.
func TestSubstituteShadowedAfterManyParts(t *testing.T) {
	param := &TypeParamType{Name: "T"}
	part := &TupleType{Elems: []Type{param}}
	var elems []Type
	for i := 0; i < 2000; i++ {
		elems = append(elems, &TupleType{Elems: []Type{param}})
	}
	f := &FuncType{
		TypeParams: []TypeParamDef{{Name: "T", Constraint: part, Default: part}},
		Arg:        &TupleType{},
		Ret:        part,
	}
	elems = append(elems, part, f)
	got := Substitute(&TupleType{Elems: elems}, map[string]Type{"T": TypeInt}).(*TupleType)
	g := got.Elems[len(got.Elems)-1].(*FuncType)
	for name, x := range map[string]Type{"constraint": g.TypeParams[0].Constraint, "default": g.TypeParams[0].Default} {
		if x.String() != part.String() {
			t.Errorf("%s = %s, want %s", name, x, part)
		}
	}
	if want := (&TupleType{Elems: []Type{TypeInt}}); !g.Ret.Equals(want) {
		t.Errorf("result type = %s, want %s", g.Ret, want)
	}
}

// Callers set TypeArgs on the function type that Substitute returns.
func TestSubstituteReturnsNewFuncType(t *testing.T) {
	f := sharedChain("func", TypeInt, 2).(*FuncType)
	if got := Substitute(f, map[string]Type{"T": TypeInt}); got == Type(f) {
		t.Error("Substitute returned its argument")
	}
}
