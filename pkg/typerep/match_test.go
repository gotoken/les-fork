package typerep

import "testing"

func TestNominalAssignableSubset(t *testing.T) {
	reg := NewRegistry()
	a, b, box := ID{Source: "1", Line: 1, Col: 1}, ID{Source: "2", Line: 1, Col: 1}, ID{Source: "3", Line: 1, Col: 1}
	i, s := Primitive("Int"), Primitive("String")
	A, B := Named(Key{Decl: a}), Named(Key{Decl: b})
	X := func(e Expr) Expr { return Named(Key{Decl: box}, e) }
	for _, tc := range []struct {
		name       string
		src, dst   Expr
		yes, known bool
	}{
		{"same", A, A, true, true}, {"other", A, B, false, true},
		{"generic_same", X(A), X(A), true, true}, {"generic_other", X(A), X(B), false, true},
		{"bare", X(A), Named(Key{Decl: box}), true, true}, {"union_covariant", X(A), X(Union(A, B)), true, true}, {"union_reverse", X(Union(A, B)), X(A), false, true},
		{"tuple_nested", X(Tuple(false, A, i)), X(Tuple(false, B, i)), false, true},
		{"tuple_variadic", X(Tuple(false, A, A)), X(Tuple(true, A)), true, true},
		{"dict_nested", X(Dict(s, A)), X(Dict(s, B)), false, true},
		{"unavailable", Expr{}, A, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			yes, k := NominalAssignable(reg.Resolve(tc.src, Bindings{}), reg.Resolve(tc.dst, Bindings{}))
			if yes != tc.yes || k != tc.known {
				t.Fatalf("got %v,%v want %v,%v", yes, k, tc.yes, tc.known)
			}
		})
	}
	if yes, k := NominalOverlap(reg.Resolve(Union(A, B), Bindings{}), reg.Resolve(A, Bindings{})); !yes || !k {
		t.Fatal("union should overlap")
	}
	if yes, k := NominalOverlap(reg.Resolve(A, Bindings{}), reg.Resolve(B, Bindings{})); yes || !k {
		t.Fatal("distinct nominal types must not overlap")
	}
}
