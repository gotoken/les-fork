// tokfmt: token-stream-only formatter experiment. Keeps every token, comment
// and line break; normalizes indentation, trailing blanks, runs of blanks,
// blank after ',' and runs of blank lines. Uses lexer metadata only.
package main

import (
	"fmt"
	"sort"
	"strings"

	"les/exp/corpus"
	"les/pkg/lexer"
)

type piece struct {
	start, end int
	text       string
	comment    bool
}

func pieces(src string) []piece {
	l := lexer.NewLexerWithOptions(src, lexer.Options{Comments: true, Tokens: true})
	for l.NextToken().Type != lexer.TokenEOF {
	}
	md := l.Metadata()
	var ps []piece
	for _, t := range md.Tokens {
		if !t.Synthetic {
			ps = append(ps, piece{t.Span.Start, t.Span.End, src[t.Span.Start:t.Span.End], false})
		}
	}
	for _, c := range md.Comments {
		ps = append(ps, piece{c.Span.Start, c.Span.End, strings.TrimRight(c.Text, " \t"), true})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].start < ps[j].start })
	// What lies between them and is not blank: '\', '+;', '-;', ';;'.
	var out []piece
	at := 0
	gap := func(to int) {
		for at < to {
			for at < to && strings.ContainsRune(" \t\r\n", rune(src[at])) {
				at++
			}
			s := at
			for at < to && !strings.ContainsRune(" \t\r\n", rune(src[at])) {
				at++
			}
			if at > s {
				out = append(out, piece{s, at, src[s:at], false})
			}
		}
	}
	for _, p := range ps {
		gap(p.start)
		out = append(out, p)
		at = p.end
	}
	gap(len(src))
	return out
}

func format(src string, commas bool) string {
	ps := pieces(src)
	var b strings.Builder
	var stack = []int{0}
	depth, prevEnd, shift := 0, 0, 0
	cont := false
	for i, p := range ps {
		g := src[prevEnd:p.start]
		nl := strings.Count(g, "\n")
		if i == 0 || nl > 0 {
			ls := strings.LastIndex(src[:p.start], "\n") + 1
			w := 0
			for _, r := range src[ls:p.start] {
				if r == '\t' {
					w += 4
				} else if r == ' ' {
					w++
				}
			}
			out := 0
			if depth > 0 || cont {
				out = max(0, w+shift)
			} else {
				if !p.comment {
					for len(stack) > 1 && stack[len(stack)-1] > w {
						stack = stack[:len(stack)-1]
					}
					if w > stack[len(stack)-1] {
						stack = append(stack, w)
					}
					out = 4 * (len(stack) - 1)
				} else {
					// A comment line takes the level of the next code line
					// unless it is indented differently.
					k := i
					for k < len(ps) && ps[k].comment {
						k++
					}
					lv := 0
					for lv+1 < len(stack) && stack[lv+1] <= w {
						lv++
					}
					out = 4 * lv
					if k < len(ps) {
						nls := strings.LastIndex(src[:ps[k].start], "\n") + 1
						nw := 0
						for _, r := range src[nls:ps[k].start] {
							if r == '\t' {
								nw += 4
							} else if r == ' ' {
								nw++
							}
						}
						if nw == w && w > stack[len(stack)-1] {
							out = 4 * len(stack)
						}
					}
				}
				shift = out - w
			}
			if i > 0 {
				b.WriteString(strings.Repeat("\n", min(nl, 3)))
			}
			b.WriteString(strings.Repeat(" ", out))
		} else if p.comment {
			b.WriteString("  ")
		} else if commas && ps[i-1].text == "," && p.text != ")" && p.text != "]" && p.text != "}" {
			b.WriteString(" ")
		} else if strings.TrimSpace(g) == "" && g != "" {
			b.WriteString(" ")
		}
		b.WriteString(p.text)
		if !p.comment {
			cont = p.text == "\\"
			switch p.text {
			case "(", "[", "{":
				depth++
			case ")", "]", "}":
				depth = max(0, depth-1)
			}
		}
		prevEnd = p.end
	}
	if b.Len() > 0 {
		b.WriteString("\n")
	}
	return b.String()
}

func comments(src string) (out []string) {
	for _, p := range pieces(src) {
		if p.comment {
			out = append(out, p.text)
		}
	}
	return
}

func main() {
	n, changed, bad, nonIdem, lost := 0, 0, 0, 0, 0
	for _, src := range corpus.Valid() {
		n++
		f := format(src, true)
		if f != src {
			changed++
		}
		if d := corpus.SameParse(src, f); d != "" {
			bad++
			if bad <= 12 {
				fmt.Printf("DIFF %s\n  %.200q\n  %.200q\n", d, src, f)
			}
			continue
		}
		if format(f, true) != f {
			nonIdem++
			if nonIdem <= 5 {
				fmt.Printf("NONIDEM\n  %.300q\n  %.300q\n  %.300q\n", src, f, format(f, true))
			}
		}
		if fmt.Sprint(comments(src)) != fmt.Sprint(comments(f)) {
			lost++
		}
	}
	fmt.Println("valid", n, "changed", changed, "ast-diff", bad, "non-idempotent", nonIdem, "comments-changed", lost)
}
