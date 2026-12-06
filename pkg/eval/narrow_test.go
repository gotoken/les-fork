package eval

import (
	"strings"
	"testing"
)

func TestNarrowEmbeddingPrototype004(t *testing.T) {
	for _, tt := range []struct{ name, code, out, err string }{
		{"builtin_interface", "struct Wrap:\n    Error\nw = Wrap(Error: 1)\nprint w.Error", "", "cannot embed interface 'Error'"},
		{"user_interface", "interface Reader:\n    Read(): Int\nstruct Wrap:\n    Reader\nw = Wrap(Reader: 1)\nprint w.Reader", "", "cannot embed interface 'Reader'"},
		{"unresolved_is_not_categorically_rejected", "struct Wrap:\n    Absent\nw = Wrap(Absent: 3)\nprint w.Absent", "3", ""},
		{"concrete_structure", "struct Part:\n    N: Int\nstruct Wrap:\n    Part\nw = Wrap(Part: Part(N: 3))\nprint w.N", "3", ""},
		{"interface_typed_direct_field_is_not_embedding", "interface Reader:\n    Read(): Int\nstruct Part:\n    def Read() -> Int:\n        3\nstruct Wrap:\n    r: Reader\nw = Wrap(r: Part())\nprint w.r.Read()", "3", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runLesCode(tt.code)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("wanted %q; output %q, err %v", tt.err, out, err)
				}
				return
			}
			if err != nil || out != tt.out {
				t.Fatalf("wanted %q; output %q, err %v", tt.out, out, err)
			}
		})
	}
}
