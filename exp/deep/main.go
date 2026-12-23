package main

import (
	"fmt"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/source"
)

var posT = reflect.TypeOf(ast.Position{})

// eq compares ASTs ignoring Position; ignore lists field names to skip.
func eq(a, b reflect.Value, ign map[string]bool) bool {
	if a.IsValid() != b.IsValid() {
		return false
	}
	if !a.IsValid() {
		return true
	}
	if a.Type() != b.Type() {
		return false
	}
	if a.Type() == posT {
		return true
	}
	switch a.Kind() {
	case reflect.Interface, reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		return eq(a.Elem(), b.Elem(), ign)
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if ign[a.Type().Field(i).Name] {
				continue
			}
			if !eq(a.Field(i), b.Field(i), ign) {
				return false
			}
		}
		return true
	case reflect.Slice:
		if a.Len() != b.Len() {
			return false
		}
		for i := 0; i < a.Len(); i++ {
			if !eq(a.Index(i), b.Index(i), ign) {
				return false
			}
		}
		return true
	case reflect.Map, reflect.Func, reflect.Chan:
		return a.IsNil() == b.IsNil()
	default:
		return a.Equal(b)
	}
}

func same(a, b any, ign map[string]bool) bool {
	return eq(reflect.ValueOf(a), reflect.ValueOf(b), ign)
}

func timed(f func()) bool {
	done := make(chan bool)
	go func() { defer func() { recover(); close(done) }(); f() }()
	select {
	case <-done:
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

func plain(src string) (*ast.Program, []string) {
	p := parser.NewParser(lexer.NewLexer(src))
	pr := p.ParseProgram()
	return pr, p.Errors()
}

func balanced(toks []lexer.TokenSpan, s source.Span) bool {
	d := 0
	for _, t := range toks {
		if t.Synthetic || t.Span.Start < s.Start || t.Span.End > s.End {
			continue
		}
		switch t.Type {
		case lexer.TokenLParen, lexer.TokenLBracket, lexer.TokenLBrace:
			d++
		case lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
			d--
			if d < 0 {
				return false
			}
		}
	}
	return d == 0
}

var count = map[string]int{}
var shown = map[string]int{}

func report(kind, src, det string) {
	count[kind]++
	if shown[kind] < 6 {
		shown[kind]++
		if len(src) > 200 {
			src = "(long)"
		}
		fmt.Printf("%s: %s   src=%q\n", kind, det, src)
	}
}

func check(src string) {
	var p1 *ast.Program
	var e1 []string
	var res *parser.Result
	if !timed(func() { p1, e1 = plain(src) }) {
		count["timeout-plain"]++
		return
	}
	if !timed(func() { res = parser.Parse(src, parser.Options{Comments: true, Ranges: true}) }) || res == nil {
		report("TIMEOUT/PANIC-meta", src, "")
		return
	}
	count["inputs"]++
	if !reflect.DeepEqual(p1, res.Program) || !reflect.DeepEqual(e1, res.Errors) {
		report("NOT-EQUIV", src, "")
	}
	if len(e1) > 0 {
		count["inputs-with-errors"]++
		return
	}
	count["valid"]++
	md := res.Metadata
	// token gaps
	at := 0
	ci := 0
	type iv struct{ s source.Span }
	var ivs []source.Span
	for _, t := range md.Tokens {
		if !t.Synthetic {
			ivs = append(ivs, t.Span)
		}
	}
	for _, c := range md.Comments {
		k := 0
		for k < len(ivs) && ivs[k].Start < c.Span.Start {
			k++
		}
		ivs = append(ivs[:k:k], append([]source.Span{c.Span}, ivs[k:]...)...)
		ci++
	}
	for _, s := range ivs {
		if s.Start < at {
			report("TOKEN-OVERLAP", src, fmt.Sprint(s))
		} else if g := strings.TrimSpace(src[at:s.Start]); g != "" {
			count["gap:"+g]++
		}
		at = s.End
	}
	if g := strings.TrimSpace(src[at:]); g != "" {
		count["gap:"+g]++
	}
	var par []ast.Node
	ast.Inspect(res.Program, func(n ast.Node) bool {
		if n == nil {
			par = par[:len(par)-1]
			return true
		}
		var parent ast.Node
		if len(par) > 0 {
			parent = par[len(par)-1]
		}
		par = append(par, n)
		name := strings.TrimPrefix(fmt.Sprintf("%T", n), "*ast.")
		r, ok := md.Ranges.Node(n)
		if name == "RegexLit" && !ok {
			report("REGEX", src, "")
		}
		if r.Synthetic || !ok {
			count[fmt.Sprintf("synthetic:%s<%T ok=%v", name, parent, ok)]++
			return true
		}
		if name != "Program" && !balanced(md.Tokens, r.Span) {
			report("UNBALANCED "+name, src, src[r.Span.Start:r.Span.End])
			return true
		}
		if e, isE := n.(ast.Expr); isE {
			switch n.(type) {
			case *ast.NamedArgExpr, *ast.SpreadExpr, *ast.BlockLiteral:
				return true
			}
			txt := src[r.Span.Start:r.Span.End]
			if strings.Contains(txt, "\n") {
				count["expr-multiline-skipped"]++
				return true
			}
			count["expr-slices"]++
			ign := map[string]bool{"WrappedInParens": true, "Expr2": true}
			good := false
			why := ""
			for _, ctx := range []string{"(", "zz = "} {
				var p2 *ast.Program
				var er []string
				tail := "\n"
				if ctx == "(" {
					tail = ")\n"
				}
				if !timed(func() { p2, er = plain(ctx + txt + tail) }) || len(er) > 0 || len(p2.Body) != 1 {
					why += " noparse:" + strings.Join(er, ";")
					continue
				}
				var got ast.Expr
				switch s := p2.Body[0].(type) {
				case *ast.ExprStmt:
					got = s.Value
				case *ast.VarDecl:
					got = s.Value
				}
				if same(got, e, ign) {
					good = true
					break
				}
				why += " diff"
			}
			if !good {
				report("SLICE "+name, src, txt+" ::"+why)
			}
		}
		return true
	})
}

func main() {
	seen := map[string]bool{}
	var srcs []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			srcs = append(srcs, s)
		}
	}
	filepath.Walk(".", func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		switch {
		case strings.HasSuffix(p, ".les"):
			add(string(b))
		case strings.HasSuffix(p, ".md"):
			parts := strings.Split(string(b), "```")
			for i := 1; i < len(parts); i += 2 {
				if j := strings.Index(parts[i], "\n"); j >= 0 {
					add(parts[i][j+1:])
				}
			}
		case strings.HasSuffix(p, "_test.go"):
			f, err := goparser.ParseFile(token.NewFileSet(), p, b, 0)
			if err != nil {
				return nil
			}
			goast.Inspect(f, func(n goast.Node) bool {
				if l, ok := n.(*goast.BasicLit); ok && l.Kind == token.STRING {
					if s, err := strconv.Unquote(l.Value); err == nil && len(s) > 2 {
						add(s)
					}
				}
				return true
			})
		}
		return nil
	})
	for _, s := range srcs {
		check(s)
	}
	fmt.Println("---- counts")
	for k, v := range count {
		fmt.Println(v, k)
	}
}
