package elab

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typerep"
	"les/pkg/types"
)

func TestCatalogSourceIdentity(t *testing.T) {
	dir := t.TempDir()
	source := []byte(`module sample
struct Item:
    val: Int
def f():
    struct Local:
        val: Int
    Local(val: 1)
def g():
    struct Local:
        val: Int
    Local(val: 2)
`)
	file, alias, other := filepath.Join(dir, "sample.les"), filepath.Join(dir, "alias.les"), filepath.Join(dir, "other.les")
	for _, name := range []string{file, other} {
		if err := os.WriteFile(name, source, 0600); err != nil {
			t.Fatal(err)
		}
	}
	symlinkAvailable := true
	if err := os.Symlink(file, alias); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		symlinkAvailable = false
		t.Logf("symlink unavailable on Windows: %v", err)
	}
	infer := func(c *Catalog, filename string, content []byte) map[ast.Position]typerep.ID {
		t.Helper()
		p := parser.NewParser(lexer.NewLexer(string(content)))
		p.SetFilename(filename)
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatal(p.Errors())
		}
		inf := types.NewInferencer()
		inf.EnableTypeEvidence()
		inf.SetDeclarationSource(filename, "sample", content)
		if err := inf.InferProgram(prog); err != nil {
			t.Fatal(err)
		}
		info := c.Elaborate(inf)
		ids := map[ast.Position]typerep.ID{}
		for s := range inf.StmtTypes {
			if d, ok := s.(*ast.StructDef); ok {
				ids[d.Pos()] = info.Decl(d)
			}
		}
		if len(ids) != 3 {
			t.Fatalf("expected 3 declarations, got %v", ids)
		}
		return ids
	}
	c := NewCatalog()
	a, samePath := infer(c, file, source), infer(c, file, source)
	b := samePath
	if symlinkAvailable {
		b = infer(c, alias, source)
	}
	distinct := infer(c, other, source)
	revised := append(append([]byte(nil), source...), []byte("# changed revision\n")...)
	if err := os.WriteFile(file, revised, 0600); err != nil {
		t.Fatal(err)
	}
	revision := infer(c, file, revised)
	separate := infer(NewCatalog(), file, source)
	seen := map[typerep.ID]bool{}
	for pos, id := range a {
		if !id.Valid() || seen[id] {
			t.Fatalf("invalid or duplicate %v", id)
		}
		seen[id] = true
		if id != b[pos] || id != samePath[pos] {
			t.Errorf("same source / alias / independent parse mismatch at %v", pos)
		}
		if id == distinct[pos] || id == revision[pos] || id != separate[pos] {
			t.Errorf("source identity mismatch (revision changes ID; same immutable source across sessions retains provenance) at %v", pos)
		}
	}
}
