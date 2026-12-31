package imports

import (
	"slices"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
)

func TestNames(t *testing.T) {
	for _, tc := range []struct {
		imp  ast.ImportStmt
		name string
		want []string
	}{
		{ast.ImportStmt{Path: "x", Alias: "x"}, "x", []string{"x"}},
		{ast.ImportStmt{Path: "o/q", Alias: "o/q"}, "y", []string{"o/q", "y"}},
		{ast.ImportStmt{Path: "x"}, "", []string{"x"}},
		{ast.ImportStmt{Path: "a/x", Alias: "m"}, "x", []string{"m"}},
		{ast.ImportStmt{Path: "q", Alias: "q", HasAs: true}, "y", []string{"q"}},
	} {
		if got := Names(&tc.imp, tc.name); !slices.Equal(got, tc.want) {
			t.Errorf("Names(%+v, %q) = %q, want %q", tc.imp, tc.name, got, tc.want)
		}
	}
}

func imp(path, as string) *ast.ImportStmt {
	alias := as
	if as == "" {
		alias = path
	}
	return &ast.ImportStmt{Path: path, Alias: alias, HasAs: as != "", Position: ast.Position{Line: 2, Col: 1}}
}

func builtin(name string) bool { return name == "math" }

func TestBind(t *testing.T) {
	x := Target{ID: "/x.les", Name: "x", Known: true}
	other := Target{ID: "/a/x.les", Name: "x", Known: true}
	for _, tc := range []struct {
		name    string
		first   Target
		second  *ast.ImportStmt
		target  Target
		wantErr string
	}{
		{name: "same file under another path", first: x, second: imp("lk/x", ""), target: x},
		{name: "same path, unknown target", first: x, second: imp("x", ""), target: Target{}},
		{name: "unknown target is compared by path", first: x, second: imp("a/x", "x"), target: Target{},
			wantErr: `2: 'x' already names module "x" imported at line 2; use 'as' to give "a/x" another name at col 1`},
		{name: "other module", first: x, second: imp("a/x", ""), target: other,
			wantErr: `2: 'x' already names module "x" imported at line 2; use 'as' to give "a/x" another name at col 1`},
		{name: "declared name", first: x, second: imp("q", ""), target: Target{ID: "/q.les", Name: "x", Known: true},
			wantErr: `2: 'x' already names module "x" imported at line 2; "q" declares module x, use 'as' to give it another name at col 1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table := NewTable(builtin)
			table.Begin("")
			if _, err := table.Bind(imp("x", ""), tc.first); err != nil {
				t.Fatal(err)
			}
			_, err := table.Bind(tc.second, tc.target)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tc.wantErr {
				t.Errorf("error %q, want %q", got, tc.wantErr)
			}
			// A rejected import introduces none of its names.
			if _, ok := table.names[tc.second.Path]; ok != (err == nil) {
				t.Errorf("names = %v", table.names)
			}
		})
	}
}

func program(t *testing.T, file, src string) *ast.Program {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	p.SetFilename(file)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatal(p.Errors())
	}
	return prog
}

// Positions name the file, and the input when it is an earlier one.
func TestDiagnosticPositions(t *testing.T) {
	table := NewTable(builtin)
	resolve := func(path string) Target { return Target{ID: path, Name: path, Known: true} }
	table.Begin("1.les")
	if err := table.Check(program(t, "1.les", "def f(): b::V()\nimport c\n"), resolve); err != nil {
		t.Fatal(err)
	}
	table.Begin("2.les")
	for src, want := range map[string]string{
		"import b\n":            "2.les:1: module 'b' is used at 1.les:1 (input 1), before its import at col 1",
		"import \"d\" as c\n":   `2.les:1: 'c' already names module "c" imported at 1.les:2 (input 1); use 'as' to give "d" another name at col 1`,
		"g::V\nimport g as h\n": "",
	} {
		err := table.Clone().Check(program(t, "2.les", src), resolve)
		if got := errString(err); got != want {
			t.Errorf("%q: error %q, want %q", src, got, want)
		}
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Before a custom loader has run, an import may introduce names that are not
// known yet, so later uses are left to run time.
func TestCheckWithUnknownName(t *testing.T) {
	resolve := func(string) Target { return Target{} }
	table := NewTable(builtin)
	table.Begin("")
	if err := table.Check(program(t, "", "import \"p/foo\"\nprint foo2::V\nimport foo2\n"), resolve); err != nil {
		t.Fatal(err)
	}
	if len(table.used) != 0 {
		t.Errorf("used = %v", table.used)
	}
}

// A failed statement keeps the built-in names it used, not the unresolved ones.
func TestUseBuiltins(t *testing.T) {
	table := NewTable(builtin)
	table.Begin("")
	table.UseBuiltins(program(t, "", "print math::Abs(1), b::V\n").Body[0])
	if _, ok := table.used["math"]; !ok || len(table.used) != 1 {
		t.Errorf("used = %v", table.used)
	}
	if _, err := table.Bind(imp("b", ""), Target{ID: "/b.les", Name: "b", Known: true}); err != nil {
		t.Error(err)
	}
	if _, err := table.Bind(imp("a/m", "math"), Target{ID: "/a/m.les", Name: "m", Known: true}); err == nil {
		t.Error("a used built-in name was taken")
	}
}
