package types

import (
	"les/pkg/ast"
	"les/pkg/typeid"
	"testing"
)

func TestLexicalStructIdentity(t *testing.T) {
	inf := wantIdentityOK(t, nil, `def f():
    struct Local:
        val: Int
    Local(val: 1)
def g():
    struct Local:
        val: Int
    Local(val: 2)
`)
	var found []*StructType
	for stmt, ty := range inf.StmtTypes {
		if _, ok := stmt.(*ast.StructDef); ok {
			found = append(found, ty.(*StructType))
		}
	}
	if len(found) != 2 || !found[0].DeclID.Valid() || !found[1].DeclID.Valid() {
		t.Fatalf("missing declarations: %v", found)
	}
	if found[0].DeclID == found[1].DeclID || found[0].Equals(found[1]) == typeid.LexicalIdentity || IsAssignableTo(found[0], found[1]) == typeid.LexicalIdentity {
		t.Fatal("incorrect declaration provenance or semantic identity")
	}
}

func TestInstantiationUsesLexicalDeclarationID(t *testing.T) {
	a := &StructType{Name: "Local", DeclModule: "example", DeclID: typeid.ID{Source: "example", Line: 1, Col: 1}}
	b := &StructType{Name: "Local", DeclModule: "example", DeclID: typeid.ID{Source: "example", Line: 2, Col: 1}}
	box := &StructType{Name: "Box", TypeParams: []TypeParamDef{{Name: "T"}}}
	x, y := InstantiateStruct(box, []Type{a}), InstantiateStruct(box, []Type{b})
	if x == y || x.Equals(y) == typeid.LexicalIdentity || y.TypeArgs[0] != b {
		t.Fatal("instantiation cache merged distinct lexical declarations")
	}
}

func TestInstantiationRetainsParameterOrigin(t *testing.T) {
	a := &TypeParamType{Name: "T", ParamID: typeid.ID{Source: "example", Line: 1, Col: 1}}
	b := &TypeParamType{Name: "T", ParamID: typeid.ID{Source: "example", Line: 2, Col: 1}}
	box := &StructType{Name: "Box", TypeParams: []TypeParamDef{{Name: "T"}}}
	x, y := InstantiateStruct(box, []Type{a}), InstantiateStruct(box, []Type{b})
	if x == y || x.TypeArgs[0] != a || y.TypeArgs[0] != b {
		t.Fatal("instantiation cache lost parameter origin")
	}
	if !a.Equals(b) {
		t.Fatal("this change must not change parameter equality")
	}
}
