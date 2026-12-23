package replapi

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"les/pkg/eval"
)

// E1: definitions stay usable from later inputs.
func TestE1Definitions(t *testing.T) {
	p := NewPersistent(Options{})
	ok(t, p, "x = 10\ndef add(a: Int) -> Int:\n    a + x\n", "")
	ok(t, p, `print add(1), "\n"`+"\n", "11\n")
	ok(t, p, `struct P:
    a: Int = 4
    def Get(): @a
struct G[T]:
    v: T
struct E:
    P
    b: Int
interface Getter:
    Get(): Int
def id[T](v: T) -> T: v
`, "")
	ok(t, p, `def use(g: Getter): g.Get()
print use(P(3)), " ", G(1).v, " ", G[String]("s").v, " ", E(b: 5).Get(), " ", id(7), "\n"
`, "3 1 s 4 7\n")

	// Mutual recursion whose second half arrives later: accepted, with an
	// "Unknown type of return value" warning on each half.
	r := ok(t, p, "def even(n: Int): n == 0 ? true : odd(n - 1)\n", "")
	equal(t, "warnings for even", len(r.Warnings), 1)
	ok(t, p, "def odd(n: Int): n == 0 ? false : even(n - 1)\n", "")
	ok(t, p, `print even(4), "\n"`+"\n", "true\n")

	// Control C: the CLI's checked path cannot be continued.
	for _, c := range []struct {
		name             string
		shareInf, shareE bool
		stage, errSub    string
		out              string
	}{
		{"gap_share_both", true, true, StageRuntime, "successful inference snapshot", ""},
		{"gap_share_inferencer", true, false, StageRuntime, "successful inference snapshot", ""},
		{"gap_share_evaluator", false, true, StageRuntime, "fresh evaluator", ""},
		// Accepted by the checker, then x is missing at run time.
		{"gap_share_nothing", false, false, StageRuntime, "undefined identifier: x", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := NewChecked(Options{}, c.shareInf, c.shareE)
			ok(t, s, "x = 1\n", "")
			step(t, s, `print x, "\n"`+"\n", c.stage, c.out, c.errSub)
		})
	}
}

// E2: rebinding and closures, compared with one batch program.
func TestE2Rebinding(t *testing.T) {
	t.Run("late_binding_matches_batch", func(t *testing.T) {
		inputs := []string{
			"j = 0\ndef g(): j\nh = j + 100\nk = (j, g())\n",
			"j = 5\n",
			`print g(), " ", h, " ", k, "\n"` + "\n",
		}
		p := NewPersistent(Options{})
		ok(t, p, inputs[0], "")
		ok(t, p, inputs[1], "")
		r := ok(t, p, inputs[2], "5 100 (0, 5)\n")
		equal(t, "batch", batch(t, strings.Join(inputs, "")).stdout, r.Output)
	})
	t.Run("def_redefinition", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "x = 1\n", "")
		ok(t, p, "x = 2\n", "")
		step(t, p, `x = "s"`+"\n", StageType, "", "cannot assign value of type String to variable 'x' of type Int")
		ok(t, p, "def f(): 1\n", "")
		ok(t, p, "def f(): 2\n", "")
		ok(t, p, `print x, " ", f(), "\n"`+"\n", "2 2\n")
		// gap: a def cannot change its signature for the rest of the session.
		step(t, p, "def f(a: Int): a\n", StageType, "", "cannot assign value of type (Int) -> Unknown to variable 'f' of type () -> Int")
		// The return type is not part of what is refused here.
		ok(t, p, `def f(): "s"`+"\n", "")
		ok(t, p, `print f(), "\n"`+"\n", "s\n")
		b := batch(t, "x = 1\nx = 2\ndef f(): 1\ndef f(): 2\n"+`print x, " ", f(), "\n"`+"\n")
		equal(t, "batch", b.stdout, "2 2\n")
		b = batch(t, "def f(): 1\ndef f(a: Int): a\n"+`print "unreached"`+"\n")
		equal(t, "batch kind", b.kind, StageType)
	})
	t.Run("gap_struct_redefinition", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "struct S:\n    a: Int\n", "")
		ok(t, p, "s = S(1)\ndef show(v: S): v.a\n", "")
		step(t, p, "struct S:\n    b: String\n", StageType, "", "cannot assign value of type S to variable 'S' of type S")
		step(t, p, `t = S("z")`+"\n", StageType, "", "expected Int, got String")
		ok(t, p, `print show(s), "\n"`+"\n", "1\n")
		b := batch(t, "struct S:\n    a: Int\nstruct S:\n    b: String\n")
		equal(t, "batch kind", b.kind, StageType)
	})
	t.Run("replay_reorders_effects", func(t *testing.T) {
		// R re-runs everything: output accumulates and past prints see the
		// later definition of f.
		r := NewReplay(Options{})
		ok(t, r, "x = 1\ndef f(): 1\n", "")
		ok(t, r, `print x, f(), "\n"`+"\n", "11\n")
		ok(t, r, "x = 2\ndef f(): 2\n", "11\n")
		ok(t, r, `print x, f(), "\n"`+"\n", "11\n22\n")
	})
}

// E3: calling earlier functions, and type identity. P differs from the batch
// CLI because EvalProgram installs no type evidence.
func TestE3Identity(t *testing.T) {
	src, err := os.ReadFile("testdata/e3/main.les")
	if err != nil {
		t.Fatal(err)
	}
	b := cli(t, "testdata/e3/main.les")
	equal(t, "batch kind", b.kind, StageOK)
	chunks := Split(string(src))
	run := func(name string, o Options, inputs []string) string {
		o.BaseDir = "testdata/e3"
		p := NewPersistent(o)
		var out strings.Builder
		for _, c := range inputs {
			r := p.Eval(c)
			if r.Stage != StageOK {
				t.Fatalf("%s: %q: %s %v", name, c, r.Stage, r.Err)
			}
			out.WriteString(r.Output)
		}
		t.Logf("%s: %q", name, out.String())
		return out.String()
	}
	split := run("split", Options{}, chunks)
	one := run("one input", Options{}, []string{string(src)})
	anon := run("split, no filename", Options{Filename: func(int) string { return "" }}, chunks)
	equal(t, "splitting does not matter", one, split)
	equal(t, "filename does not matter here", anon, split)

	want := strings.Split(b.stdout, "\n")
	got := strings.Split(split, "\n")
	equal(t, "line count", len(got), len(want))
	diff := map[string][2]string{}
	labels := []string{"load", "main-vs-imported is", "Box[...] is", "Box[Int]", "Type()", "local struct is", "match T", "is T", "isT", "Bx union", "dict", "generic Bx", ""}
	for i := range min(len(got), len(want), len(labels)) {
		if got[i] != want[i] {
			diff[labels[i]] = [2]string{want[i], got[i]}
		}
	}
	t.Logf("batch vs P: %q", diff)
	// gap: {batch, P}
	equal(t, "differences", diff, map[string][2]string{
		"main-vs-imported is": {"true false false true", "true true false true"},
		"Box[...] is":         {"true false true", "false true false"},
		"local struct is":     {"false", "true"},
	})

	// R uses the checked path and agrees with the CLI.
	r := NewReplay(Options{BaseDir: "testdata/e3"})
	res := r.Eval(string(src))
	equal(t, "replay", res.Output, b.stdout)
}

// E3: a match arm naming the local struct also takes the imported struct of the
// same name.
func TestE3MatchBranch(t *testing.T) {
	src, err := os.ReadFile("testdata/e3/match.les")
	if err != nil {
		t.Fatal(err)
	}
	b := cli(t, "testdata/e3/match.les")
	equal(t, "batch kind", b.kind, StageOK)
	equal(t, "batch", b.stdout, "mod main\n")
	p := NewPersistent(Options{BaseDir: "testdata/e3"})
	var out strings.Builder
	for _, c := range Split(string(src)) {
		r := p.Eval(c)
		if r.Stage != StageOK {
			t.Fatalf("%q: %s %v", c, r.Stage, r.Err)
		}
		out.WriteString(r.Output)
	}
	// gap: the other arm is taken.
	equal(t, "P", out.String(), "main main\n")
}

// E5: a syntax error leaves the session unchanged.
func TestE5SyntaxError(t *testing.T) {
	p := NewPersistent(Options{})
	ok(t, p, "x = 1\ndef f(): x\n", "")
	before := p.Inf.Scope().Clone()
	exprs, warnings := len(p.Inf.ExprTypes), len(p.Inf.Warnings())
	for _, src := range []string{"y = = 2\n", "x = 2\ny = (1]\n", "def g(:\n", "print x)\n"} {
		r := p.Eval(src)
		t.Logf("%q -> %s %v", src, r.Stage, r.Err)
		equal(t, src, r.Stage, StageSyntax)
	}
	equal(t, "ExprTypes", len(p.Inf.ExprTypes), exprs)
	equal(t, "warnings", len(p.Inf.Warnings()), warnings)
	_, hasY := p.Inf.Scope().Lookup("y")
	_, hadY := before.Lookup("y")
	equal(t, "y declared", []bool{hadY, hasY}, []bool{false, false})
	ok(t, p, `print x, f(), "\n"`+"\n", "11\n")

	// With a judge, a syntax error may be reported as incomplete input.
	j := NewPersistent(Options{Judge: func(src string) bool { return J2(src) == Incomplete }})
	equal(t, "open bracket", j.Eval("y = (\n").Stage, StageIncomplete)
	equal(t, "bad input", j.Eval("y = = 2\n").Stage, StageSyntax)
}

// E6: a type error leaves earlier declarations of the input in the type
// environment although nothing was evaluated.
func TestE6TypeError(t *testing.T) {
	t.Run("gap_partial_declarations", func(t *testing.T) {
		p := NewPersistent(Options{})
		step(t, p, "a = 1\nb: Int = \"s\"\nc = 3\n", StageType, "", "type mismatch for variable 'b'")
		_, hasA := p.Inf.Scope().Lookup("a")
		_, hasC := p.Inf.Scope().Lookup("c")
		equal(t, "declared a, c", []bool{hasA, hasC}, []bool{true, false})
		step(t, p, `print a, "\n"`+"\n", StageRuntime, "", "undefined identifier: a")
		step(t, p, `a = "str"`+"\n", StageType, "", "cannot assign value of type String to variable 'a' of type Int")
	})
	t.Run("gap_failed_definition_sticks", func(t *testing.T) {
		p := NewPersistent(Options{})
		step(t, p, `def f(a: Int) -> Int: "s"`+"\n", StageType, "", "return type mismatch")
		step(t, p, "def f(a: String) -> String: a\n", StageType, "", "to variable 'f' of type (Int) -> Int")
		ok(t, p, "def f(a: Int) -> Int: a\n", "")
		step(t, p, "struct S:\n    a: Int\n    def M() -> Int: \"s\"\n", StageType, "", "return type mismatch in method")
		// The corrected struct can never be defined under this name.
		step(t, p, "struct S:\n    a: Int\n    def M() -> Int: @a\n", StageType, "", "cannot assign value of type S to variable 'S'")
		step(t, p, `print S(1).M(), "\n"`+"\n", StageRuntime, "", "undefined identifier: S")
	})
	t.Run("failed_interface_can_be_redefined", func(t *testing.T) {
		p := NewPersistent(Options{})
		for _, params := range []string{"", "[T]"} {
			name := "I" + strconv.Itoa(len(params))
			step(t, p, "interface "+name+params+":\n    M(x: Int): Zzz[Int, Int]\n", StageType, "", "Zzz")
			ok(t, p, "interface "+name+params+":\n    M(x: Int): Int\n", "")
		}
	})
	t.Run("scope_restored", func(t *testing.T) {
		for name, src := range map[string]string{
			"func":          "def f():\n    z: Int = \"s\"\n",
			"generic func":  "def f[T](x: T):\n    z: Int = \"s\"\n",
			"method":        "struct S:\n    a: Int\n    def M():\n        z: Int = \"s\"\n",
			"generic type":  "struct S[T]:\n    a: T\n    def M(x: Zzz[Int, Int]): x\n",
			"interface":     "interface I[T]:\n    M(x: T): Zzz[Int, Int]\n",
			"if":            "if true:\n    z: Int = \"s\"\n",
			"for":           "for true:\n    z: Int = \"s\"\n",
			"match":         "match 1:\n    case Int:\n        z: Int = \"s\"\n",
			"lambda":        "l = |p|:\n    z: Int = \"s\"\n",
			"do block":      "def run(f): f(1)\nrun() do |n|:\n    z: Int = \"s\"\n",
			"else handler":  "def g() -> Int | Error: 1\nx = g() else |e|:\n    z: Int = \"s\"\n    0\n",
			"nested in def": "def f[T](x: T):\n    def g[U](y: U) -> Int: \"s\"\n    1\n",
		} {
			p := NewPersistent(Options{})
			ok(t, p, "v = 1\n", "")
			scope := p.Inf.Scope()
			r := p.Eval(src)
			t.Logf("%s: %v", name, r.Err)
			equal(t, name+" stage", r.Stage, StageType)
			equal(t, name+" same scope", p.Inf.Scope() == scope, true)
			_, leaked := p.Inf.Scope().Lookup("z")
			equal(t, name+" z visible", leaked, false)
			// Would be accepted as a new shadowing variable in an inner scope.
			step(t, p, `v = "s"`+"\n", StageType, "", "to variable 'v' of type Int")
		}
	})
	t.Run("external_rollback_is_partial", func(t *testing.T) {
		// Possible from outside, but not the default of P.
		dir := t.TempDir()
		writeFile(t, dir, "m.les", "module m\nVal: Int = 1\n")
		p := NewPersistent(Options{BaseDir: dir})
		saved := p.Inf.Scope().Clone()
		exprs, stmts, warnings := len(p.Inf.ExprTypes), len(p.Inf.StmtTypes), len(p.Inf.Warnings())
		step(t, p, "import m\ndef f(x): x\na = m::Val + 1\nb: Int = \"s\"\n", StageType, "", "type mismatch for variable 'b'")
		*p.Inf.Scope() = *saved
		_, hasA := p.Inf.Scope().Lookup("a")
		_, hasF := p.Inf.Scope().Lookup("f")
		equal(t, "bindings rolled back", []bool{hasA, hasF}, []bool{false, false})
		grew := []bool{len(p.Inf.ExprTypes) > exprs, len(p.Inf.StmtTypes) > stmts, len(p.Inf.Warnings()) > warnings}
		t.Logf("left behind: ExprTypes +%d StmtTypes +%d warnings +%d",
			len(p.Inf.ExprTypes)-exprs, len(p.Inf.StmtTypes)-stmts, len(p.Inf.Warnings())-warnings)
		equal(t, "maps and warnings stay", grew, []bool{true, true, true})
		// The loaded module type stays cached in the loader.
		writeFile(t, dir, "m.les", "module m\nVal: String = \"new\"\n")
		ok(t, p, "a = \"now a string\"\nimport m\n", "")
		step(t, p, "s: String = m::Val\n", StageType, "", "expected String, got Int")
	})
}

// E7: after a runtime error, what ran stays; the rest exists only as types.
func TestE7RuntimeError(t *testing.T) {
	p := NewPersistent(Options{})
	ok(t, p, "def boom() -> Int: 1 / 0\n", "")
	step(t, p, "x = 1\nx = boom(); y = 2\n", StageRuntime, "", "division by zero")
	ok(t, p, `print x, "\n"`+"\n", "1\n")
	step(t, p, `print y, "\n"`+"\n", StageRuntime, "", "undefined identifier: y")
	step(t, p, `y = "s"`+"\n", StageType, "", "to variable 'y' of type Int")
	// gap: the checker takes this as a rebinding, the evaluator as a first
	// binding, so it becomes a lazy self reference.
	ok(t, p, "y = y + 1\n", "")
	step(t, p, `print y, "\n"`+"\n", StageRuntime, "", "blackhole")

	step(t, p, `print "one\n"; d = 4; print 1 / 0, "\n"; e = 5`+"\n", StageRuntime, "one\n", "division by zero")
	ok(t, p, `print d, "\n"`+"\n", "4\n")
	step(t, p, `print e, "\n"`+"\n", StageRuntime, "", "undefined identifier: e")
}

// E8: effects before a failure, buffered writers, exit, return and break.
func TestE8PartialEffects(t *testing.T) {
	t.Run("stdout_writers", func(t *testing.T) {
		p := NewPersistent(Options{})
		ok(t, p, "import bufio\nimport io\n", "")
		// Each input ends with a flush, so this appears immediately.
		ok(t, p, "w = bufio::Writer(io::Stdout)\nw.WriteString(\"A;\")!\n", "A;")
		step(t, p, "w.WriteString(\"B;\")!\nprint \"d2;\"\nprint 1 / 0\n", StageRuntime, "B;d2;", "division by zero")
		// Unflushed data is dropped on failure, and the writer stays usable.
		step(t, p, "w.WriteString(\"lost;\")!\nprint 1 / 0\n", StageRuntime, "", "division by zero")
		ok(t, p, "w.WriteString(\"E;\")!\n", "E;")
		step(t, p, "w.WriteString(\"F;\")!\nexit 0\n", StageExit, "F;", "exit with code 0")
		ok(t, p, "w.WriteString(\"G;\")!\n", "G;")
	})
	t.Run("file_writer", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		content := func() string {
			b, err := os.ReadFile("o.txt")
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		p := NewPersistent(Options{})
		ok(t, p, "import fs\nimport bufio\n", "")
		ok(t, p, "f = fs::Create(\"o.txt\") else exit 1\nw = bufio::Writer(f)\n", "")
		ok(t, p, "w.WriteString(\"one;\")!\n", "")
		equal(t, "flushed at end of input", content(), "one;")
		step(t, p, "w.WriteString(\"two;\")!\nprint 1 / 0\n", StageRuntime, "", "division by zero")
		equal(t, "dropped on failure", content(), "one;")
		ok(t, p, "w.WriteString(\"three;\")!\n", "")
		equal(t, "usable again", content(), "one;three;")
		step(t, p, "fs::WriteFile(\"o.txt\", \"kept\")!; print 1 / 0\n", StageRuntime, "", "division by zero")
		equal(t, "direct write stays", content(), "kept")
	})
	t.Run("exit_return_break", func(t *testing.T) {
		p := NewPersistent(Options{})
		step(t, p, "print \"a\\n\"\nreturn 3\ndef late(a: Int) -> Int: a\n", StageExit, "a\n", "exit with code 3")
		// gap: late is known to the checker only.
		step(t, p, `print late(1), "\n"`+"\n", StageRuntime, "", "undefined identifier: late")
		step(t, p, "break 1\n", StageSyntax, "", "break outside of closure or loop")
		ok(t, p, "for:\n    break\n", "")
		step(t, p, "exit 2\n", StageExit, "", "exit with code 2")
		// exit() only ends the input; the session object survives.
		ok(t, p, `print "after\n"`+"\n", "after\n")
		r := p.Eval("exit 0\n")
		var exit *eval.ExitError
		equal(t, "exit type", errors.As(r.Err, &exit), true)
	})
}
