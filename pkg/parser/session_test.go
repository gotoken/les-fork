package parser

import (
	"testing"

	"les/pkg/lexer"
)

func state(src string) (incomplete, open bool, p *Parser) {
	p = NewParser(lexer.NewLexer(src))
	p.ParseProgram()
	return p.Incomplete(), p.OpenBlock(), p
}

func TestIncomplete(t *testing.T) {
	for _, tc := range []struct {
		src        string
		incomplete bool
		open       bool
	}{
		{"x = 1\n", false, false},
		{"x = (1,\n", true, false},
		{"x = [1\n", true, false},
		{"x = {\"a\": 1,\n", true, false},
		{"x = 1 +\n", true, false},
		{"x = 1 \\\n", true, false},
		{"x = 1 \\", true, false},
		{"x = 1 + \\ # c\n", true, false},
		{"x = 1 \\\ny\n", false, false},
		{"def f():\n", true, false},
		{"if true:\n", true, false},
		{"for:\n", true, false},
		{"f = |a|:\n", true, false},
		{"struct S:\n", true, false},
		{"interface I:\n", true, false},
		{"match x:\n", true, false},
		{"def f():\n    return 1\n", false, true},
		{"if true:\n    x = 1\n", false, true},
		{"if true:\n    x = 1\nelse:\n", true, false},
		{"if true:\n    x = 1\ny = 2\n", false, false},
		{"x = (]\n", false, false},
		{")\n", false, false},
		{"x = = 1\n", false, false},
		{"def 1():\n", false, false},
		{"struct:\n", false, false},
		{"x = = 1\ny = (\n", false, false},
		{"x = 'abc\n", false, false},
	} {
		inc, open, p := state(tc.src)
		if inc != tc.incomplete || (!inc && open != tc.open) {
			t.Errorf("%q: incomplete=%v open=%v diags=%+v", tc.src, inc, open, p.Diagnostics())
		}
	}
}

func TestDiagnosticsMatchErrors(t *testing.T) {
	_, _, p := state("x = = 1\ny = (\n")
	d := p.Diagnostics()
	if len(d) != len(p.Errors()) || len(d) < 2 || d[0].AtEOF || !d[len(d)-1].AtEOF {
		t.Errorf("%+v %v", d, p.Errors())
	}
}
