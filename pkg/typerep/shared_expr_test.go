package typerep

import "testing"

// An open expression can share its parts. Resolving it must not expand them,
// so the test counts allocations.
func TestResolveSharedExpr(t *testing.T) {
	const levels, limit = 18, 500
	id := ID{Source: "s", Line: 1, Col: 1}
	kinds := map[string]func(Expr) Expr{
		"tuple": func(e Expr) Expr { return Tuple(false, e, e) },
		// Both members resolve to the same type, so the union is that type.
		"union": func(e Expr) Expr { return Union(e, e) },
	}
	for name, wrap := range kinds {
		r := NewRegistry()
		e := Param(id)
		for i := 0; i < levels; i++ {
			e = wrap(e)
		}
		for _, prim := range []string{"Int", "String", "Int"} {
			leaf := r.Resolve(Primitive(prim), Bindings{})
			want := leaf
			for i := 0; i < levels; i++ {
				want = r.Resolve(wrap(Concrete(want)), Bindings{})
			}
			b := Bindings{}.Extend([]ID{id}, []Rep{leaf})
			var got Rep
			n := testing.AllocsPerRun(1, func() { got = r.Resolve(e, b) })
			if n > limit {
				t.Errorf("%s of %s: %.0f allocations, want at most %d", name, prim, n, limit)
			}
			if got != want {
				t.Errorf("%s of %s: wrong representation", name, prim)
			}
		}
	}
}
