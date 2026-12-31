package types

import (
	"fmt"
	"testing"
)

// Les has no forward references, so interfaces that name each other are built
// here directly.

func testMethod(ret Type) *FuncType {
	return &FuncType{Arg: &TupleType{}, Ret: ret}
}

func testInterface(name string) *InterfaceType {
	return &InterfaceType{Name: name, Methods: map[string]*FuncType{}}
}

func testStruct(name string) *StructType {
	return &StructType{Name: name, DeclModule: "m", Methods: map[string]*FuncType{}, Fields: map[string]Type{}}
}

func TestConformanceMutualInterfaces(t *testing.T) {
	a, b := testInterface("A"), testInterface("B")
	a.Methods["F"] = testMethod(b)
	b.Methods["F"] = testMethod(a)
	s := testStruct("S")
	s.Methods["F"] = testMethod(s)
	if !IsAssignableTo(s, a) || !IsAssignableTo(a, b) {
		t.Fatal("conforming types rejected")
	}
	b.Methods["G"] = testMethod(TypeInt)
	if IsAssignableTo(s, a) || IsAssignableTo(a, b) {
		t.Fatal("missing method one level down accepted")
	}
}

// A pair that held only under an assumption which then failed must be checked
// again.
func TestConformanceFailedAssumption(t *testing.T) {
	a, b, root := testInterface("A"), testInterface("B"), testInterface("Root")
	a.Methods["F"] = testMethod(b)
	a.Methods["G"] = testMethod(TypeString)
	b.Methods["F"] = testMethod(a)
	root.Methods["Get"] = testMethod(NewUnionType(a, b))
	s, r := testStruct("S"), testStruct("R")
	s.Methods["F"] = testMethod(s)
	s.Methods["G"] = testMethod(TypeInt)
	r.Methods["Get"] = testMethod(s)
	// The order in which the methods of A are checked varies.
	for range 100 {
		if IsAssignableTo(r, root) {
			t.Fatal("S accepted as A | B")
		}
	}
}

func TestConformanceSameName(t *testing.T) {
	first, second, root := testInterface("I"), testInterface("I"), testInterface("Root")
	first.Methods["F"] = testMethod(first)
	second.Methods["G"] = testMethod(second)
	root.Methods["X"] = testMethod(first)
	root.Methods["Y"] = testMethod(second)
	s, r := testStruct("S"), testStruct("R")
	s.Methods["F"] = testMethod(s)
	r.Methods["X"] = testMethod(s)
	r.Methods["Y"] = testMethod(s)
	for range 100 {
		if IsAssignableTo(r, root) {
			t.Fatal("interfaces that share a name were confused")
		}
	}
}

// Every interface refers to every other one: without remembering results the
// number of checks would be exponential.
func TestConformanceManyInterfaces(t *testing.T) {
	const n = 12
	ifaces := make([]*InterfaceType, n)
	structs := make([]*StructType, n)
	for i := range n {
		ifaces[i] = testInterface(fmt.Sprint("I", i))
		structs[i] = testStruct(fmt.Sprint("S", i))
	}
	for i := range n {
		for j := range n {
			m := fmt.Sprint("M", j)
			ifaces[i].Methods[m] = testMethod(ifaces[j])
			structs[i].Methods[m] = testMethod(structs[j])
		}
	}
	if !IsAssignableTo(structs[0], ifaces[0]) {
		t.Fatal("conforming struct rejected")
	}
	structs[n-1].Methods["M3"] = testMethod(TypeInt)
	if IsAssignableTo(structs[0], ifaces[0]) {
		t.Fatal("non-conforming struct accepted")
	}
}
