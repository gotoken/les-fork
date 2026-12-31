// tokcheck: compares the number of `import` tokens with the number of imports in the AST
// for every distinct recorded input. usage: tokcheck runtime-events.jsonl
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	"les/pkg/lexer"
	"les/zz/impscan"
)

func main() {
	f, _ := os.Open(os.Args[1])
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 1<<20), 1<<28)
	seen := map[string]bool{}
	tok, tree, diff := 0, 0, 0
	for s.Scan() {
		var m map[string]any
		json.Unmarshal(s.Bytes(), &m)
		src, _ := m["src"].(string)
		if m["ev"] != "parse" || seen[src] {
			continue
		}
		seen[src] = true
		n := 0
		l := lexer.NewLexer(src)
		for t := l.NextToken(); t.Type != lexer.TokenEOF; t = l.NextToken() {
			if t.Type == lexer.TokenImport {
				n++
			}
		}
		imps, _, _ := impscan.Classify(src)
		tok, tree = tok+n, tree+len(imps)
		if n != len(imps) {
			diff++
			fmt.Printf("DIFF tokens=%d ast=%d errs=%v %q\n", n, len(imps), m["errs"], src)
		}
	}
	fmt.Println("inputs", len(seen), "import tokens", tok, "AST imports", tree, "inputs that differ", diff)
}
