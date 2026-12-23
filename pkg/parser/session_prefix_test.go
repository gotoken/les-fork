package parser

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"les/pkg/lexer"
)

// Set LES_SESSION_PREFIX=1 to check Incomplete on every prefix (cut before each
// token and at each line end) of the valid sources in the repository. Such a
// prefix can be completed, so reporting an error that is not Incomplete is wrong.

func parseTimed(src string) *Parser {
	ch := make(chan *Parser, 1)
	go func() {
		p := NewParser(lexer.NewLexer(src))
		p.ParseProgram()
		ch <- p
	}()
	select {
	case p := <-ch:
		return p
	case <-time.After(2 * time.Second):
		return nil
	}
}

func cutPoints(src string) []int {
	runes := []rune(src)
	lineStart := []int{0}
	cuts := map[int]bool{}
	for i, r := range runes {
		if r == '\n' {
			lineStart = append(lineStart, i+1)
			cuts[i] = true
			cuts[i+1] = true
		}
	}
	l := lexer.NewLexer(src)
	for range len(runes) * 2 {
		t := l.NextToken()
		if t.Type == lexer.TokenEOF {
			break
		}
		if t.Line-1 < len(lineStart) {
			if at := lineStart[t.Line-1] + t.Col - 1; at > 0 && at < len(runes) {
				cuts[at] = true
			}
		}
	}
	var res []int
	for c := range cuts {
		res = append(res, c)
	}
	sort.Ints(res)
	return res
}

func TestPrefixCorpus(t *testing.T) {
	if os.Getenv("LES_SESSION_PREFIX") == "" {
		t.Skip("set LES_SESSION_PREFIX=1")
	}
	var sources []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			sources = append(sources, s)
		}
	}
	files, _ := filepath.Glob("../../examples/*.les")
	more, _ := filepath.Glob("../../examples/yaml/*.les")
	for _, f := range append(files, more...) {
		b, _ := os.ReadFile(f)
		add(string(b))
	}
	tests, _ := filepath.Glob("../*/*_test.go")
	for _, f := range tests {
		if strings.Contains(f, "session") {
			continue
		}
		tree, err := goparser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		goast.Inspect(tree, func(n goast.Node) bool {
			if lit, ok := n.(*goast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil && strings.Contains(s, "\n") {
					add(s)
				}
			}
			return true
		})
	}
	var valid, prefixes, incomplete, accepted, open, wrong, timeouts, lines, wrongAtLine int
	causes := map[string]int{}
	examples := map[string]string{}
	for _, src := range sources {
		if p := parseTimed(src); p == nil || len(p.Errors()) != 0 {
			continue
		}
		valid++
		runes := []rune(src)
		for _, c := range cutPoints(src) {
			prefix := string(runes[:c])
			p := parseTimed(prefix)
			if p == nil {
				timeouts++
				continue
			}
			prefixes++
			if strings.HasSuffix(prefix, "\n") {
				lines++
			}
			switch {
			case p.Incomplete():
				incomplete++
			case len(p.Errors()) == 0:
				accepted++
				if p.OpenBlock() {
					open++
				}
			default:
				wrong++
				if !strings.HasSuffix(prefix, "\n") {
					continue
				}
				wrongAtLine++
				msg := p.Diagnostics()[0].Message
				causes[msg]++
				if old, ok := examples[msg]; !ok || len(prefix) < len(old) {
					examples[msg] = prefix
				}
			}
		}
	}
	t.Logf("sources %d, prefixes %d: incomplete %d, no error %d (open block %d), wrongly unfixable %d, parser timeouts %d",
		valid, prefixes, incomplete, accepted, open, wrong, timeouts)
	t.Logf("prefixes ending in a newline: %d, wrongly unfixable %d", lines, wrongAtLine)
	for msg, n := range causes {
		t.Logf("%4d %s: %q", n, msg, clipTail(examples[msg]))
	}
}

// Errors that no continuation can repair must not be reported as Incomplete.
func TestUnfixableInputs(t *testing.T) {
	inputs := []string{
		"x = (]\n", "x = [)\n", "x = {]\n", ")\n", "]\n", "}\n", "x = = 1\n", "x = 1 2 3 = 4\n",
		"def 1():\n    1\n", "def ():\n    1\n", "struct:\n", "struct 1:\n", "interface:\n", "import 1\n",
		"module 1\n", "break\n", "continue\n", "x = 'abc\n", "x = \"abc\n", "x = 1 \\ y\n",
		"x = $\n", "x = a.1\n", "def f(a = 1, b):\n    1\n", "x = []\ny = x[]\n", "x = @ y\n",
		"else:\n", "x = 1 else\ny = 2\n",
	}
	suffixes := []string{"", "1\n", ")\n", "]\n", "}\n", "'\n", "\"\n", "    1\n", ":\n    1\n", "y = 1\n"}
	for _, in := range inputs {
		p := parseTimed(in)
		if len(p.Errors()) == 0 {
			t.Logf("accepted by the parser, not usable: %q", in)
			continue
		}
		repaired := ""
		for _, s := range suffixes {
			if q := parseTimed(in + s); q != nil && len(q.Errors()) == 0 {
				repaired = s
			}
		}
		if repaired != "" {
			t.Logf("repairable by %q, not usable: %q", repaired, in)
			continue
		}
		if p.Incomplete() {
			t.Errorf("%q reported as incomplete: %+v", in, p.Diagnostics()[0])
		}
	}
}

func clipTail(s string) string {
	if len(s) > 120 {
		return "..." + s[len(s)-120:]
	}
	return s
}
