package types

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func TestPromotedAssignTypes(t *testing.T) {
	const defs = `struct A:
    x: Int = 0
    a: Int = 0
    def M() -> Int: 1
struct B:
    x: Int = 0
struct Box[T]:
    v: T
`
	for _, tt := range []struct{ name, code, want string }{
		{"promoted field", "struct N:\n    A\n    def init(self): self.x = 1", ""},
		{"type parameter", "struct N[T]:\n    Box[T]\n    def init(self, v: T): self.v = v", ""},
		{"wrong type", "struct N:\n    A\n    def init(self): self.x = \"s\"", "cannot assign type String to field 'x' of type Int in struct 'N'"},
		{"not the type parameter", "struct N[T]:\n    Box[T]\n    def init(self, v: T): self.v = 1", "cannot assign type Int to field 'v' of type T"},
		{"type argument", "struct N:\n    Box[Int]\n    def init(self): self.v = \"s\"", "cannot assign type String to field 'v' of type Int"},
		{"ambiguous", "struct N:\n    A\n    B\n    def init(self): self.x = 1", "ambiguous selector 'x' on type N"},
		{"method", "struct N:\n    A\n    def init(self): self.M = 1", "struct 'N' has no field 'M'"},
		{"shadowed by a method", "struct N:\n    A\n    def x() -> Int: 1\n    def init(self): self.x = 1", "struct 'N' has no field 'x'"},
		{"unknown", "struct N:\n    A\n    def init(self): self.q = 1", "struct 'N' has no field 'q'"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := parser.NewParser(lexer.NewLexer(defs + tt.code + "\n"))
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatal(p.Errors())
			}
			err := NewInferencer().InferProgram(prog)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
		})
	}
}
