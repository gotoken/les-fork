package types

import (
	"strings"
	"sync"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// Instances of generic types are cached by their type arguments. Two interface
// declarations with the same name must not share an instance.

func inferCacheCase(t *testing.T, src string) error {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse %q: %v", src, p.Errors())
	}
	return NewInferencer().InferProgram(prog)
}

const sameNameStruct = `struct Box[T]:
    v: T
def f():
    interface I:
        A(): Int
    struct S:
        def A() -> Int: 1
    x: Box[I] = Box[I](S())
    x.v.A()
def g():
    interface I:
        B(): Int
    struct S:
        def B() -> Int: 2
    x: Box[I] = Box[I](S())
    x.v.B()
print f(), g()
`

const sameNameBuiltin = `interface I:
    A(): Int
def h(d: Indexable[Int, I]): Int: 1
def k():
    interface I:
        B(): Int
    def h2(d: Indexable[Int, I]): Int:
        d[0].B()
    1
print k()
`

// The interface is inside another type argument.
const sameNameNested = `struct Box[T]:
    v: T
def f():
    interface I:
        A(): Int
    a: Box[(I, Int)] | Nil = nil
    b: Box[{String: I}] | Nil = nil
    c: Box[(I) -> Int] | Nil = nil
    d: Box[I | Nil] | Nil = nil
    g: Box[Box[I]] | Nil = nil
    1
def g():
    interface I:
        B(): Int
    struct S:
        def B() -> Int: 2
    s: I = S()
    a: Box[(I, Int)] = Box[(I, Int)]((s, 1))
    b: Box[{String: I}] = Box[{String: I}]({"k": s})
    c: Box[(I) -> Int] = Box[(I) -> Int](|x: I|: x.B())
    d: Box[I | Nil] = Box[I | Nil](s)
    h: Box[Box[I]] = Box[Box[I]](Box[I](s))
    print a.v[0].B(), c.v(s), h.v.v.B()
    1
print f(), g()
`

const sameNameLocalStruct = `struct Box[T]:
    v: T
def f():
    struct P:
        a: Int
    Box[P](P(1)).v.a
def g():
    struct P:
        b: String
    Box[P](P("x")).v.b
print f(), g()
`

const selfReferences = `struct Node[T]:
    v: T
    next: Node[T] | Nil = nil
interface Shape:
    Next(): Shape | Nil
struct V:
    n: Int
    def <(o: Self) -> Bool: @n < o.n
    def ==(o: Self) -> Bool: @n == o.n
def less[T: Comparable](a: T, b: T) -> Bool: a < b
x: Node[Shape] | Nil = nil
y: Node[Comparable] | Nil = nil
z: Indexable[Int, Indexable[Int, Comparable]] | Nil = nil
w: Node[Node[V]] = Node[Node[V]](Node[V](V(1)))
print less(V(1), V(2)), w.v.v.n
`

func TestInstanceCacheDistinguishesDeclarations(t *testing.T) {
	for name, src := range map[string]string{
		"user generic struct": sameNameStruct,
		"built-in interface":  sameNameBuiltin,
		"nested in arguments": sameNameNested,
		"local structs":       sameNameLocalStruct,
		"self references":     selfReferences,
	} {
		if err := inferCacheCase(t, src); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestInstanceCacheKey(t *testing.T) {
	a, b := &InterfaceType{Name: "I"}, &InterfaceType{Name: "I"}
	for name, wrap := range map[string]func(Type) Type{
		"plain":    func(x Type) Type { return x },
		"tuple":    func(x Type) Type { return &TupleType{Elems: []Type{x, &TypeVar{ID: 1}}} },
		"dict":     func(x Type) Type { return &DictType{Key: TypeString, Value: x} },
		"function": func(x Type) Type { return &FuncType{Arg: &TupleType{Elems: []Type{x}}, Ret: TypeInt} },
		"union":    func(x Type) Type { return &UnionType{Members: []Type{x, TypeNil}} },
		"instance": func(x Type) Type { return InstantiateInterface(BuiltinIndexableIface, []Type{TypeInt, x}) },
	} {
		key := func(x Type) string { return instCacheKey([]Type{wrap(x)}) }
		if key(a) == key(b) || key(a) != key(a) {
			t.Errorf("%s: keys %q and %q", name, key(a), key(b))
		}
		// Only the key tells them apart.
		if wrap(a).String() != wrap(b).String() || strings.Contains(wrap(a).String(), "0x") {
			t.Errorf("%s: display %q and %q", name, wrap(a), wrap(b))
		}
	}
}

func TestBuiltinInterfacesAreNotCached(t *testing.T) {
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if err := inferCacheCase(t, selfReferences); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	for _, i := range []*InterfaceType{BuiltinEquatableIface, BuiltinComparableIface, BuiltinNumericIface, BuiltinIndexableIface} {
		if len(i.instCache) != 0 {
			t.Errorf("%s caches %d instances", i.Name, len(i.instCache))
		}
	}
}
