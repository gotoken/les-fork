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
		{"closure of a failed statement", "f = ||: 0\nif true:\n    r = 5\n    f = ||: r\n    1/0!\n\nr = \"s\"\nn: Int = f()\nprint(n)\nprint(n + 1)\n", "01",
			"Runtime Error: <repl:2>:4: division by zero at col 5\n", 0},
		{"continuation, comment line", "print 1 \\\n# c\nprint 2\n", "12", "", 0},
		// An explicit continuation is not run by an empty line or the end of input.
		{"continuation, empty line", "print 1 \\\n\nprint 2\n", "2", "Incomplete input: <repl:1> was not run\n", 0},
		{"continuation, end of input", "print 1 \\\n", "", "Incomplete input: <repl:1> was not run\n", 1},
		{"continuation, completed", "print 1 + \\\n2\n", "3", "", 0},
		{"no body, empty line", "if true:\n\nprint 2\n", "2", "Incomplete input: <repl:1> was not run\n", 0},
		{"no body, end of input", "def f():\n", "", "Incomplete input: <repl:1> was not run\n", 1},
		{"open bracket, empty line", "print (1,\n\nprint 2\n", "2",
			"Syntax Error: <repl:1>:3: unexpected token end of file at col 1\nSyntax Error: <repl:1>:3: expected ')', got end of file at col 1\n", 0},
		{"open bracket, end of input", "print (1,\n", "",
			"Syntax Error: <repl:1>:2: unexpected token end of file at col 1\nSyntax Error: <repl:1>:2: expected ')', got end of file at col 1\n", 1},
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
