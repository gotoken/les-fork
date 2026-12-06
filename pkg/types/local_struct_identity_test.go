package types

import (
	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typeid"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalStructIdentity(t *testing.T) {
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
	if found[0].DeclID == found[1].DeclID || found[0].Equals(found[1]) || IsAssignableTo(found[0], found[1]) {
		t.Fatal("incorrect declaration provenance or semantic identity")
	}
}

func TestInstantiationUsesLexicalDeclarationID(t *testing.T) {
	a := &StructType{Name: "Local", DeclModule: "example", DeclID: typeid.ID{Source: "example", Line: 1, Col: 1}}
	b := &StructType{Name: "Local", DeclModule: "example", DeclID: typeid.ID{Source: "example", Line: 2, Col: 1}}
	box := &StructType{Name: "Box", TypeParams: []TypeParamDef{{Name: "T"}}}
	x, y := InstantiateStruct(box, []Type{a}), InstantiateStruct(box, []Type{b})
	if x == y || x.Equals(y) || y.TypeArgs[0] != b {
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

func TestLocalIdentityDiagnosticIncludesFile(t *testing.T) {
	const source = `def f():
    struct L:
        x: Int
    L(x: 1)
def g():
    struct L:
        x: Int
    L(x: 2)
a = f()
a = g()
`
	filename := filepath.Join("scripts", "locals.les")
	var first string
	for range 2 {
		t.Chdir(t.TempDir())
		p := parser.NewParser(lexer.NewLexer(source))
		p.SetFilename(filename)
		prog := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		inf := NewInferencer()
		inf.SetDeclarationSource(filename, "", []byte(source))
		err := inf.InferProgram(prog)
		if err == nil || !strings.HasPrefix(err.Error(), filename+":") ||
			!strings.Contains(err.Error(), "declared at "+filename+":2:5") ||
			!strings.Contains(err.Error(), "declared at "+filename+":6:5") ||
			strings.Contains(err.Error(), canonicalModulePath(filename)) {
			t.Fatalf("expected both declaration sites using the diagnostic filename, got %v", err)
		}
		if first != "" && err.Error() != first {
			t.Fatalf("diagnostic changed with working directory: %q vs %q", first, err.Error())
		}
		first = err.Error()
	}
}

func TestInstantiatedStructRetainsDiagnosticFilename(t *testing.T) {
	origin := &StructType{Name: "Box", DeclFilename: "module.les", TypeParams: []TypeParamDef{{Name: "T"}}}
	inst := InstantiateStruct(origin, []Type{TypeInt})
	if inst.DeclFilename != origin.DeclFilename {
		t.Fatalf("lost declaration filename: %q", inst.DeclFilename)
	}
}
