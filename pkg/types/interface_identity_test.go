package types

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func checkSource(inf *Inferencer, src string) error {
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return fmt.Errorf("syntax: %v", p.Errors())
	}
	return inf.InferProgram(prog)
}

// indexableOf declares an interface I with the method name and reads an I from
// an Indexable.
func indexableOf(method string) string {
	return fmt.Sprintf(`interface I:
    %[1]s(): Int
def f(d: Indexable[Int, I]) -> Int: d[0].%[1]s()
`, method)
}

func TestSameNamedInterfacesInSuccessivePrograms(t *testing.T) {
	for _, m := range []string{"A", "B", "A"} {
		if err := checkSource(NewInferencer(), indexableOf(m)); err != nil {
			t.Errorf("method %s: %v", m, err)
		}
	}
	if err := checkSource(NewInferencer(), strings.Replace(indexableOf("B"), "B():", "C():", 1)); err == nil {
		t.Error("method missing from I was accepted")
	}
}

func TestSameNamedInterfacesInConcurrentPrograms(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			src := indexableOf(string(rune('A'+i%4))) + `def less[T: Comparable](x: T, y: T) -> Bool: x < y
def sum[T: Numeric](x: T, y: T) -> T: x
def same[T: Equatable](x: T, y: T) -> Bool: x == y
less(1, 2)
sum(1, 2)
same("a", "b")
`
			if err := checkSource(NewInferencer(), src); err != nil {
				t.Error(err)
			}
			if _, err := ParseTypeAnnot("Comparable[Int]"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

// A module read again after another module changed has the same source, but its
// types may differ.
func TestBuiltinInterfaceOfReloadedModule(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("m.les", "import n\nstruct S:\n    v: n::T\ndef F(d: Indexable[Int, S]) -> Int: d[0].v.M()\n")
	for _, ret := range []string{"String", "Int"} {
		write("n.les", fmt.Sprintf("interface T:\n    M(): %s\n", ret))
		inf := NewInferencer()
		inf.SetModuleLoader(NewFileModuleLoader(dir).Load)
		err := checkSource(inf, "import m\n")
		if (err == nil) != (ret == "Int") {
			t.Errorf("M(): %s: %v", ret, err)
		}
	}
}

func TestInterfaceInstancesAreShared(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte("interface I:\n    A(): Int\nstruct Box[T]:\n    v: T\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inf := NewInferencer()
	inf.SetModuleLoader(NewFileModuleLoader(dir).Load)
	if err := checkSource(inf, "import m\nimport m as n\ninterface I:\n    B(): Int\n"); err != nil {
		t.Fatal(err)
	}
	parse := func(annot string) Type {
		typ, err := inf.ParseTypeAnnot(annot)
		if err != nil {
			t.Fatal(err)
		}
		return typ
	}
	for _, format := range []string{
		"m::Box[%s]", "m::Box[(Int, %s)]", "m::Box[(%s, ...)]", "m::Box[{String: %s}]", "m::Box[(%s) -> Int]",
		"m::Box[() -> %s]", "m::Box[%s | Nil]", "m::Box[m::Box[%s]]", "Indexable[Int, %s]", "Comparable[%s]",
		"m::Box[Indexable[Int, %s]]",
	} {
		own, imported, alias := parse(fmt.Sprintf(format, "I")), parse(fmt.Sprintf(format, "m::I")), parse(fmt.Sprintf(format, "n::I"))
		if own == imported {
			t.Errorf("%s: one instance for two declarations", format)
		}
		if imported != alias || own != parse(fmt.Sprintf(format, "I")) {
			t.Errorf("%s: two instances for one declaration", format)
		}
		if want := fmt.Sprintf(strings.ReplaceAll(format, "m::", ""), "I"); own.String() != want || imported.String() != want {
			t.Errorf("displayed as %s and %s, want %s", own, imported, want)
		}
	}
}

// A specialised copy has other method types than its original.
func TestSpecialisedInterfaceCopyIsDistinct(t *testing.T) {
	inf := NewInferencer()
	src := `struct S:
    v: Int
struct Box[T]:
    v: T
interface I:
    M(): S
interface G[T]:
    M(): S
    N(): T
interface R:
    M(): Self
interface Q[T]:
    M(): Self
    N(): T
`
	if err := checkSource(inf, src); err != nil {
		t.Fatal(err)
	}
	lookup := func(name string) Type {
		typ, _ := inf.Scope().Lookup(name)
		return typ
	}
	iface := func(name string) *InterfaceType { return lookup(name).(*InterfaceType) }
	s, box := lookup("S"), lookup("Box").(*StructType)
	replaced := func(i *InterfaceType) Type { return ReplaceType(i, s, TypeInt) }
	received := func(i *InterfaceType) Type { return substituteReceiverSelf(i, TypeInt) }
	for _, tt := range []struct {
		name     string
		original *InterfaceType
		copyOf   func(*InterfaceType) Type
	}{
		{"ReplaceType", iface("I"), replaced},
		{"ReplaceType of an instance", InstantiateInterface(iface("G"), []Type{TypeString}), replaced},
		{"Self", iface("R"), received},
		{"Self of an instance", InstantiateInterface(iface("Q"), []Type{TypeString}), received},
	} {
		inst := InstantiateStruct(box, []Type{tt.original})
		copied := InstantiateStruct(box, []Type{tt.copyOf(tt.original)})
		if copied == inst || copied.Fields["v"].(*InterfaceType).Methods["M"].Ret != TypeInt {
			t.Errorf("%s: the copy got the instance of the original", tt.name)
		}
	}
}

// The key of an instance does not visit the methods of its arguments, so an
// interface that refers to itself can be nested.
func TestNestedSelfReferentialInterfaceInstances(t *testing.T) {
	inf := NewInferencer()
	if err := checkSource(inf, "interface J[T]:\n    M(): J[T]\n    N(): T\n"); err != nil {
		t.Fatal(err)
	}
	j, _ := inf.Scope().Lookup("J")
	var typ Type = TypeInt
	for range 100 {
		next := InstantiateInterface(j.(*InterfaceType), []Type{typ})
		if next != InstantiateInterface(j.(*InterfaceType), []Type{typ}) {
			t.Fatal("two instances for the same argument")
		}
		typ = next
	}
}
