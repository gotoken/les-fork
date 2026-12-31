// scanstatic: classify imports in Go string constants, .les files and markdown code blocks.
// usage: scanstatic ROOT > imports.jsonl
package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/constant"
	goparser "go/parser"
	"go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"les/zz/impscan"
)

type Row struct {
	Source   string // gotest | gosrc | les | doc
	File     string
	Line     int    // line of the string, file or block
	Lang     string `json:",omitempty"`
	Kind     string // import | none | syntax-error
	Errs     int
	FirstErr string `json:",omitempty"`
	Shape    string `json:",omitempty"` // literal | constexpr | fragment
	N        int    // number of imports in this input
	Src      string
	Imports  []impscan.Import
}

var word = regexp.MustCompile(`\bimport\b`)
var enc = json.NewEncoder(os.Stdout)
var all []Row

func emit(r Row) {
	if !word.MatchString(r.Src) && r.Source != "doc" && r.Source != "les" {
		return
	}
	imps, errs, _ := impscan.Classify(r.Src)
	r.Imports, r.Errs, r.N = imps, len(errs), len(imps)
	if len(errs) > 0 {
		r.FirstErr = errs[0]
	}
	r.Kind = "none"
	if len(imps) > 0 {
		r.Kind = "import"
	}
	all = append(all, r)
}

type fake struct{}

func (fake) Import(p string) (*gotypes.Package, error) { return nil, fmt.Errorf("skip") }

func main() {
	root := os.Args[1]
	byDir := map[string][]string{}
	testFiles := 0
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if fi.IsDir() && (rel == "zz" || rel == ".git") {
			return filepath.SkipDir
		}
		switch filepath.Ext(p) {
		case ".go":
			byDir[filepath.Dir(p)] = append(byDir[filepath.Dir(p)], p)
			if strings.HasSuffix(p, "_test.go") {
				testFiles++
			}
		case ".les":
			b, _ := os.ReadFile(p)
			emit(Row{Source: "les", File: rel, Line: 1, Src: string(b)})
		case ".md":
			b, _ := os.ReadFile(p)
			md(rel, string(b))
		}
		return nil
	})
	for _, files := range byDir {
		fset := token.NewFileSet()
		var fs []*ast.File
		for _, f := range files {
			a, err := goparser.ParseFile(fset, f, nil, 0)
			if err != nil {
				panic(err)
			}
			fs = append(fs, a)
		}
		groups := map[string][]*ast.File{}
		for _, a := range fs {
			groups[a.Name.Name] = append(groups[a.Name.Name], a)
		}
		for name, g := range groups {
			info := &gotypes.Info{Types: map[ast.Expr]gotypes.TypeAndValue{}}
			conf := gotypes.Config{Importer: fake{}, Error: func(error) {}}
			conf.Check(name, fset, g, info)
			for _, a := range g {
				goFile(fset, root, a, info)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].File != all[j].File {
			return all[i].File < all[j].File
		}
		return all[i].Line < all[j].Line
	})
	for _, r := range all {
		enc.Encode(r)
	}
	fmt.Fprintln(os.Stderr, "go test files:", testFiles)
}

func goFile(fset *token.FileSet, root string, a *ast.File, info *gotypes.Info) {
	fn := fset.Position(a.Pos()).Filename
	rel, _ := filepath.Rel(root, fn)
	src := "gosrc"
	if strings.HasSuffix(fn, "_test.go") {
		src = "gotest"
	}
	// arguments of Sprintf-like calls and operands of non-constant + are fragments
	frag := map[ast.Expr]bool{}
	ast.Inspect(a, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.CallExpr:
			if s, ok := x.Fun.(*ast.SelectorExpr); ok && len(x.Args) > 0 {
				switch s.Sel.Name {
				case "Sprintf", "Replace", "ReplaceAll", "Join", "Repeat":
					for _, y := range x.Args {
						frag[y] = true
					}
				}
			}
		case *ast.BinaryExpr:
			if tv := info.Types[x]; x.Op == token.ADD && tv.Value == nil {
				frag[x.X], frag[x.Y] = true, true
			}
		}
		return true
	})
	ast.Inspect(a, func(n ast.Node) bool {
		if _, ok := n.(*ast.ImportSpec); ok {
			return false
		}
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		if _, isIdent := e.(*ast.Ident); isIdent {
			return false // a use of a constant; its declaration is counted
		}
		tv := info.Types[e]
		if tv.Value == nil || tv.Value.Kind() != constant.String {
			return true
		}
		shape := "constexpr"
		if _, ok := e.(*ast.BasicLit); ok {
			shape = "literal"
		}
		if frag[e] {
			shape = "fragment"
		}
		emit(Row{Source: src, File: rel, Line: fset.Position(e.Pos()).Line, Shape: shape, Src: constant.StringVal(tv.Value)})
		return false
	})
}

var fence = regexp.MustCompile("^(\\s*)(```+|~~~+)\\s*([A-Za-z0-9_-]*)")

func md(rel, s string) {
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		m := fence.FindStringSubmatch(lines[i])
		if m == nil {
			if strings.HasPrefix(lines[i], "    ") && word.MatchString(lines[i]) {
				emit(Row{Source: "doc", File: rel, Line: i + 1, Lang: "(indented line)", Src: strings.TrimSpace(lines[i])})
			}
			continue
		}
		start := i
		var body []string
		for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), m[2]); i++ {
			body = append(body, strings.TrimPrefix(lines[i], m[1]))
		}
		lang := m[3]
		if lang == "" {
			lang = "(none)"
		}
		emit(Row{Source: "doc", File: rel, Line: start + 1, Lang: lang, Src: strings.Join(body, "\n") + "\n"})
	}
}
