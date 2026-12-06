package eval

import "testing"

func TestNarrowBoundaries004(t *testing.T) {
	for _, tt := range []struct{ name, code string }{
		{"declaration_without_construction", "struct Wrap:\n    Error\nprint 4"},
		{"custom_init", "struct Wrap:\n    Error\n    n: Int\n    def init(n: Int):\n        @n = n\nw = Wrap(3)\nprint w.n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runLesCode(tt.code)
			t.Logf("stdout=%q err=%v", out, err)
		})
	}
}
