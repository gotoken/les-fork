package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/parser"
)

// An import in a function body runs after checking. The module that it then
// gets is the version that the body was checked with, whatever its file holds.
func TestImportedVersion(t *testing.T) {
	const (
		v1   = "print \"load;\"\ndef Val(): Int:\n    return 1\n"
		v2   = "print \"load;\"\ndef Val(): String:\n    return \"str\"\n"
		f    = "def f(): Int:\n    import lz\n    return lz::Val()\n"
		diag = "module 'lz' is not the version that <repl:1> was checked with; enter the code that imports it again"
	)
	type step struct {
		src, out, err string
		stage         Stage
	}
	type mode struct{ reread, keep []step }
	ok := func(src, out string) step { return step{src, out, "", OK} }
	fails := func(src, out, err string) step { return step{src, out, err, Runtime} }
	call := "n: Int = f()\nprint(n)\n"
	same := func(steps ...step) mode { return mode{steps, steps} }

	for _, c := range []struct {
		name  string
		files map[string]string
		steps func(write func(name, src string), move func(name string)) mode
	}{
		{"rewritten before the call", map[string]string{"lz": v1}, func(write func(string, string), _ func(string)) mode {
			return mode{
				reread: []step{ok(f, ""), {src: "#" + v2}, fails(call, "", diag)},
				keep:   []step{ok(f, ""), {src: "#" + v2}, ok(call, "load;1")},
			}
		}},
		{"new version imported first", map[string]string{"lz": v1}, func(write func(string, string), _ func(string)) mode {
			return same(ok(f, ""), step{src: "#" + v2}, ok("import lz\n", "load;"), fails(call, "", diag))
		}},
		{"imported before the function", map[string]string{"lz": v1}, func(write func(string, string), _ func(string)) mode {
			return same(ok("import lz\n", "load;"), step{src: "#" + v2}, ok(f, ""), ok(call, "1"))
		}},
		{"imported by the top of a module", map[string]string{"lz": v1, "a": "import lz\ndef AVal(): Int:\n    return lz::Val()\n"}, func(write func(string, string), _ func(string)) mode {
			g := "def f(): Int:\n    import a\n    return a::AVal()\n"
			return mode{
				reread: []step{ok(g, ""), {src: "#" + v2}, fails(call, "", diag[:strings.Index(diag, "<")])},
				keep:   []step{ok(g, ""), {src: "#" + v2}, ok(call, "load;1")},
			}
		}},
		{"imported by a function of a module", map[string]string{"lz": v1, "a": "def AVal(): Int:\n    import lz\n    return lz::Val()\n"}, func(write func(string, string), _ func(string)) mode {
			use := "n: Int = a::AVal()\nprint(n)\n"
			return mode{
				reread: []step{ok("import a\n", ""), {src: "#" + v2}, fails(use, "", diag[:strings.Index(diag, "<")])},
				keep:   []step{ok("import a\n", ""), {src: "#" + v2}, ok(use, "load;1")},
			}
		}},
		{"file moved away", map[string]string{"lz": v1}, func(_ func(string, string), move func(string)) mode {
			return mode{
				reread: []step{ok(f, ""), {src: "-lz"}, fails(call, "", "module file not found")},
				keep:   []step{ok(f, ""), {src: "-lz"}, ok(call, "load;1")},
			}
		}},
		{"initialization failed once", map[string]string{"lz": "x = 1 / 0\nprint(x)\n"}, func(write func(string, string), _ func(string)) mode {
			return same(fails("import lz\n", "", "division by zero"), step{src: "#" + v2}, ok("import lz\nprint(lz::Val())\n", "load;str"))
		}},
	} {
		for _, reread := range []bool{false, true} {
			name := map[bool]string{false: "keeps/", true: "rereads/"}[reread] + c.name
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				write := func(name, src string) {
					if err := os.WriteFile(filepath.Join(dir, name+".les"), []byte(src), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				move := func(name string) {
					if err := os.Rename(filepath.Join(dir, name+".les"), filepath.Join(dir, name+".old")); err != nil {
						t.Fatal(err)
					}
				}
				for name, src := range c.files {
					write(name, src)
				}
				m := c.steps(write, move)
				steps := m.keep
				if reread {
					steps = m.reread
				}
				var out strings.Builder
				s := New(Config{BaseDir: dir, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &out, RereadModules: reread})
				n := 0
				for _, st := range steps {
					// "#..." rewrites lz.les and "-name" moves a module away.
					switch {
					case strings.HasPrefix(st.src, "#"):
						write("lz", st.src[1:])
						continue
					case strings.HasPrefix(st.src, "-"):
						move(st.src[1:])
						continue
					}
					n++
					out.Reset()
					o := s.Eval(parser.ParseFileRanges("<repl:"+string(rune('0'+n))+">", st.src))
					msg := ""
					if o.Err != nil {
						msg = o.Err.Error()
					}
					if o.Stage != st.stage || out.String() != st.out || !strings.Contains(msg, st.err) || (st.err == "") != (msg == "") {
						t.Errorf("%q: stage %d, output %q, error %q; want %d, %q, %q", st.src, o.Stage, out.String(), msg, st.stage, st.out, st.err)
					}
				}
			})
		}
	}
}
