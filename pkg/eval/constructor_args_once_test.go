package eval

import (
	"strings"
	"testing"
)

// Every argument of a constructor is evaluated at most once.
func TestConstructorArgsEvaluatedOnce(t *testing.T) {
	const decl = `def side(n: Int) -> Int:
    print "<", n, ">"
    n
def untyped(x): x
struct Point:
    x: Int
    y: Int
struct Pair:
    a: Int
    b: Int
    def init(a: Int, b: Int = 7):
        @a = a
        @b = b
struct Rest:
    a: Int
    xs: (Int, ...)
    def init(a: Int, *xs: Int):
        @a = a
        @xs = xs
struct Box[T]:
    v: T
    n: Int
struct Inner:
    p: Int
struct Outer:
    Inner
    z: Int
struct Holder:
    v: Int
struct Mine:
    a: Int
    b: Int
    def init(a: Int):
        @a = a
struct Tagged[T]:
    n: Int
    v: T
    def init(n: Int):
        @n = n
def one() -> Int | Error: 1
def missing() -> Int | Error: Error("no")
def point() -> Point:
    print "<p>"
    Point(1, 2)
def pair() -> Pair:
    print "<p>"
    Pair(1, 2)
`
	tests := []struct {
		name, code, want string
	}{
		{"first", "s = Point(side(1), 10)\nprint s.x, \" \", s.x", "<1>1 1"},
		{"first with init", "s = Pair(side(1), 10)\nprint s.a, \" \", s.a", "<1>1 1"},
		{"first before named", "s = Point(side(1), y: side(2))\nprint s.x, s.y", "<1><2>12"},
		{"second unused", "s = Point(10, side(2))\nprint s.x", "10"},
		{"demanded", "s = Point(side(1)!, side(2)!)\nprint s.x, s.y", "<1><2>12"},
		{"demanded with init", "s = Pair(side(1)!, side(2)!)\nprint s.a, s.b", "<1><2>12"},
		{"demanded, default omitted", "s = Pair(side(1)!)\nprint s.a, s.b", "<1>17"},
		{"demanded before named", "s = Pair(side(1)!, b: side(2)!)\nprint s.a, s.b", "<1><2>12"},
		{"demanded rest", "s = Rest(side(1)!, side(2)!, side(3))\nprint s.a, s.xs", "<1><2><3>1(2, 3)"},
		{"generic", "s = Box(side(1), side(2)!)\nprint s.v, s.n", "<2><1>12"},
		{"explicit type argument", "s = Box[Int](side(1)!, 2)\nprint s.v, s.n", "<1>12"},
		{"copy-update", "s = Point(point(), y: side(3))\nprint s.x, s.y", "<p><3>13"},
		{"copy-update demanded", "s = Point(point()!, side(3)!)\nprint s.x, s.y", "<p><3>32"},
		{"copy-update with init", "s = Pair(pair()!, b: side(3)!)\nprint s.a, s.b", "<p><3>13"},
		{"embedded", "s = Outer(Inner: Inner(side(1)!), z: side(2)!)\nprint s.p, s.z", "<2><1>12"},
		{"copy-update, else named", "s = Point(Point(side(1), 2), y: (missing() else side(5)))\nprint s.y", "<5><1>5"},
		{"constructor as value", "def ap(f): f(side(1), side(2)!)\ns = ap(Point)\nprint s.x, s.y", "<2><1>12"},
		{"demanded rest only", "s = Rest(side(1)!)\nprint s.a, s.xs", "<1>1()"},
		{"pipe", "s = side(1) |> Point(10)\nprint s.x, s.y", "<1>110"},
		{"trailing block", "s = Point(side(1), 2) do: 3\nprint s.x", "<1>1"},
		{"named field outside init", "s = Mine(1, b: side(2))\nprint s.b, s.b", "<2>22"},
		{"nested", "print Point(Point(Point(side(1)!, 2).x!, 2).x!, 2).x", "<1>1"},
		// A value read through a name is the one seen at construction.
		{"value at construction", "j = 0\ndef g() -> Int: j\ns = Point(g(), 1)!\nj = 5\nprint s.x", "0"},
		{"value at construction, named", "j = 0\ndef g() -> Int: j\ns = Point(g(), y: 1)!\nj = 5\nprint s.x", "0"},
		{"else named outside init", "j = 2\ndef g() -> Int | Error: j\ns = Mine(1, b: (g() else 9))\nprint s.a\nj = 5\nprint \" \", s.b", "1 2"},
		// Such a value is evaluated already, so it counts in the type arguments.
		{"type arguments of else named outside init", "s = Tagged(1, v: untyped((one() else 5)))\nprint s.Type(), \" \", s is Tagged[Int]", "Tagged[Int] true"},
		// A field that has not been read yet keeps the static view of its argument.
		{"type arguments of a member", "h = untyped(Holder(1))\nprint h.v\ns = Box(h.v, n: 1)!\nprint \" \", s.Type(), \" \", s is Box[Int]", "1 Box[Int] true"},
		{"type arguments", "s = Box(untyped(1), n: 1)!\nprint s.Type(), \" \", s is Box[Int]", "Box false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for mode, run := range map[string]func(*testing.T, string) (string, error){
				"checked": runPhase2CheckedCode, "unchecked": runPhase2Code,
			} {
				got, err := run(t, decl+tt.code+"\n")
				if err != nil || got != tt.want {
					t.Errorf("%s: got %q, %v; want %q", mode, got, err, tt.want)
				}
			}
		})
	}
}

// The handler of an else expression also runs only once.
func TestConstructorElseArgEvaluatedOnce(t *testing.T) {
	const code = `def fail() -> Int | Error:
    print "<f>"
    Error("no")
struct Point:
    x: Int
    y: Int
struct Pair:
    a: Int
    b: Int
    def init(a: Int):
        @a = a
`
	for _, call := range []string{
		"Point((fail() else 5), 2).x", "Point(2, (fail() else 5)).y", "Point(x: (fail() else 5), y: 2).x",
		"Pair((fail() else 5)).a", "Pair(a: (fail() else 5)).a", "Pair(1, b: (fail() else 5)).b",
	} {
		for mode, run := range map[string]func(*testing.T, string) (string, error){
			"checked": runPhase2CheckedCode, "unchecked": runPhase2Code,
		} {
			got, err := run(t, code+"print "+call+"\n")
			if want := "<f>5"; err != nil || got != want {
				t.Errorf("%s: %s: got %q, %v; want %q", mode, call, got, err, want)
			}
		}
	}
}

// An error or a return in an argument takes effect once.
func TestConstructorArgErrorAndReturn(t *testing.T) {
	const decl = `struct Point:
    x: Int
    y: Int
def boom(n: Int) -> Int:
    print "<b>"
    n / 0
def early() -> Int:
    s = Point((match 1: +; case _: +; return 42; 1 -; -;), y: 2)
    print s.x
    0
`
	for mode, run := range map[string]func(*testing.T, string) (string, error){
		"checked": runPhase2CheckedCode, "unchecked": runPhase2Code,
	} {
		for _, call := range []string{"Point(boom(1)!, 2)", "Point(boom(1), y: 2)"} {
			got, err := run(t, decl+"s = "+call+"\nprint s.x\n")
			if err == nil || got != "<b>" {
				t.Errorf("%s: %s: got %q, %v; want %q and an error", mode, call, got, err, "<b>")
				continue
			}
			msg := err.Error()
			if strings.Count(msg, "division by zero") != 1 || strings.Count(msg, " at col ") != 1 {
				t.Errorf("%s: %s: error not reported once with a position: %v", mode, call, err)
			}
		}
		if got, err := run(t, decl+"print early()\n"); err != nil || got != "42" {
			t.Errorf("%s: return: got %q, %v; want %q", mode, got, err, "42")
		}
	}
}
