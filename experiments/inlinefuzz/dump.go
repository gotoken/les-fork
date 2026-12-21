package inlinefuzz

import (
	"fmt"
	"reflect"
	"strings"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
)

var positionType = reflect.TypeOf(ast.Position{})

// Dump renders a value without source positions.
func Dump(v interface{}) string {
	var sb strings.Builder
	dump(&sb, reflect.ValueOf(v), 0)
	return sb.String()
}

func dump(sb *strings.Builder, v reflect.Value, depth int) {
	if depth > 200 {
		sb.WriteString("<deep>")
		return
	}
	switch v.Kind() {
	case reflect.Invalid:
		sb.WriteString("nil")
	case reflect.Ptr, reflect.Interface:
		if v.IsNil() {
			sb.WriteString("nil")
			return
		}
		dump(sb, v.Elem(), depth+1)
	case reflect.Struct:
		if v.Type() == positionType {
			return
		}
		sb.WriteString(v.Type().Name() + "{")
		for i := 0; i < v.NumField(); i++ {
			f := v.Type().Field(i)
			if f.Type == positionType {
				continue
			}
			if !v.Field(i).CanInterface() {
				continue
			}
			sb.WriteString(f.Name + "=")
			dump(sb, v.Field(i), depth+1)
			sb.WriteString(";")
		}
		sb.WriteString("}")
	case reflect.Slice, reflect.Array:
		sb.WriteString("[")
		for i := 0; i < v.Len(); i++ {
			dump(sb, v.Index(i), depth+1)
			sb.WriteString(",")
		}
		sb.WriteString("]")
	case reflect.Map:
		sb.WriteString(fmt.Sprintf("map(%d)", v.Len()))
	case reflect.String:
		sb.WriteString(fmt.Sprintf("%q", v.String()))
	default:
		if v.CanInterface() {
			sb.WriteString(fmt.Sprintf("%v", v.Interface()))
		}
	}
}

// ParseResult is the outcome of parsing one source text.
type ParseResult struct {
	Errors []string
	AST    string
	Prog   *ast.Program
}

func Parse(src string) ParseResult {
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	res := ParseResult{Errors: append([]string(nil), p.Errors()...), Prog: prog}
	if prog != nil {
		res.AST = Dump(prog.Body)
	}
	return res
}
