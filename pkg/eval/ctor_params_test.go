package eval

import (
	"os"
	"path/filepath"
	"testing"
)

// Constructor calls that the type checker accepts after matching arguments
// with parameters give the same values with and without it.
func TestConstructorArgumentMatching(t *testing.T) {
	dir := t.TempDir()
	mod := `module m1
struct P:
    x: Int
    y: String
    def init(x: Int, y: String):
        ()
`
	if err := os.WriteFile(filepath.Join(dir, "m1.les"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	const init = `struct P:
    x: Int
    y: String
    def init(x: Int, y: String):
        ()
`
	const fields = `struct P:
    x: Int
    y: String
    z: Int = 9
`
	tests := []struct {
		name, code, expected string
	}{
		{
			name:     "positional after a name",
			code:     init + `p = P(x: 1, "b")` + "\nprint p.x, p.y",
			expected: "1b",
		},
		{
			name: "generic positional after a name",
			code: `struct P[T]:
    n: Int
    v: T
    def init(n: Int, v: T):
        ()
p = P(n: 1, "b")
s: String = p.v
print p.n, s`,
			expected: "1b",
		},
		{
			name:     "module positional after a name",
			code:     "import m1\n" + `p = m1::P(x: 1, "b")` + "\nprint p.x, p.y",
			expected: "1b",
		},
		{
			name: "variadic after a name",
			code: `struct P:
    n: Int
    k: Int
    def init(n: Int, *r: Int):
        self.k = r[0] * 10 + r[1]
p = P(2, 3, n: 1)
print p.n, p.k`,
			expected: "123",
		},
		{
			name:     "copy-update",
			code:     fields + `a = P(1, "a")` + "\nb = P(a, z: 2)\nprint b.x, b.y, b.z",
			expected: "1a2",
		},
		{
			name: "copy-update of a first argument of unknown type",
			code: fields + `def f(v):
    P(v, z: 2)
b = f(P(1, "a"))
print b.x, b.y, b.z`,
			expected: "1a2",
		},
		{
			name: "embedded struct left out",
			code: `struct C:
    v: Int = 3
struct P:
    C
    x: Int
p = P(x: 1)
print p.x, p.v`,
			expected: "13",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			unchecked, checked := runScriptBothModes(t, dir, tt.code)
			if unchecked != tt.expected || checked != tt.expected {
				t.Fatalf("expected %q, got unchecked %q, checked %q", tt.expected, unchecked, checked)
			}
		})
	}
}
