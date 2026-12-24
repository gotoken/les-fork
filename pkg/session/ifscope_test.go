package session

import (
	"strings"
	"testing"

	"les/pkg/parser"
)

// The scope of the body of an if statement, as it is now: the checker treats it
// as an inner scope and the evaluator does not. The columns after "now" say what
// candidate rules would give; none of them is implemented.
//
//	A: a name is visible after the if only if every branch that goes on binds it
//	   with one type
//	B: a name introduced in a branch is never visible outside it
//	C: a name bound by any branch is visible, with the union of the types
//
// "rejected" is a type error, "unbound" a run that stops at an undefined name,
// anything else the output of a run.
func TestIfScope(t *testing.T) {
	const rejected, unbound = "rejected", "unbound"
	for _, c := range []struct {
		name, src string
		now       string
		warned    bool
		a, b, cc  string
	}{
		{"one branch, taken", "if true:\n    r = 5\nprint(r)\n", "5", false, rejected, rejected, "5"},
		{"one branch, read as another type", "if true:\n    r = 5\nn: String = r\nprint(n)\n", "5", false, rejected, rejected, rejected},
		{"one branch, not taken", "if false:\n    r = 5\nprint(r)\n", unbound, false, rejected, rejected, unbound},
		{"in a function, taken", "def f(b: Bool) -> Int:\n    if b:\n        r = 5\n    r\nprint(f(true))\n", "5", false, rejected, rejected, "5"},
		{"in a function, not taken", "def f(b: Bool) -> Int:\n    if b:\n        r = 5\n    r\nprint(f(false))\n", unbound, false, rejected, rejected, unbound},
		{"read by a lazy binding", "if false:\n    r = 5\ny = r\n", "", true, rejected, rejected, ""},
		{"both branches, one type", "if true:\n    r = 5\nelse:\n    r = 6\nn: Int = r\nprint(n)\n", "5", false, "5", rejected, "5"},
		{"both branches, two types", "if true:\n    r = 5\nelse:\n    r = \"s\"\nn: String = r\nprint(n)\n", "5", false, rejected, rejected, rejected},
		{"other branch returns", "def f(b: Bool) -> Int:\n    if b:\n        r = 5\n    else:\n        return 0\n    r\nprint(f(true), f(false))\n", "50", false, "50", rejected, "50"},
		{"else if, all bind", "n = 2\nif n == 1:\n    r = 1\nelse if n == 2:\n    r = 2\nelse:\n    r = 3\nprint(r)\n", "2", false, "2", rejected, "2"},
		{"bound again outside", "if true:\n    r = 5\n    g = ||: r\n    print(g())\nr = \"s\"\nif true:\n    print(r)\n    h = ||: r\n    print(h())\n", "5ss", false, "5ss", "5ss", rejected},
		{"closure of the branch after rebinding", "g = ||: 0\nif true:\n    r = 5\n    g = ||: r\nr = \"s\"\nprint(g())\n", "s", false, "5", "5", rejected},
		{"outer name, same type", "x = 1\nif true:\n    x = 2\nprint(x)\n", "2", false, "2", "2", "2"},
		{"outer name, another type", "x = 1\nif true:\n    x = \"s\"\nn: Int = x\nprint(n)\n", "s", false, rejected, rejected, rejected},
	} {
		var out strings.Builder
		s := New(Config{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out})
		o := s.Eval(parser.ParseFile("<repl:1>", c.src))
		got := out.String()
		switch {
		case o.Stage == Type:
			got = rejected
		case o.Stage == Runtime && strings.Contains(o.Err.Error(), "undefined identifier: r"):
			got = unbound
		case o.Stage != OK:
			got = o.Err.Error()
		}
		if got != c.now || (len(o.Warnings) > 0) != c.warned {
			t.Errorf("%s: %q with %d warnings, want %q", c.name, got, len(o.Warnings), c.now)
		}
		if c.now != c.a {
			t.Logf("against A: %-40s now %-8q A %-8q B %-8q C %q", c.name, c.now, c.a, c.b, c.cc)
		}
	}
}
