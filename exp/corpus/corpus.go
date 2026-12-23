package corpus

import (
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

// All returns every distinct source text found in the tree.
func All() []string {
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
	return srcs
}

// Valid returns the texts that parse without errors.
func Valid() (out []string) {
	for _, s := range All() {
		var e []string
		ok := false
		if timed(func() { _, e = plain(s); ok = true }) && ok && len(e) == 0 {
			out = append(out, s)
		}
	}
	return
}

// SameParse compares the ASTs of a and b ignoring positions; "" means equal.
func SameParse(a, b string) string {
	pa, _ := plain(a)
	pb, eb := plain(b)
	if len(eb) > 0 {
		return "syntax error: " + eb[0]
	}
	if !same(pa, pb, nil) {
		return "AST differs"
	}
	return ""
}
