package parser_test

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/parser"
)

type eqCase struct{ name, src string }

// equivalenceCorpus returns valid and invalid inputs: the examples and
// every string literal of the lexer and parser tests.
func equivalenceCorpus(t *testing.T) []eqCase {
	var cases []eqCase
	examples, _ := filepath.Glob("../../examples/*.les")
	yaml, _ := filepath.Glob("../../examples/yaml/*.les")
	for _, f := range append(examples, yaml...) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, eqCase{filepath.Base(f), string(b)})
	}
	files, _ := filepath.Glob("*_test.go")
	lexerFiles, _ := filepath.Glob("../lexer/*_test.go")
	for _, f := range append(files, lexerFiles...) {
		fset := token.NewFileSet()
		tree, err := goparser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		goast.Inspect(tree, func(n goast.Node) bool {
			if lit, ok := n.(*goast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil {
					pos := fset.Position(lit.Pos())
					name := filepath.Base(f) + "_" + strconv.Itoa(pos.Line) + "_" + strconv.Itoa(pos.Column)
					cases = append(cases, eqCase{name, s}, eqCase{name + "_crlf", strings.ReplaceAll(s, "\n", "\r\n")})
				}
			}
			return true
		})
	}
	return cases
}

// allNodeTypeNames lists the node types declared in the ast package.
func allNodeTypeNames(t *testing.T) []string {
	fset := token.NewFileSet()
	tree, err := goparser.ParseFile(fset, "../ast/ast.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range tree.Decls {
		if fd, ok := d.(*goast.FuncDecl); ok && fd.Name.Name == "node" && fd.Recv != nil {
			if star, ok := fd.Recv.List[0].Type.(*goast.StarExpr); ok {
				names = append(names, star.X.(*goast.Ident).Name)
			}
		}
	}
	return names
}

// rangeCorpus is the corpus of the range invariants: fixed cases and examples.
func rangeCorpus(t *testing.T) []eqCase {
	cases := []eqCase{
		{"empty", ""},
		{"comments_only", "# a\n\n# b"},
		{"crlf", "# doc\r\ndef f(x: Int) -> Int: # c\r\n    x + 1 # d\r\n\r\nprint f(1), \"\\n\"\r\n"},
		{"hybrid", "def abs(x: Int) -> Int: +; if x < 0: +; -x -; else: +; x;; # tail\nprint abs(-3), \"\\n\"\n"},
		{"continuation", "x = 1 + \\ # c\n    2\nprint x, \"\\n\"\n"},
		{"clone_lookahead", "def f(): Int: 1 # uses Lexer.Clone\nprint f(), \"\\n\"\n"},
		{"strings_regex", "s = \"# not\" # yes\nr = /a#b/ # yes\nprint s, \"\\n\"\n"},
		{"tuple_dict", "t = (1, # a\n  2)\nd = {\"k\": 1, # b\n  \"j\": 2}\nprint t, d, \"\\n\"\n"},
		{"syntax_error_1", "x = (1, # open\n$ # bad\n"},
		{"syntax_error_2", "def (: # c\n  struct\n"},
		{"syntax_error_3", "match x:\n  case 1: 2 # c\n"},
		{"type_error", "x: Int = \"s\" # c\n"},
	}
	examples, _ := filepath.Glob("../../examples/*.les")
	for _, f := range examples {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, eqCase{filepath.Base(f), string(b)})
	}
	return cases
}

func TestParseFileRangesIsParseFile(t *testing.T) {
	cases := equivalenceCorpus(t)
	invalid := 0
	for _, c := range cases {
		plain, ranged := parser.ParseFile("f.les", c.src), parser.ParseFileRanges("f.les", c.src)
		if len(plain.Diagnostics) > 0 {
			invalid++
		}
		if !reflect.DeepEqual(plain.Program, ranged.Program) || !reflect.DeepEqual(plain.Diagnostics, ranged.Diagnostics) || plain.Status() != ranged.Status() {
			t.Errorf("%s: %q differs", c.name, c.src)
		}
		if plain.Ranges != nil || ranged.Ranges == nil {
			t.Errorf("%s: ranges", c.name)
		}
		ast.Inspect(ranged.Program, func(n ast.Node) bool {
			if n != nil {
				if r, ok := ranged.Ranges.Node(n); ok && (r.Span.Start < 0 || r.Span.End > len(c.src) || r.Span.Start > r.Span.End) {
					t.Errorf("%s: span %v of %q", c.name, r.Span, c.src)
				}
			}
			return true
		})
	}
	t.Logf("%d inputs, %d with syntax errors", len(cases), invalid)
}
