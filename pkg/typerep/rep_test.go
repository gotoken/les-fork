package typerep

import "testing"

func TestEvidenceBindings(t *testing.T) {
	a, b := ID{1, 1, 1}, ID{1, 2, 1}
	d := ID{1, 3, 1}
	i, s := Resolve(Primitive("Int"), Bindings{}), Resolve(Primitive("String"), Bindings{})
	outer := Bindings{}.Extend([]ID{a}, []Rep{i})
	inner := outer.Extend([]ID{b}, []Rep{s})
	if Resolve(Param(a), inner) != i || Resolve(Param(b), inner) != s {
		t.Fatal("capture")
	}
	if Identical(Rep{}, Rep{}) {
		t.Fatal("missing evidence is not a type")
	}
	if Resolve(Param(a), outer.Extend([]ID{a}, nil)).Known() {
		t.Fatal("missing recursive binding must mask parent")
	}
	if !Identical(Resolve(Named(d, Param(a)), outer), Resolve(Named(d, Concrete(i)), Bindings{})) {
		t.Fatal("dynamic and static construction differ")
	}
	if Resolve(Named(d, Param(a)), outer) == Resolve(Named(d, Param(b)), inner) {
		t.Fatal("different instantiations equal")
	}
	if Resolve(Dict(Primitive("String"), Param(b)), outer).Known() {
		t.Fatal("partial type is not concrete")
	}
	if Resolve(Union(Primitive("String"), Primitive("Int")), outer) != Resolve(Union(Primitive("Int"), Primitive("String")), outer) {
		t.Fatal("union order")
	}
}
