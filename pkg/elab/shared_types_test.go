package elab

import (
	"testing"

	"les/pkg/ast"
	"les/pkg/typeid"
	"les/pkg/types"
)

// A type whose parts are shared is exponentially larger than its
// representation. Elaboration must follow the representation, so the tests
// count allocations: a walk of the expanded type needs millions of them.
func TestElaborateSharedTypes(t *testing.T) {
	const levels, limit = 18, 2000
	param := &types.TypeParamType{Name: "T", ParamID: typeid.ID{Source: "s", Line: 1, Col: 1}}
	pair := &types.StructType{Name: "P", DeclID: typeid.ID{Source: "s", Line: 2, Col: 1}, TypeParams: make([]types.TypeParamDef, 2)}
	kinds := map[string]func(types.Type) types.Type{
		"tuple": func(x types.Type) types.Type { return &types.TupleType{Elems: []types.Type{x, x}} },
		"dict":  func(x types.Type) types.Type { return &types.DictType{Key: x, Value: x} },
		"union": func(x types.Type) types.Type {
			return &types.UnionType{Members: []types.Type{
				&types.TupleType{Elems: []types.Type{x, types.TypeInt}},
				&types.TupleType{Elems: []types.Type{x, types.TypeString}},
			}}
		},
		"struct": func(x types.Type) types.Type {
			return &types.StructType{Name: "P", DeclID: pair.DeclID, GenericOrigin: pair, TypeArgs: []types.Type{x, x}}
		},
	}
	for name, wrap := range kinds {
		for _, leaf := range []types.Type{types.TypeInt, param} {
			x := leaf
			for i := 0; i < levels; i++ {
				x = wrap(x)
			}
			inf := types.NewInferencer()
			e := &ast.Identifier{}
			inf.ExprTypes[e] = x
			var info *Info
			n := testing.AllocsPerRun(1, func() { info = Elaborate(inf) })
			if n > limit {
				t.Errorf("%s of %s: %.0f allocations, want at most %d", name, leaf, n, limit)
			}
			if !info.exprs[e].Available() {
				t.Errorf("%s of %s: no evidence", name, leaf)
			}
		}
	}
}

// A cyclic type has no representation, and neither has a type that contains it,
// in whatever order the types are met.
func TestElaborateCyclicSharedTypes(t *testing.T) {
	cycle := &types.TupleType{Elems: []types.Type{types.TypeInt, nil}}
	back := &types.TupleType{Elems: []types.Type{cycle}}
	cycle.Elems[1] = back
	shared := &types.TupleType{Elems: []types.Type{types.TypeInt}}
	without := []types.Type{shared, &types.TupleType{Elems: []types.Type{shared, shared}}}
	with := []types.Type{cycle, back,
		&types.TupleType{Elems: []types.Type{shared, back}},
		&types.DictType{Key: shared, Value: cycle}}

	// The order of the walk follows a map, so repeat it.
	for i := 0; i < 50; i++ {
		inf := types.NewInferencer()
		ids := map[*ast.Identifier]bool{}
		for _, x := range without {
			e := &ast.Identifier{}
			inf.ExprTypes[e], ids[e] = x, true
		}
		for _, x := range with {
			e := &ast.Identifier{}
			inf.ExprTypes[e], ids[e] = x, false
		}
		info := Elaborate(inf)
		for e, want := range ids {
			if got := info.exprs[e].Available(); got != want {
				t.Fatalf("available = %v, want %v", got, want)
			}
		}
	}
}
