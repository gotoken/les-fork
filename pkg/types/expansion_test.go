package types

import (
	"strings"
	"testing"
)

func TestLookupMemberExpandsEmbeddedInstances(t *testing.T) {
	param := &TypeParamType{Name: "T"}
	s := &StructType{
		Name:       "S",
		TypeParams: []TypeParamDef{{Name: "T"}},
		Fields:     map[string]Type{"v": param},
		Methods:    map[string]*FuncType{},
	}
	of := func(arg Type) *StructType { return InstantiateStruct(s, []Type{arg}) }
	s.Methods["cp"] = &FuncType{Arg: &TupleType{}, Ret: of(of(param))}
	s.ClearInstCache()

	// S[S[Int]], as the method of S[Int] declares it, is not filled yet.
	pending := of(TypeInt).Methods["cp"].Ret.(*StructType)
	if len(pending.Fields) != 0 {
		t.Fatalf("%s is already expanded", pending)
	}
	outer := &StructType{Name: "E", Embedded: []*StructType{pending}}
	got, err := outer.LookupMember("v")
	if err != nil || got.String() != "S[Int]" {
		t.Fatalf("promoted field: got %v, %v; want S[Int]", got, err)
	}
}

func TestExpandRefreshesFieldOrder(t *testing.T) {
	param := &TypeParamType{Name: "T"}
	s := &StructType{
		Name:       "S",
		TypeParams: []TypeParamDef{{Name: "T"}},
		Fields:     map[string]Type{"a": param},
		FieldOrder: []string{"a"},
		Methods:    map[string]*FuncType{},
	}
	of := func(arg Type) *StructType { return InstantiateStruct(s, []Type{arg}) }
	s.Methods["cp"] = &FuncType{Arg: &TupleType{}, Ret: of(of(param))}
	s.ClearInstCache()
	// Made while the declaration has one field, filled after it has two.
	pending := of(TypeInt).Methods["cp"].Ret.(*StructType)
	s.Fields["b"] = TypeInt
	s.FieldOrder = append(s.FieldOrder, "b")
	pending.Expand()
	if got := strings.Join(pending.FieldOrder, " "); got != "a b" {
		t.Fatalf("field order: got %q, want %q", got, "a b")
	}
}
