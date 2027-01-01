package eval

import (
	"testing"

	"les/pkg/ast"
	"les/pkg/types"
)

// pendingStruct returns S[S[Int]] as a method of S[Int] declares it: an instance
// whose members are not filled yet.
func pendingStruct(t *testing.T) *types.StructType {
	t.Helper()
	param := &types.TypeParamType{Name: "T"}
	s := &types.StructType{
		Name:       "S",
		TypeParams: []types.TypeParamDef{{Name: "T"}},
		Fields:     map[string]types.Type{"v": param},
		FieldOrder: []string{"v"},
		Methods: map[string]*types.FuncType{
			"init": {Arg: &types.TupleType{Elems: []types.Type{types.TypeInt}}, MinArity: 1, MaxArity: 1, Ret: types.TypeNil},
			"get":  {Arg: &types.TupleType{}, Ret: param},
		},
	}
	of := func(arg types.Type) *types.StructType { return types.InstantiateStruct(s, []types.Type{arg}) }
	s.Methods["cp"] = &types.FuncType{Arg: &types.TupleType{}, Ret: of(of(param))}
	s.ClearInstCache()
	pending := of(types.TypeInt).Methods["cp"].Ret.(*types.StructType)
	if len(pending.Fields) != 0 {
		t.Fatalf("%s is already expanded", pending)
	}
	return pending
}

// The evaluator must expand an instance before reading its members.
func TestEvaluatorExpandsStructInstances(t *testing.T) {
	instance := func() *StructInstance {
		return &StructInstance{
			Def:    &StructDefValue{Name: "S", TypeParams: []ast.TypeParam{{Name: "T"}}, StructType: pendingStruct(t)},
			Fields: map[string]Value{"v": NewIntValue(1)},
			// Known, so that binding a method does not infer them from the fields.
			TypeArgs: []string{"Int"},
		}
	}
	method := &ast.FuncDef{Name: "get"}

	def := &StructDefValue{Name: "S", StructType: pendingStruct(t)}
	if got, want := typeNameWithDepth(def, 0, nil), "(Int) -> Nil"; got != want {
		t.Errorf("type of the definition: got %q, want %q", got, want)
	}
	if instance().bindMethod(method).FuncType == nil {
		t.Error("bound method has no type")
	}
	dispatcher := instance().makeDispatcher("get", []*ast.FuncDef{method, method})
	if dispatcher.(*BuiltinFunc).FuncType == nil {
		t.Error("overloaded method has no type")
	}
	def = &StructDefValue{Name: "S", StructType: pendingStruct(t)}
	if !checkValueMatchesTypeObserved(def, "(Int) -> Nil", nil) {
		t.Error("the definition does not match its init signature")
	}
}
