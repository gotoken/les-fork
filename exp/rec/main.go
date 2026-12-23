package main

import (
	"fmt"

	"les/pkg/ast"
	"les/pkg/parser"
	"les/pkg/types"
)

func show(tag string, rec *types.Recorder) {
	for _, k := range rec.RefOrder {
		r := rec.Refs[k]
		name := ""
		if id, ok := k.Node.(*ast.Identifier); ok {
			name = id.Name
		}
		to := "?"
		if r.Decl >= 0 && r.Decl < len(rec.Decls) {
			to = rec.Decls[r.Decl].Name
		}
		fmt.Printf("%s: ref %q status=%v decl=%d of %d -> %s\n", tag, name, r.Status, r.Decl, len(rec.Decls), to)
	}
}

func main() {
	p := func(s string) *ast.Program { return parser.Parse(s, parser.Options{Ranges: true}).Program }
	inf := types.NewInferencer()
	r1 := types.NewRecorder()
	inf.SetRecorder(r1)
	fmt.Println(inf.InferProgram(p("a = 1\nb = 2\n")))
	r2 := types.NewRecorder()
	inf.SetRecorder(r2)
	fmt.Println(inf.InferProgram(p("c = 3\nd = 4\ne = b\nf = a\n")))
	show("new recorder per input", r2)

	inf = types.NewInferencer()
	r := types.NewRecorder()
	inf.SetRecorder(r)
	fmt.Println(inf.InferProgram(p("a = 1\nb = 2\n")), inf.InferProgram(p("c = 3\nd = 4\ne = b\nf = a\n")))
	show("one recorder", r)
	inf.EnableTypeEvidence()
}
