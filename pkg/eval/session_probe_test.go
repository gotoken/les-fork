package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Targeted comparisons of split sessions with whole-program checked evaluation
// for constructs that cross inputs. Inputs are separated by "---\n". Known
// differences are pinned by the third field.
func TestSessionCrossInputProbes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte("struct P:\n    X: Int\nstruct Box[T]:\n    V: T\ndef Wrap[T](v: T): Box[T]:\n    return Box(v)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	probes := []struct {
		name, src string
		differs   bool
	}{
		{"init default with generic call", "struct Box[T]:\n    v: T\ndef mk[T](v: T): Box[T]:\n    return Box(v)\n---\nstruct S:\n    b: Box[Int]\n    s: Bool\n    def init(b: Box[Int] = mk(1)):\n        self.b = b\n        self.s = b is Box[Int]\n---\nprint(S().s)\n", false},
		{"init default with type test", "struct P:\n    X: Int\nstruct S:\n    ok: Bool\n    def init(ok: Bool = P(1) is P):\n        self.ok = ok\n---\nprint(S().ok)\n", false},
		{"field default with type test", "struct P:\n    X: Int\nstruct S:\n    ok: Bool = P(1) is P\n---\nprint(S().ok)\n", false},
		{"generic struct across inputs", "struct Box[T]:\n    v: T\n    def isT(x: Int | String):\n        print(x is T)\n---\nb = Box(1)\n---\nb.isT(2)\nb.isT(\"s\")\n", false},
		{"generic function across inputs", "def test[T](x: Int | String | T, y: T):\n    print(x is T)\n---\ntest(1, \"a\")\ntest(\"b\", \"a\")\n", false},
		{"imported generics across inputs", "import m\n---\nb = m::Wrap(m::P(1))\n---\ndef f(v: m::Box[m::P] | Int):\n    print(v is m::Box[m::P], v is m::Box)\n---\nf(b)\nf(1)\n", false},
		{"interface across inputs", "interface I:\n    A(): Int\n---\nstruct S:\n    def A(): Int:\n        return 1\ndef f(v: S | Int):\n    print(v is I)\n---\nf(S())\nf(2)\n", false},
		{"type name declared later", "def f(v: Int | String):\n    print(v is Later)\n---\nstruct Later:\n    X: Int\n---\nf(1)\n", false},
		{"non-local return outside def", "g = |x|:\n    return x\n---\ny = g(1)!\n", false},
		{"lazy value observes later def", "def a(): Int:\n    return b()\n---\ndef b(): Int:\n    return 2\n---\nprint(a())\n", false},
		{"rebinding before forcing", "x = 1\n---\nt = (x + 1, x)\n---\nx = 10\n---\nprint(t)\n", false},
		{"script name", "def f():\n    print(scriptName)\n---\nf()\n", false},
		{"custom writer flushed per input", "import bufio\nstruct W:\n    def Write(self, b: Bytes) -> Int | Error:\n        print \"[write]\"\n        b.Len()\n    def Flush(self) -> () | Error:\n        ()\n---\nw = bufio::Writer(W())\n---\n_ = w.WriteString(\"a\")!\n---\n_ = w.WriteString(\"b\")!\n", true},
		{"init default, same-named types", "import m\nstruct P:\n    X: Int\nstruct S:\n    ok: Bool\n    def init(ok: Bool = m::P(1) is P):\n        self.ok = ok\n---\nprint(S().ok)\n", false},
		{"def default, same-named types", "import m\nstruct P:\n    X: Int\ndef f(ok: Bool = m::P(1) is P):\n    print(ok)\n---\nf()\n", false},
		{"local same-named struct", "import m\n---\ndef f(v: m::P | String):\n    struct P:\n        X: Int\n    print(v is P, P(1) is P)\n---\nf(m::P(1))\n", false},
	}
	for _, p := range probes {
		parts := strings.Split(p.src, "---\n")
		whole := runWhole(dir, tryParse(strings.Join(parts, ""), "-e"))
		ev, out, errOut := newDiffEvaluator(dir)
		inf := newDiffInferencer(dir)
		var split outcome
		split.stage = "ok"
		line := 0
		for i, part := range parts {
			if i > 0 {
				prev := inf
				inf = inf.Next()
				prev.Compact()
			}
			prog := tryParse(strings.Repeat("\n", line)+part, "-e")
			if prog == nil {
				t.Fatalf("%s: parse %q", p.name, part)
			}
			line += strings.Count(part, "\n")
			if err := inf.InferProgram(prog); err != nil {
				split.stage, split.msg = "type", err.Error()
				break
			}
			_, err := ev.EvalNext(prog, inf)
			if split.stage, split.msg = classify(err); err != nil {
				break
			}
		}
		split.stdout, split.stderr = out.String(), errOut.String()
		same := whole.stdout == split.stdout && whole.stage == split.stage && whole.msg == split.msg
		t.Logf("%-32s same=%-5v whole=%s %q %q split=%s %q %q", p.name, same, whole.stage, whole.stdout, whole.msg, split.stage, split.stdout, split.msg)
		if same == p.differs {
			t.Errorf("%s: differs=%v", p.name, !same)
		}
	}
}

// Observation only: a failed input discards what user-created writers buffered,
// which is the behavior of a whole program ending in an error.
func TestSessionWriterAfterError(t *testing.T) {
	s := newTestSession(t, t.TempDir())
	s.want("import bufio\nstruct W:\n    def Write(self, b: Bytes) -> Int | Error:\n        print(\"[\", b.Len(), \"]\")\n        b.Len()\n    def Flush(self) -> () | Error:\n        ()\nw = bufio::Writer(W())\n", "")
	first, err := s.eval("_ = w.WriteString(\"abc\")!\nprint(1 / 0)\n")
	second, err2 := s.eval("x = 1\n")
	third, err3 := s.eval("_ = w.WriteString(\"de\")!\n")
	t.Logf("failed input %q %v; next %q %v; later write %q %v", first, err, second, err2, third, err3)
}
