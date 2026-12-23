package parser

import "testing"

func TestParseFileStatus(t *testing.T) {
	for _, c := range []struct {
		src    string
		status Status
		errors bool
	}{
		{"x = 1\n", Complete, false},
		{"", Complete, false},
		{"def f():\n    return 1\n", Open, false},
		{"def f():\n    return 1\n\n", Open, false},
		{"def f():\n    return 1\nx = 1\n", Complete, false},
		{"if true:\n", Incomplete, false},
		{"x = 1 \\\n", Incomplete, false},
		{"x = (1,\n", Incomplete, true},
		{"x = )\n", Invalid, true},
		// Gap: the lexer accepts a string that is not closed.
		{"x = \"abc", Complete, false},
		{"x = 'abc\n", Complete, false},
	} {
		f := ParseFile("t", c.src)
		if f.Status() != c.status || (len(f.Diagnostics) > 0) != c.errors {
			t.Errorf("%q: status %d, diagnostics %v; want status %d, errors %v", c.src, f.Status(), f.Diagnostics, c.status, c.errors)
		}
		if f.Name != "t" || f.Source != c.src || f.Program == nil || f.Program.Filename != "t" {
			t.Errorf("%q: unexpected file %+v", c.src, f)
		}
	}
}
