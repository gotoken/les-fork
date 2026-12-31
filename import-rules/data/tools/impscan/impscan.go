// Package impscan walks a parsed Les program and classifies every import.
package impscan

import (
	"reflect"
	"strings"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
)

type Import struct {
	Line, Col int
	Path      string
	Alias     string
	HasAs     bool
	Place     string // head | mid | block
	Container string // for block: enclosing node types, outermost first
	Before    string // for mid: type and line of the first non-import statement
}

// Classify: head = in the leading run of top-level imports (module declaration
// skipped), mid = a later top-level statement, block = anywhere else.
func Classify(src string) ([]Import, []string, *ast.Program) {
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	return Program(prog, src), p.Errors(), prog
}

func Program(prog *ast.Program, src string) []Import {
	var out []Import
	first := ""
	lines := strings.Split(src, "\n")
	add := func(s *ast.ImportStmt, place, cont, before string) {
		// "as" is not recorded by the AST; alias != path means it was written,
		// alias == path is checked in the source line.
		has := s.Alias != s.Path
		if !has && s.Position.Line-1 < len(lines) && s.Position.Line > 0 {
			f := strings.Fields(lines[s.Position.Line-1])
			for i, w := range f {
				if w == "as" && i+1 < len(f) && strings.TrimRight(f[i+1], ";") == s.Alias {
					has = true
				}
			}
		}
		out = append(out, Import{s.Position.Line, s.Position.Col, s.Path, s.Alias, has, place, cont, before})
	}
	for _, st := range prog.Body {
		switch s := st.(type) {
		case *ast.ModuleDecl:
			continue
		case *ast.ImportStmt:
			if s == nil {
				continue
			}
			if first == "" {
				add(s, "head", "", "")
			} else {
				add(s, "mid", "", first)
			}
			continue
		}
		if first == "" {
			first = strings.TrimPrefix(reflect.TypeOf(st).String(), "*ast.")
		}
		Walk(reflect.ValueOf(st), nil, func(n any, stack []string) {
			if imp, ok := n.(*ast.ImportStmt); ok {
				add(imp, "block", strings.Join(stack, ">"), "")
			}
		})
	}
	return out
}

// Walk visits every *ast node reachable through exported fields.
func Walk(v reflect.Value, stack []string, f func(any, []string)) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			Walk(v.Elem(), stack, f)
		}
	case reflect.Ptr:
		if v.IsNil() || v.Elem().Kind() != reflect.Struct {
			return
		}
		f(v.Interface(), stack)
		name := v.Elem().Type().Name()
		Walk(v.Elem(), append(append([]string(nil), stack...), name), f)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				Walk(v.Field(i), stack, f)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			Walk(v.Index(i), stack, f)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			Walk(v.MapIndex(k), stack, f)
		}
	}
}
