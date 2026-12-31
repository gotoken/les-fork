package parser

import (
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

func TestImportAs(t *testing.T) {
	for src, want := range map[string]bool{
		"import q\n":            false,
		"import q as q\n":       true,
		"import \"a/x\" as m\n": true,
	} {
		p := NewParser(lexer.NewLexer(src))
		imp, ok := p.ParseProgram().Body[0].(*ast.ImportStmt)
		if !ok || len(p.Errors()) > 0 || imp.HasAs != want || imp.HasAlias() != want {
			t.Errorf("%q: %+v %v, want HasAs %v", src, imp, p.Errors(), want)
		}
	}
}

// Placement is checked after parsing, so that tools can read any program.
func TestNestedImportParses(t *testing.T) {
	p := NewParser(lexer.NewLexer("def f():\n    import x\n    1\nif true:\n    import y\n"))
	p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatal(p.Errors())
	}
}

func TestDeclaredModuleName(t *testing.T) {
	for src, want := range map[string]string{
		"module m\n":                     "m",
		"\n# c\n\nmodule m # c\nV = 1\n": "m",
		"module m; V = 1\n":              "m",
		"module m\ndef (\n":              "m",
		"V = 1\n":                        "",
		"":                               "",
	} {
		if got := DeclaredModuleName(src); got != want {
			t.Errorf("DeclaredModuleName(%q) = %q, want %q", src, got, want)
		}
		// The loaders take the name from the parsed program.
		if prog := NewParser(lexer.NewLexer(src)).ParseProgram(); prog.ModuleName != want {
			t.Errorf("ParseProgram(%q).ModuleName = %q, want %q", src, prog.ModuleName, want)
		}
	}
}
