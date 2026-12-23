package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestScript(t *testing.T) {
	for _, c := range []struct {
		name, in, out, errOut string
		code                  int
	}{
		{"values", "x = 1\nx + 2\n(x, x + 1)\n", "3\n(1, <thunk>)\n", "", 0},
		{"block ended by an empty line", "def f(n: Int):\n    n * 2\n\nf(4)\n", "8\n", "", 0},
		{"else after a block", "if false:\n    print(1)\nelse:\n    print(2)\n\n", "2", "", 0},
		{"open bracket", "y = (1,\n2)\ny[1]\n", "2\n", "", 0},
		{"errors keep the session", "a = 1\nb = )\nc: Int = \"s\"\nd = 1 / 0\nprint(d)\na\n", "1\n",
			"Syntax Error: <repl:2>:1: unexpected token ')' at col 5\n" +
				"Type Error: <repl:3>:1: type mismatch for variable 'c': expected Int, got String at col 1\n" +
				"Runtime Error: <repl:4>:1: division by zero at col 7\n", 0},
		{"program input", "line = gets()\nprint(line)\ndata for gets\n1 + 1\n", "data for gets2\n", "", 0},
		{"last input without newline", "if true:\n    print(3)", "3", "", 0},
		{"exit", "print(1)\nexit(4)\nprint(2)\n", "1", "", 4},
		// Gap: an unterminated string is accepted.
		{"unterminated string", "s = \"ab\ns\n", "\"ab\\n\"\n", "", 0},
	} {
		var out, errOut strings.Builder
		code := run(strings.NewReader(c.in), &out, &errOut)
		msgs := regexp.MustCompile(`(?m)^([>.] )+`).ReplaceAllString(errOut.String(), "")
		msgs = strings.TrimRight(msgs, "> .")
		if code != c.code || out.String() != c.out || msgs != c.errOut {
			t.Errorf("%s: code %d, out %q, messages %q; want %d, %q, %q", c.name, code, out.String(), msgs, c.code, c.out, c.errOut)
		}
	}
}
