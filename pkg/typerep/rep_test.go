package typerep

import "testing"

func TestEvidenceBindings(t *testing.T) {
	reg := NewRegistry()
	a, b := ID{Source: "1", Line: 1, Col: 1}, ID{Source: "1", Line: 2, Col: 1}
	d := ID{Source: "1", Line: 3, Col: 1}
	i, s := reg.Resolve(Primitive("Int"), Bindings{}), reg.Resolve(Primitive("String"), Bindings{})
	outer := Bindings{}.Extend([]ID{a}, []Rep{i})
	inner := outer.Extend([]ID{b}, []Rep{s})
	if reg.Resolve(Param(a), inner) != i || reg.Resolve(Param(b), inner) != s {
		t.Fatal("capture")
	}
	if Identical(Rep{}, Rep{}) {
		t.Fatal("missing evidence is not a type")
	}
	if reg.Resolve(Param(a), outer.Extend([]ID{a}, nil)).Known() {
		t.Fatal("missing recursive binding must mask parent")
	}
	if !Identical(reg.Resolve(Named(Key{Decl: d}, Param(a)), outer), reg.Resolve(Named(Key{Decl: d}, Concrete(i)), Bindings{})) {
		t.Fatal("dynamic and static construction differ")
	}
	if reg.Resolve(Named(Key{Decl: d}, Param(a)), outer) == reg.Resolve(Named(Key{Decl: d}, Param(b)), inner) {
		t.Fatal("different instantiations equal")
	}
	if reg.Resolve(Dict(Primitive("String"), Param(b)), outer).Known() {
		t.Fatal("partial type is not concrete")
	}
	if reg.Resolve(Union(Primitive("String"), Primitive("Int")), outer) != reg.Resolve(Union(Primitive("Int"), Primitive("String")), outer) {
		t.Fatal("union order")
	}
}

func TestRegistrySharesStructureAndRejectsForeignEvidence(t *testing.T) {
	r, other := NewRegistry(), NewRegistry()
	d := ID{Source: "module", Line: 2, Col: 1}
	i := r.Resolve(Primitive("Int"), Bindings{})
	box := r.Resolve(Named(Key{Decl: d}, Primitive("Int")), Bindings{})
	if box != r.NamedRep(Key{Decl: d}, []Rep{i}) || box.n.args[0] != i {
		t.Fatal("no sharing")
	}
	args := []Rep{i}
	same := r.NamedRep(Key{Decl: d}, args)
	args[0] = r.Resolve(Primitive("String"), Bindings{})
	if same != box || same.n.args[0] != i {
		t.Fatal("mutating caller slice changed descriptor")
	}
	foreign := other.Resolve(Primitive("Int"), Bindings{})
	if r.NamedRep(Key{Decl: d}, []Rep{foreign}).Known() || r.Resolve(Concrete(foreign), Bindings{}).Known() {
		t.Fatal("foreign evidence accepted")
	}
	if _, known := NominalAssignable(i, foreign); known {
		t.Fatal("foreign evidence should be unknown")
	}
}

func TestDeferredTypeUsesCapturedBindingAndResolvesOnce(t *testing.T) {
	r := NewRegistry()
	id, box := ID{Source: "source", Line: 1, Col: 1}, ID{Source: "source", Line: 2, Col: 1}
	i, s := r.Resolve(Primitive("Int"), Bindings{}), r.Resolve(Primitive("String"), Bindings{})
	original := Bindings{}.Extend([]ID{id}, []Rep{i})
	expr := r.Prepare(Named(Key{Decl: box}, Param(id)))
	before := r.next
	d := r.Defer(expr, original)
	changed := original.Extend([]ID{id}, []Rep{s})
	if r.next != before {
		t.Fatal("defer resolved an open type")
	}
	got := d.Resolve()
	if !got.Known() || got.n.args[0] != i || r.next != before+1 {
		t.Fatal("incorrect delayed specialization")
	}
	if got != d.Resolve() || r.next != before+1 || d.bindings.frame != nil {
		t.Fatal("not memoized or retained bindings")
	}
	different := r.Defer(expr, changed)
	if got == different.Resolve() {
		t.Fatal("shadowed bindings coalesced")
	}
	closed := r.Defer(r.Prepare(Primitive("Int")), original)
	if closed.bindings.frame != nil || closed.expr.n.registry != nil || closed.Resolve() != i {
		t.Fatal("closed type retained frame")
	}
	missing := r.Defer(expr, Bindings{})
	if missing.Resolve().Known() || missing.expr.n != nil {
		t.Fatal("missing result was not memoized")
	}
}
