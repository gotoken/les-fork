package parser

import (
	"slices"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

// A name is shared if a generic type without arguments could take a parameter of
// it, or if it stands in a list with such a parameter.
func TestSharedParams(t *testing.T) {
	const box = "struct Box[T, U]:\n    v: T\n"
	tests := []struct {
		name, src string
		want      []string
	}{
		{"arguments everywhere", box + "def f[T](b: Box[T, Int]) -> T: Box(b.v, 1).v\n", nil},
		{"parameter type", box + "def f[T](b: Box): 1\n", []string{"T", "U"}},
		{"in another declaration", box + "def g(b: (Int, Box)): 1\ndef f[T, A](x: T): 1\n", []string{"A", "T", "U"}},
		{"constraint", box + "def f[T, V: Box](x: T): 1\n", []string{"T", "U", "V"}},
		{"type argument", box + "def f[T](x: Box[Box, T]): 1\n", []string{"T", "U"}},
		{"before the declaration", "def f[T](b: Box): 1\n" + box, []string{"T", "U"}},
		{"embedded", "interface A[T]:\n    get(): T\ninterface B:\n    A\n", []string{"T"}},
		{"built-in as the whole constraint", "def f[T: Comparable, U: Numeric](x: T): 1\n", nil},
		{"built-in elsewhere", "def f[T](x: Comparable): 1\n", []string{"T"}},
		{"built-in with two parameters", "def f[K](x: Indexable): 1\n", []string{"K", "V"}},
	}
	for _, tt := range tests {
		p := NewParser(lexer.NewLexer(tt.src))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Errorf("%s: %v", tt.name, p.Errors())
		}
		var got []string
		for name := range prog.SharedParams {
			got = append(got, name)
		}
		if slices.Sort(got); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
		for _, stmt := range prog.Body {
			if f, ok := stmt.(*ast.FuncDef); ok {
				for _, tp := range f.TypeParams {
					if tp.Shared != slices.Contains(tt.want, tp.Name) {
						t.Errorf("%s: parameter %s: shared is %v", tt.name, tp.Name, tp.Shared)
					}
				}
			}
		}
	}
}

// The name of a type inside its own declaration matters only for the parameters
// declared there, not for those of the declarations before it.
func TestSharedParamsOfOwnName(t *testing.T) {
	tests := []struct {
		param string
		want  bool
	}{{"T", true}, {"U", false}}
	for _, tt := range tests {
		src := "def id[T](x: T) -> T: x\n" +
			"struct Stack[T]:\n    v: T\n    def push[" + tt.param + "](x: " + tt.param + ") -> Stack: self\n" +
			"struct Other[A]:\n    v: A\n    def m[T](x: T) -> T: x\n"
		prog := NewParser(lexer.NewLexer(src)).ParseProgram()
		if got := prog.Body[0].(*ast.FuncDef).TypeParams[0].Shared; got != tt.want {
			t.Errorf("push[%s], function id: shared is %v, want %v", tt.param, got, tt.want)
		}
		for _, stmt := range prog.Body[1:] {
			m := stmt.(*ast.StructDef).Methods[0]
			if got := m.TypeParams[0].Shared; got != tt.want {
				t.Errorf("push[%s], method %s: shared is %v, want %v", tt.param, m.Name, got, tt.want)
			}
		}
	}
}
