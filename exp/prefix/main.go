package main

import (
	"fmt"
	"strings"
	"time"

	"les/exp/corpus"
	"les/pkg/parser"
)

func main() {
	n, clean, atEOF, elsewhere, inBlock, to := 0, 0, 0, 0, 0, 0
	shown := 0
	for _, src := range corpus.Valid() {
		if len(src) > 3000 {
			continue
		}
		full := parser.Parse(src, parser.Options{Ranges: true})
		for _, t := range full.Metadata.Tokens {
			if t.Synthetic {
				continue
			}
			p := src[:t.Span.End]
			var r *parser.Result
			done := make(chan bool, 1)
			go func() { defer func() { recover(); done <- true }(); r = parser.Parse(p, parser.Options{Ranges: true}) }()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				to++
				continue
			}
			if r == nil {
				continue
			}
			n++
			if len(r.Errors) == 0 {
				clean++
				if strings.HasSuffix(p, ":") {
					inBlock++
				}
				continue
			}
			end := len(p)
			if r.Metadata.Diagnostics[0].Offset >= end {
				atEOF++
			} else {
				elsewhere++
				if shown < 25 && len(p) < 90 {
					shown++
					fmt.Printf("ELSEWHERE %q %v\n", p, r.Errors[0])
				}
			}
		}
	}
	fmt.Println("prefixes", n, "clean", clean, "(ending in ':'", inBlock, ") first error at EOF", atEOF, "elsewhere", elsewhere, "timeouts", to)
}
