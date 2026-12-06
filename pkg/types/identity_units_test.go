package types

import (
	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"testing"
)

func TestSequentialDeclarationUnits(t *testing.T) {
	for _, files := range [][2]string{{"", ""}, {"a.les", "b.les"}, {"a.les", "a.les"}} {
		t.Run(files[0]+"/"+files[1], func(t *testing.T) {
			inf := NewInferencer()
			parse := func(src, file string) *ast.Program {
				p := parser.NewParser(lexer.NewLexer(src))
				p.SetFilename(file)
				prog := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				return prog
			}
			a := parse("struct A:\n    x: Int\n", files[0])
			b := parse("struct B:\n    y: Int\n", files[1])
			if err := inf.InferProgram(a); err != nil {
				t.Fatal(err)
			}
			if err := inf.InferProgram(b); err != nil {
				t.Fatal(err)
			}
			at, bt := inf.StmtTypes[a.Body[0]].(*StructType), inf.StmtTypes[b.Body[0]].(*StructType)
			if at.DeclID == bt.DeclID || at.Equals(bt) {
				t.Fatal("separate inputs merged")
			}
			if err := inf.InferProgram(parse("v: A = B(y: 1)\n", files[1])); err == nil {
				t.Fatal("wrong input type accepted")
			}
		})
	}
}

// Anonymous inputs share the inferencer's module, not their declaration units.
func TestSequentialAnonymousRedeclaration(t *testing.T) {
	inf := NewInferencer()
	parse := func(src, filename string) *ast.Program {
		p := parser.NewParser(lexer.NewLexer(src))
		p.SetFilename(filename)
		prog := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		return prog
	}
	a := parse("struct A:\n    x: Int\n", "")
	b := parse("struct A:\n    y: Int\n", "-e")
	if err := inf.InferProgram(a); err != nil {
		t.Fatal(err)
	}
	if err := inf.InferProgram(b); err != nil {
		t.Fatal(err)
	}
	at, bt := inf.StmtTypes[a.Body[0]].(*StructType), inf.StmtTypes[b.Body[0]].(*StructType)
	if at.DeclID == bt.DeclID || at.DeclModule == "" || at.DeclModule != bt.DeclModule || !at.Equals(bt) {
		t.Fatal("anonymous module identity must be stable across distinct inputs")
	}
	if err := inf.InferProgram(parse("v = A(y: 1)\n", "-")); err != nil {
		t.Fatal(err)
	}
	other := NewInferencer()
	if err := other.InferProgram(a); err != nil {
		t.Fatal(err)
	}
	ct := other.StmtTypes[a.Body[0]].(*StructType)
	if at.DeclModule == ct.DeclModule || at.Equals(ct) {
		t.Fatal("independent inferencers share anonymous module identity")
	}
}
