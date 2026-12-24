package parser_test

import (
	"fmt"
	"strings"
	"testing"

	"les/pkg/parser"
)

func BenchmarkParseFile(b *testing.B) {
	var src strings.Builder
	for i := range 100 {
		fmt.Fprintf(&src, "value_%d = a * %d + f(b, %d) - a\n", i, i, i)
	}
	for _, c := range []struct {
		name  string
		parse func(name, src string) *parser.File
	}{{"plain", parser.ParseFile}, {"ranges", parser.ParseFileRanges}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.parse("<b>", src.String())
			}
		})
	}
}
