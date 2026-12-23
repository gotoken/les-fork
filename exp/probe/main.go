package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"les/pkg/ast"
	"les/pkg/parser"
	"les/pkg/source"
)

func main() {
	for _, src := range os.Args[1:] {
		if src == "-" {
			b, _ := io.ReadAll(os.Stdin)
			src = string(b)
		}
		src = strings.ReplaceAll(src, "\\n", "\n") + "\n"
		res := parser.Parse(src, parser.Options{Comments: true, Ranges: true})
		fmt.Printf("=== %q errs=%v\n", src, res.Errors)
		d := 0
		ast.Inspect(res.Program, func(n ast.Node) bool {
			if n == nil {
				d--
				return true
			}
			r, ok := res.Metadata.Ranges.Node(n)
			t := ""
			if ok {
				t = src[r.Span.Start:r.Span.End]
			}
			extra := ""
			if c, k := n.(*ast.CallExpr); k {
				extra = fmt.Sprintf(" omitted=%v wrapped=%v", c.ParenOmitted, c.WrappedInParens)
			}
			fmt.Printf("%s%T %q syn=%v ok=%v pos=%v%s\n", strings.Repeat("  ", d), n, t, r.Synthetic, ok, n.Pos(), extra)
			d++
			return true
		})
		res.Metadata.Ranges.Elements(func(k parser.ElementKey, s source.Span) {
			fmt.Printf("  elem %T.%v[%d] %q\n", k.Owner, k.Kind, k.Index, src[s.Start:s.End])
		})
	}
}
