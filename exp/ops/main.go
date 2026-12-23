package main

import (
	"fmt"
	"strings"

	"les/exp/corpus"
	"les/pkg/lexer"
)

func main() {
	valid := corpus.Valid()
	for _, op := range []string{"=", "==", "&&", "<", ">=", "*", "/", "%", "+", "-", "|", "|>", "??", "->", "?", ":", "?.", "!", "("} {
		used, diff := 0, 0
		ex := ""
		for _, src := range valid {
			l := lexer.NewLexerWithOptions(src, lexer.Options{Tokens: true})
			for l.NextToken().Type != lexer.TokenEOF {
			}
			var b strings.Builder
			at := 0
			hit := false
			for _, t := range l.Metadata().Tokens {
				if t.Synthetic || src[t.Span.Start:t.Span.End] != op {
					continue
				}
				b.WriteString(strings.TrimRight(src[at:t.Span.Start], " "))
				b.WriteString(" " + op + " ")
				at = t.Span.End
				for at < len(src) && src[at] == ' ' {
					at++
				}
				hit = true
			}
			if !hit {
				continue
			}
			b.WriteString(src[at:])
			used++
			if d := corpus.SameParse(src, b.String()); d != "" {
				diff++
				if ex == "" || len(src) < len(ex) {
					ex = src
				}
			}
		}
		fmt.Printf("%-3s used=%d ast-diff=%d ex=%.80q\n", op, used, diff, ex)
	}
}
