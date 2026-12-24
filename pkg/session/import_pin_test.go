package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/parser"
)

type importHost struct {
	t   *testing.T
	dir string
	s   *Session
	out strings.Builder
	n   int
}

func newImportHost(t *testing.T, reread bool) *importHost {
	h := &importHost{t: t, dir: t.TempDir()}
	h.s = New(Config{BaseDir: h.dir, Stdin: strings.NewReader(""), Stdout: &h.out, Stderr: &h.out, RereadModules: reread})
	return h
}

func (h *importHost) write(name, src string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.dir, name+".les"), []byte(src), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h *importHost) want(src string, stage Stage, out, errPart string) {
	h.t.Helper()
	h.n++
	h.out.Reset()
	o := h.s.Eval(parser.ParseFileRanges(fmt.Sprintf("<repl:%d>", h.n), src))
	msg := ""
	if o.Err != nil {
		msg = o.Err.Error()
	}
	if o.Stage != stage || h.out.String() != out || !strings.Contains(msg, errPart) || (errPart == "") != (msg == "") {
		h.t.Errorf("%q: stage %d, output %q, error %q; want %d, %q, %q", src, o.Stage, h.out.String(), msg, stage, out, errPart)
	}
}

const (
	lzInt    = "def Val(): Int:\n    return 1\n"
	lzString = "def Val(): String:\n    return \"str\"\n"
	useF     = "def f(): Int:\n    import lz\n    return lz::Val()\n"
)

// Once a module is initialized, later inputs are checked against that version,
// even if it was first initialized by a function and its file has changed.
func TestInitializedModuleIsChecked(t *testing.T) {
	for _, reread := range []bool{false, true} {
		t.Run(fmt.Sprint("reread=", reread), func(t *testing.T) {
			h := newImportHost(t, reread)
			h.write("lz", lzInt)
			h.want(useF, OK, "", "")
			h.want("print(f())\n", OK, "1", "")
			h.write("lz", lzString)
			for range 2 {
				h.want("import lz\nn: Int = lz::Val()\nprint(n)\n", OK, "1", "")
			}
			h.want("s: String = lz::Val()\n", Type, "", "type mismatch")
		})
	}
}

// An input that was checked against the new file, but that initializes the
// checked version of an earlier function first, is refused once. The checker
// forgets the version that it had read.
func TestInitializedWhileRunning(t *testing.T) {
	h := newImportHost(t, false)
	h.write("lz", lzInt)
	h.want(useF, OK, "", "")
	h.write("lz", lzString)
	h.want("print(f())\nimport lz\n", Runtime, "1", "module 'lz' is not the version that <repl:2> was checked with")
	h.want("import lz\nn: Int = lz::Val()\nprint(n)\n", OK, "1", "")
}

// The version of a module includes the versions of what it imports: here the
// content of a is the same, and only lz differs.
func TestVersionIncludesImports(t *testing.T) {
	for _, reread := range []bool{false, true} {
		t.Run(fmt.Sprint("reread=", reread), func(t *testing.T) {
			h := newImportHost(t, reread)
			h.write("a", "import lz\ndef Get():\n    return lz::Val()\n")
			h.write("lz", lzInt)
			h.want("def f(): Int:\n    import a\n    return a::Get()\n", OK, "", "")
			h.write("lz", lzString)
			h.want("def g(): String:\n    import a\n    return a::Get()\n", OK, "", "")
			h.write("lz", lzInt)
			h.want("print(f())\n", OK, "1", "")
			h.want("s: String = g()\nprint(s)\n", Runtime, "", "module 'a' is not the version that <repl:2> was checked with")
		})
	}
}

// Shared dependencies must not be checked once per path to them: this would not
// end. The counts are pinned in package types.
func TestDeepSharedImports(t *testing.T) {
	const levels = 20
	for _, reread := range []bool{false, true} {
		h := newImportHost(t, reread)
		for i := range levels {
			src := "def V(): Int:\n    return 1\n"
			if i+1 < levels {
				src = fmt.Sprintf("import a%d\nimport b%d\n", i+1, i+1) + src
			}
			h.write(fmt.Sprintf("a%d", i), src)
			h.write(fmt.Sprintf("b%d", i), src)
		}
		h.want("def f(): Int:\n    import a0\n    import b0\n    return a0::V() + b0::V()\n", OK, "", "")
		h.want("print(f())\n", OK, "2", "")
		h.want("import a0\nimport b0\nprint(a0::V())\n", OK, "1", "")
	}
}

// The message for an import written in a module says what can be done about it.
func TestVersionDiagnosticInModule(t *testing.T) {
	h := newImportHost(t, true)
	h.write("lz", lzInt)
	h.write("a", "def AVal(): Int:\n    import lz\n    return lz::Val()\n")
	h.want("import a\n", OK, "", "")
	h.write("lz", lzString)
	h.want("print(a::AVal())\n", Runtime, "", "a.les was checked with; import that module again, or start a new session if it is already initialized")
}

// Known counterexample, also of the command line interpreter: a module is found
// by name, so another module of the same name is taken for it, and a value does
// not agree with its static type.
func TestSameNameModulesAreConfused(t *testing.T) {
	const strVal = "def V(): String:\n    return \"text\"\n"
	const intVal = "def V(): Int:\n    return 1\n"

	h := newImportHost(t, false)
	if err := os.Mkdir(filepath.Join(h.dir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.write("a/x", strVal)
	h.write("x", intVal)
	h.want("import \"a/x\"\n", OK, "", "")
	h.want("import x\n", OK, "", "")
	h.want("n: Int = x::V()\nprint(n)\n", OK, "text", "") // n: Int holds a String

	h = newImportHost(t, false)
	h.write("other", strVal)
	h.write("lz", intVal)
	h.want("def f(): Int:\n    import lz\n    return lz::V()\n", OK, "", "")
	h.want("import other as lz\n", OK, "", "")
	h.want("n: Int = f()\nprint(n)\n", OK, "text", "") // so does this n
}
