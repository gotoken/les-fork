//go:build unix

package scen

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// The same file runs against the persistent session of the earlier experiment
// (side "P") and against pkg/session (side "recommended"). Observations are
// compared with testdata/observed-<side>.txt; -update rewrites it. LES_BASE
// names a les binary used to log how the same inputs behave as one program.
var update = flag.Bool("update", false, "rewrite the recorded observations")

type rec struct {
	log  strings.Builder
	dirs []string
	t    *testing.T
}

func (r *rec) clean(s string) string {
	for _, d := range r.dirs {
		s = strings.ReplaceAll(s, d, "<dir>")
	}
	return s
}

func (r *rec) note(format string, args ...any) {
	fmt.Fprintln(&r.log, r.clean(fmt.Sprintf(format, args...)))
}

func (r *rec) result(label string, res Result) {
	line := fmt.Sprintf("%s => %s", label, res.Stage)
	if res.Output != "" {
		line += fmt.Sprintf(" out=%q", res.Output)
	}
	if res.Err != nil {
		line += " err=" + fmt.Sprintf("%q", res.Err.Error())
	}
	if len(res.Warnings) > 0 {
		line += fmt.Sprintf(" warnings=%d", len(res.Warnings))
	}
	r.note("%s", line)
}

func (r *rec) do(s *S, src string) Result {
	res := s.Eval(src)
	r.result(fmt.Sprintf("  %q", src), res)
	return res
}

func (r *rec) all(s *S, srcs ...string) {
	for _, src := range srcs {
		r.do(s, src)
	}
}

func (r *rec) peek(s *S, name string) { r.note("  peek %s: %s", name, s.Peek(name)) }

func (r *rec) dir() string {
	d := r.t.TempDir()
	r.dirs = append(r.dirs, d)
	return d
}

func (r *rec) write(dir, name, src string) {
	r.note("  (write %s.les: %q)", name, src)
	if err := os.WriteFile(filepath.Join(dir, name+".les"), []byte(src), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// batch logs what the command line does with the inputs as one program.
func (r *rec) batch(dir string, args ...string) {
	bin := os.Getenv("LES_BASE")
	if bin == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	r.t.Logf("batch %q: %q %v", args, r.clean(string(out)), err)
}

func (r *rec) program(inputs ...string) { r.batch(r.t.TempDir(), "-e", strings.Join(inputs, "")) }

// split cuts a source before each top-level statement.
func split(t *testing.T, src string) []string {
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	lines := strings.SplitAfter(src, "\n")
	var res []string
	for i, stmt := range prog.Body {
		from, to := stmt.Pos().Line-1, len(lines)
		if i == 0 {
			from = 0
		}
		if i+1 < len(prog.Body) {
			to = prog.Body[i+1].Pos().Line - 1
		}
		res = append(res, strings.Join(lines[from:to], ""))
	}
	return res
}

type countingReader struct {
	r     io.Reader
	bytes int
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.bytes += n
	return n, err
}

var scenarios = []struct {
	name string
	run  func(*rec)
}{
	{"E1 definitions", func(r *rec) {
		s := NewS(Config{})
		in := []string{
			"x = 10\ndef add(a: Int) -> Int:\n    a + x\n",
			"print add(1), \"\\n\"\n",
			"struct P:\n    a: Int = 4\n    def Get(): @a\nstruct G[T]:\n    v: T\nstruct E:\n    P\n    b: Int\ninterface Getter:\n    Get(): Int\ndef id[T](v: T) -> T: v\n",
			"def use(g: Getter): g.Get()\nprint use(P(3)), \" \", G(1).v, \" \", G[String](\"s\").v, \" \", E(b: 5).Get(), \" \", id(7), \"\\n\"\n",
			"def even(n: Int): n == 0 ? true : odd(n - 1)\n",
			"def odd(n: Int): n == 0 ? false : even(n - 1)\n",
			"print even(4), \"\\n\"\n",
		}
		r.all(s, in...)
		r.program(in...)
	}},
	{"E2a late binding", func(r *rec) {
		s := NewS(Config{})
		in := []string{"j = 0\ndef g(): j\nh = j + 100\nk = (j, g())\n", "j = 5\n", "print g(), \" \", h, \" \", k, \"\\n\"\n"}
		r.all(s, in...)
		r.program(in...)
	}},
	{"E2b redefinition", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "x = 1\n", "x = 2\n", "x = \"s\"\n", "def f(): 1\n", "def f(): 2\n", "print x, \" \", f(), \"\\n\"\n",
			"def f(a: Int): a\n", "def f(): \"s\"\n", "print f(), \"\\n\"\n")
		r.program("x = 1\nx = 2\ndef f(): 1\ndef f(): 2\nprint x, \" \", f(), \"\\n\"\n")
		r.program("def f(): 1\ndef f(a: Int): a\nprint \"unreached\"\n")
	}},
	{"E2c struct redefinition", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "struct S:\n    a: Int\n", "s = S(1)\ndef show(v: S): v.a\n", "struct S:\n    b: String\n", "t = S(\"z\")\n", "print show(s), \"\\n\"\n")
		r.program("struct S:\n    a: Int\nstruct S:\n    b: String\n")
	}},
	{"E3 type identity", func(r *rec) {
		src, err := os.ReadFile("testdata/e3/main.les")
		if err != nil {
			r.t.Fatal(err)
		}
		for _, c := range []struct {
			name   string
			inputs []string
		}{{"split", split(r.t, string(src))}, {"one input", []string{string(src)}}} {
			s := NewS(Config{BaseDir: "testdata/e3"})
			var out strings.Builder
			for _, in := range c.inputs {
				res := s.Eval(in)
				if res.Stage != "ok" {
					r.result("  "+c.name, res)
				}
				out.WriteString(res.Output)
			}
			r.note("  %s out=%q", c.name, out.String())
		}
		r.batch("testdata/e3", "main.les")
	}},
	{"E5 syntax error", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "x = 1\ndef f(): x\n", "y = = 2\n", "x = 2\ny = (1]\n", "def g(:\n", "print x)\n", "y = (\n", "print x, f(), \"\\n\"\n", "print y\n")
	}},
	{"E6a partial declarations", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "a = 1\nb: Int = \"s\"\nc = 3\n", "print a, \"\\n\"\n", "a = \"str\"\n", "print a\n")
	}},
	{"E6b failed definitions", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "def f(a: Int) -> Int: \"s\"\n", "def f(a: String) -> String: a\n", "print f(\"ok\"), \"\\n\"\n",
			"struct S:\n    a: Int\n    def M() -> Int: \"s\"\n", "struct S:\n    a: Int\n    def M() -> Int: @a\n", "print S(1).M(), \"\\n\"\n")
	}},
	{"E6c import then type error", func(r *rec) {
		dir := r.dir()
		r.write(dir, "late", "module late\nVal: Int = 1\n")
		s := NewS(Config{BaseDir: dir})
		r.all(s, "import late\nz: Int = \"s\"\n")
		r.write(dir, "late", "module late\nVal: String = \"new\"\n")
		r.all(s, "import late\nprint late::Val\n", "n: Int = late::Val\n", "print n + 1\n")
		r.batch(dir, "-e", "import late\nn: Int = late::Val\n")
	}},
	{"E7 runtime error", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "def boom() -> Int: 1 / 0\n", "x = 1\nx = boom(); y = 2\n", "print x, \"\\n\"\n", "print y, \"\\n\"\n",
			"y = \"s\"\n", "y = y + 1\n", "print y, \"\\n\"\n",
			"print \"one\\n\"; d = 4; print 1 / 0, \"\\n\"; e = 5\n", "print d, \"\\n\"\n", "print e, \"\\n\"\n")
	}},
	{"E8 writers", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "import bufio\nimport io\n", "w = bufio::Writer(io::Stdout)\nw.WriteString(\"A;\")!\n",
			"w.WriteString(\"B;\")!\nprint \"d2;\"\nprint 1 / 0\n", "w.WriteString(\"lost;\")!\nprint 1 / 0\n",
			"w.WriteString(\"E;\")!\n", "w.WriteString(\"F;\")!\nexit 0\n", "w.WriteString(\"G;\")!\n")
	}},
	{"E8 exit return break", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "print \"a\\n\"\nreturn 3\ndef late(a: Int) -> Int: a\n", "print late(1), \"\\n\"\n", "break 1\n",
			"for:\n    break\n\n", "exit 2\n", "print \"after\\n\"\n")
		r.program("print \"a\\n\"\nreturn 3\ndef late(a: Int) -> Int: a\n")
	}},
	{"E9 display", func(r *rec) {
		s := NewS(Config{})
		res := r.do(s, "x = (1, 1 / 0)\n")
		r.note("  value: %s", s.Show(res))
		r.peek(s, "x")
		res = r.do(s, "x[0]\n")
		r.note("  value: %s", s.Show(res))
		r.peek(s, "x")
		res = r.do(s, "x[1]\n")
		r.note("  value: %s", s.Show(res))
		r.peek(s, "x")
		r.all(s, "def eff():\n    print \"EFF;\"\n    7\n", "v = eff()\n")
		r.peek(s, "v")
		r.all(s, "v\n", "def zero(): print \"CALLED;\"\n", "zero\n")
		r.all(s, "struct Sh:\n    v: Int\n    def Inspect():\n        print \"INSPECT;\"\n        \"custom\"\n", "o = Sh(1 + 1)\n")
		res = r.do(s, "o\n")
		r.note("  value: %s", s.Show(res))
		r.peek(s, "o")
		r.all(s, "def nat(n: Int) -> (Int, ...): (n, ...nat(n + 1))\nnat(0)[1]!\n")
	}},
	{"E10 force", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "def eff():\n    print \"EFF;\"\n    7\n", "v = eff()\n", "w = (v, v)\n", "print v!, \"\\n\"\n",
			"print w, \" \", force v, \"\\n\"\n", "c = eff()\n", "c!\n", "force c\n")
	}},
	{"E11 input", func(r *rec) {
		in := &countingReader{r: strings.NewReader("alpha\nbeta\n")}
		s := NewS(Config{Input: in})
		r.all(s, "line = gets()\n")
		r.peek(s, "line")
		r.all(s, "pair = (line, gets())\n")
		r.note("  bytes consumed: %d", in.bytes)
		r.all(s, "line\n")
		r.note("  bytes consumed: %d", in.bytes)
		r.all(s, "print line, \"|\", line, \"\\n\"\n", "print pair[1]\n", "p = print \"P!\"\n", "p\n", "p\n")
		for _, c := range []struct {
			name string
			wrap func(io.Reader) io.Reader
		}{{"plain reader", func(x io.Reader) io.Reader { return x }}, {"bufio", func(x io.Reader) io.Reader { return bufio.NewReader(x) }}} {
			in := c.wrap(strings.NewReader("alpha\nbeta\n"))
			s := NewS(Config{Input: in})
			r.all(s, "line = gets()\nprint line\n")
			rest, _ := io.ReadAll(in)
			r.note("  %s: left for the host %q", c.name, rest)
		}
	}},
	{"E12 failed thunk", func(r *rec) {
		s := NewS(Config{})
		r.all(s, "x = 1 / 0\n", "print x, \"\\n\"\n", "print x, \"\\n\"\n")
		r.peek(s, "x")
		r.all(s, "def bad() -> Int:\n    print \"EFF;\"\n    1 / 0\n", "y = bad()\n", "print y\n", "print y\n")
	}},
	{"E13 positions", func(r *rec) {
		dir := r.dir()
		r.write(dir, "lib", "module lib\n\ndef Div(a: Int) -> Int:\n    a / 0\n")
		s := NewS(Config{BaseDir: dir})
		r.all(s, "import lib\ndef f(a: Int) -> Int:\n    a / 0\n", "t = (1, 2 / 0)\n", "struct S:\n    v: Int\n    def M() -> Int:\n        @v / 0\n",
			"pad = 1\nlazy = 10 / 0\n", "print f(1)\n", "print t[1]\n", "print S(1).M()\n", "print lazy\n", "print lib::Div(1)\n", "f(\"s\")\n")
	}},
	{"E14 reimport and alias", func(r *rec) {
		dir := r.dir()
		r.write(dir, "mod", "module mod\nprint \"load-mod;\"\nVal: Int = 1\nstruct T:\n    a: Int\n")
		r.write(dir, "renamed", "module other\nprint \"load-other;\"\nVal: Int = 7\n")
		s := NewS(Config{BaseDir: dir})
		r.all(s, "import mod\n", "import mod\n", "import mod as m2\n", "v = mod::T(1)\ndef g(t: m2::T): t.a\n", "print g(v), m2::Val, \"\\n\"\n",
			"import renamed\n", "import renamed as r2\nprint r2::Val\n")
	}},
	{"E14 retry after failure", func(r *rec) {
		dir := r.dir()
		s := NewS(Config{BaseDir: dir})
		r.all(s, "import missing\n")
		r.write(dir, "missing", "module missing\nVal: Int = 5\n")
		r.all(s, "import missing\nprint missing::Val\n")
		r.write(dir, "tbad", "module tbad\nx: Int = \"s\"\n")
		r.all(s, "import tbad\n")
		r.write(dir, "tbad", "module tbad\nVal: Int = 3\n")
		r.all(s, "import tbad\nprint tbad::Val\n")
		r.write(dir, "bad", "module bad\nprint \"load-bad;\"\nx = (1 / 0)!\nVal: Int = 1\n")
		r.all(s, "import bad\n", "import bad\n")
		r.write(dir, "bad", "module bad\nprint \"load-fixed;\"\nVal: String = \"two\"\n")
		r.all(s, "import bad\nprint bad::Val\n", "s: String = bad::Val\n")
	}},
	{"E14 rewritten file", func(r *rec) {
		dir := r.dir()
		r.write(dir, "re", "module re\nVal: Int = 1\n")
		s := NewS(Config{BaseDir: dir})
		r.all(s, "import re\n")
		r.write(dir, "re", "module re\nVal: String = \"two\"\nExtra: Int = 2\n")
		r.all(s, "import re\nimport re as re2\nprint re::Val, re2::Val\n", "print re::Extra\n")
	}},
	{"E14 import after the failing statement", func(r *rec) {
		dir := r.dir()
		r.write(dir, "later", "module later\nVal: Int = 1\n")
		s := NewS(Config{BaseDir: dir})
		r.all(s, "z = 1 / 0\nprint z\nimport later\n")
		r.write(dir, "later", "module later\nVal: String = \"three\"\n")
		r.all(s, "import later\ns: String = later::Val\nprint s\n")
	}},
}

func TestScenarios(t *testing.T) {
	var all strings.Builder
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			r := &rec{t: t}
			sc.run(r)
			fmt.Fprintf(&all, "== %s\n%s", sc.name, r.log.String())
		})
	}
	for _, mode := range signalModes {
		if mode.recommendedOnly && side != "recommended" {
			continue
		}
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "SCEN_SIGNAL="+mode.name)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		timer := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
		out, err := cmd.CombinedOutput()
		timer()
		cancel()
		status := "ok"
		if err != nil {
			status = err.Error()
		}
		fmt.Fprintf(&all, "== E17 %s\n%sprocess: %s\n", mode.name, out, status)
	}
	file := "testdata/observed-" + side + ".txt"
	if *update {
		if err := os.WriteFile(file, []byte(all.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != all.String() {
		got := filepath.Join(os.TempDir(), "observed-"+side+".txt")
		_ = os.WriteFile(got, []byte(all.String()), 0o644)
		t.Errorf("observations differ from %s; see %s", file, got)
	}
}

const spin = "for true:\n    1\n"

var signalModes = []struct {
	name            string
	recommendedOnly bool
}{
	{"signal-loop", false}, {"signal-catch-earlier", false}, {"signal-idle", false}, {"signal-blocked-read", false},
	{"method-loop", true}, {"method-idle", true}, {"method-blocked-read", true},
}

func TestMain(m *testing.M) {
	if mode := os.Getenv("SCEN_SIGNAL"); mode != "" {
		runSignal(mode)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runSignal runs in a child process, which the parent kills at a deadline.
func runSignal(mode string) {
	s := NewS(Config{})
	say := func(label string, res Result) {
		fmt.Printf("%s: %s %q %v\n", label, res.Stage, res.Output, res.Err)
	}
	after := func(f func()) {
		go func() {
			time.Sleep(200 * time.Millisecond)
			f()
		}()
	}
	sigint := func() { _ = syscall.Kill(os.Getpid(), syscall.SIGINT) }
	blocked := func(stop func(), label string) {
		pr, _ := io.Pipe() // never written
		s = NewS(Config{Input: pr})
		after(stop)
		done := make(chan Result, 1)
		go func() { done <- s.Eval("print gets()\n") }()
		select {
		case res := <-done:
			say("read", res)
		case <-time.After(2 * time.Second):
			fmt.Println("read: still blocked after one " + label)
			stop()
			time.Sleep(2 * time.Second)
			fmt.Println("survived a second " + label)
		}
	}
	switch mode {
	case "signal-loop":
		s.Eval("x = 41\n")
		after(sigint)
		say("loop", s.Eval(spin))
		say("next", s.Eval("print x + 1\n"))
	case "signal-catch-earlier":
		s.Eval("import signal\n")
		say("catch", s.Eval("signal::Catch(signal::Interrupt)\n"))
		after(sigint)
		say("loop", s.Eval(spin))
	case "signal-idle":
		s.Eval("1\n")
		sigint()
		time.Sleep(2 * time.Second)
		fmt.Println("survived")
	case "signal-blocked-read":
		blocked(sigint, "SIGINT")
	case "method-loop":
		s.Eval("x = 41\n")
		after(func() { s.Interrupt() })
		say("loop", s.Eval(spin))
		say("next", s.Eval("print x + 1\n"))
	case "method-idle":
		s.Eval("1\n")
		s.Interrupt()
		say("next", s.Eval("print \"ran\"\n"))
	case "method-blocked-read":
		blocked(func() { s.Interrupt() }, "Interrupt")
	}
}
