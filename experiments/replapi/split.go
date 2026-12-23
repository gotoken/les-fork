package replapi

import (
	"strings"

	"les/pkg/lexer"
)

// Split cuts a program into its top-level statements, by lines, using only the
// public lexer and parser. A piece that does not parse alone is joined with the
// following one.
func Split(src string) []string {
	starts := map[int]bool{}
	depth, indent := 0, 0
	atStart := true
	for _, t := range Tokens(src) {
		switch t.Type {
		case lexer.TokenIndent:
			indent++
			continue
		case lexer.TokenDedent:
			indent--
			continue
		case lexer.TokenNewline:
			atStart = true
			continue
		case lexer.TokenEOF:
			continue
		case lexer.TokenLParen, lexer.TokenLBracket, lexer.TokenLBrace:
			depth++
		case lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
			depth--
		}
		if atStart && indent == 0 && depth <= 1 && t.Type != lexer.TokenElse {
			starts[t.Line] = true
		}
		atStart = false
	}
	var chunks []string
	var cur strings.Builder
	flush := func() {
		if strings.TrimSpace(cur.String()) == "" {
			return
		}
		if _, errs := Parse(cur.String(), ""); len(errs) == 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
		}
	}
	for i, line := range strings.SplitAfter(src, "\n") {
		if starts[i+1] {
			flush()
		}
		cur.WriteString(line)
	}
	if strings.TrimSpace(cur.String()) != "" {
		chunks = append(chunks, cur.String())
	}
	return chunks
}
