package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func writeModules(t testing.TB, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func parseMain(t testing.TB, src string) *ast.Program {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatal(p.Errors())
	}
	return prog
}

// runIn runs src against the modules in dir. With check it type checks first
// and runs the checked program, as the command does.
func runIn(t testing.TB, dir, src string, check bool) (string, error) {
	t.Helper()
	prog := parseMain(t, src)
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	ev.SetFileModuleLoader(NewFileModuleLoader(dir))
	if !check {
		_, err := ev.EvalProgram(prog)
		return out.String(), err
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.SetModuleLoader(types.NewFileModuleLoader(dir).Load)
	if err := inf.InferProgram(prog); err != nil {
		return "", err
	}
	_, err := ev.EvalCheckedProgram(prog, inf)
	return out.String(), err
}

func checkedAndUnchecked(t *testing.T, f func(t *testing.T, check bool)) {
	t.Run("checked", func(t *testing.T) { f(t, true) })
	t.Run("unchecked", func(t *testing.T) { f(t, false) })
}

// identityModules print a mark when their body runs. x.V is a String and
// a/x.V an Int.
func identityModules() map[string]string {
	const num = "print \"[a]\"\ndef V() -> Int: 1\n"
	return map[string]string{
		"x.les":        "print \"[x]\"\ndef V() -> String: \"s\"\n",
		"a/x.les":      num,
		"b/x.les":      "print \"[b]\"\ndef V() -> Float: 2.5\n",
		"a/json.les":   num,
		"p.les":        "module x\ndef V() -> Int: 3\n", // declares the name of another path
		"q.les":        "module y\ndef V() -> String: \"q\"\n",
		"other.les":    "def V() -> Int: 2\n",
		"d/module.les": "module d\nprint \"[d]\"\ndef V() -> Int: 4\n",
		"t.les":        "struct T:\n    P: Int\ndef Mk() -> T: T(P: 1)\n",
		"a/t.les":      "struct T:\n    P: String\ndef Mk() -> T: T(P: \"q\")\n",
		"use.les":      "import \"a/../x\" as q\ndef G() -> String: q::V()\n",
	}
}

type identityCase struct{ name, src, want string }

func runIdentityCases(t *testing.T, files map[string]string, cases []identityCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkedAndUnchecked(t, func(t *testing.T, check bool) {
				got, err := runIn(t, writeModules(t, files), tc.src, check)
				if err != nil || got != tc.want {
					t.Fatalf("got %q, %v; want %q", got, err, tc.want)
				}
			})
		})
	}
}

// Each program means the same at the top level, in a function and in a module.
func TestImportOrderAndNames(t *testing.T) {
	cases := []identityCase{
		{"two aliases", "import \"a/x\" as m\nimport \"x\" as k\nprint m::V(), \" \", k::V()\n", "[a][x]1 s"},
		{"two aliases reversed", "import \"x\" as k\nimport \"a/x\" as m\nprint m::V(), \" \", k::V()\n", "[x][a]1 s"},
		{"alias then plain", "import \"a/x\" as m\nimport x\nprint m::V(), x::V()\n", "[a][x]1s"},
		{"plain then alias", "import x\nimport \"a/x\" as m\nprint m::V(), x::V()\n", "[x][a]1s"},
		{"path then plain", "import \"a/x\"\nimport x\nn: String = x::V()\nprint n\n", "[a][x]s"},
		{"plain then path", "import x\nimport \"a/x\"\nn: String = x::V()\nprint n\n", "[x][a]s"},
		{"used lazily before an alias", "import x\nn: String = x::V()\nimport \"a/x\" as m\nprint n\n", "[x][a]s"},
		{"used lazily before a path", "import x\nn: String = x::V()\nimport \"a/x\"\nprint n\n", "[x][a]s"},
		{"own name of a path alone", "import \"a/x\"\nprint x::V()\n", "[a]1"},
		{"declared name after the path of that name", "import x\nimport p\nprint x::V()\n", "[x]s"},
		{"declared name before the path of that name", "import p\nimport x\nprint x::V()\n", "[x]s"},
		{"alias equal to another path", "import other as x\nimport x as q\nn: String = q::V()\nprint n\n", "[x]s"},
		{"name of an alias imported again", "import other as x\nimport x\nprint x::V()\n", "[x]s"},
		{"built-in after a path", "import \"a/json\"\nimport json\nprint json::Stringify([1])!\n", "[a][1]"},
		{"built-in before a path", "import json\nimport \"a/json\"\nprint json::Stringify([1])!\n", "[a][1]"},
		{"built-in beside an alias", "import \"a/json\" as m\nprint m::V(), json::Stringify([1])!\n", "[a]1[1]"},
		{"built-in under an alias", "import json as j\nprint j::Stringify([1])!, json::Stringify([2])!\n", "[1][2]"},
	}
	files := identityModules()
	var all []identityCase
	for _, tc := range cases {
		indented := "    " + strings.ReplaceAll(strings.TrimSuffix(tc.src, "\n"), "\n", "\n    ") + "\n"
		all = append(all, tc,
			identityCase{tc.name + " in a function", "def f():\n" + indented + "f()\n", tc.want})
		module := "in_" + strings.NewReplacer(" ", "_", "-", "_").Replace(tc.name)
		files[module+".les"] = tc.src
		all = append(all, identityCase{tc.name + " in a module", "import " + module + "\n", tc.want})
	}
	runIdentityCases(t, files, all)
}

// An import does not change what an expression written before it means, even
// when that expression is evaluated after it.
func TestUseBeforeImport(t *testing.T) {
	runIdentityCases(t, identityModules(), []identityCase{
		{"then the written name", "import \"a/x\"\nn: Int = x::V()\nimport x\ns: String = x::V()\nprint n, s\n", "[a][x]1s"},
		{"in a function body", "import \"a/x\"\ndef f() -> Int: x::V()\nimport x\nn: Int = f()\nprint n, x::V()\n", "[a][x]1s"},
		{"import in the function", "import \"a/x\"\ndef f() -> Int:\n    n: Int = x::V()\n    import x\n    n\nm: Int = f()\nprint m\n", "[a][x]1"},
		{"outer written name", "import x\ndef f() -> String:\n    n: String = x::V()\n    import \"a/x\" as x\n    n\nprint f()\n", "[x][a]s"},
		{"then another own name", "import \"a/x\"\nn: Int = x::V()\nimport \"b/x\"\nprint n, x::V()\n", "[a][b]12.5"},
		{"in a loop", "i = 0\nfor i < 2:\n    import \"a/x\"\n    n: Int = x::V()\n    import \"b/x\"\n    m: Float = x::V()\n    print n, m\n    i = i + 1\n", "[a][b]12.512.5"},
		{"then a built-in name", "n = json::Stringify([1])!\nimport \"a/json\"\nprint n, json::V()\n", "[a][1]1"},
		{"written name bound in a later turn of a loop", "i = 0\nfor i < 2:\n    if i == 1:\n        import x\n    import \"a/x\"\n    i = i + 1\nprint x::V()\n", "[a][x]s"},
		{"constructor", "import \"a/t\"\ndef f() -> String: t::T(P: \"z\").P\nimport t\nprint f()\n", "z"},
	})
}

// With "as", the alias is the only name that the import provides.
func TestImportAliasIsTheOnlyName(t *testing.T) {
	for _, tc := range []struct{ name, src, hidden string }{
		{"own name", "import \"a/x\" as m\nprint x::V()\n", "x"},
		{"path", "import x as m\nprint x::V()\n", "x"},
		{"declared name", "import q as m\nprint y::V()\n", "y"},
		{"alias equal to the path", "import q as q\nprint y::V()\n", "y"},
		{"in a function", "def f() -> String:\n    import x as m\n    x::V()\nprint f()\n", "x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkedAndUnchecked(t, func(t *testing.T, check bool) {
				_, err := runIn(t, writeModules(t, identityModules()), tc.src, check)
				want := "module '" + tc.hidden + "' not found or not imported"
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("got %v; want %q", err, want)
				}
			})
		})
	}
	// A name that was already usable stays.
	runIdentityCases(t, identityModules(), []identityCase{
		{"earlier name", "import \"a/x\"\nimport q as x2\nimport q as q\nn: Int = x::V()\nprint n\n", "[a]1"},
		{"earlier declared name", "import p\nimport q as q\nn: Int = x::V()\nprint n\n", "3"},
	})
}

// The type checker keeps the names of imports in the scopes where the
// evaluator binds them.
func TestImportScopes(t *testing.T) {
	const inner = "import \"a/x\" as x\n        x::V()\n"
	runIdentityCases(t, identityModules(), []identityCase{
		{"function", "import x\ndef f() -> Int:\n    import \"a/x\" as x\n    x::V()\nn: String = x::V()\nprint n, f()\n", "[x][a]s1"},
		{"lambda", "import x\ng = ||:\n    import \"a/x\" as x\n    x::V()\nn: String = x::V()\nprint n, g()\n", "[x][a]s1"},
		{"method", "import x\nstruct S:\n    P: Int\n    def F(self) -> Int:\n        " + inner + "n: String = x::V()\nprint n, S(P: 1).F()\n", "[x][a]s1"},
		{"function without an alias", "import x\ndef f() -> Int:\n    import \"a/x\"\n    n: Int = x::V()\n    n\nprint f()\n", "[x][a]1"},
		{"path after a function's import", "def f() -> String:\n    import x\n    x::V()\nimport \"a/x\"\nn: Int = x::V()\nprint n, f()\n", "[a][x]1s"},
		{"branch", "if true:\n    import \"a/x\" as json\nn: Int = json::V()\nprint n\n", "[a]1"},
		{"else branch", "if false:\n    import x\nelse:\n    import \"a/x\" as json\nn: Int = json::V()\nprint n\n", "[a]1"},
		{"loop", "i = 0\nfor i < 1:\n    import \"a/x\" as json\n    i = i + 1\nn: Int = json::V()\nprint n\n", "[a]1"},
		{"case", "match 1:\n    case Int:\n        import \"a/x\" as json\nn: Int = json::V()\nprint n\n", "[a]1"},
		{"case with a binding", "match 1:\n    case Int as z:\n        import \"a/x\" as json\n        print json::V(), z\nprint json::Stringify([1])!\n", "[a]11[1]"},
		{"type of a function's import", "def f():\n    import t\n    t::Mk()\nv: t::T = f()\nprint v.P\n", "1"},
	})
	for _, src := range []string{
		"import x\ndef f() -> Int:\n    import \"a/x\" as x\n    x::V()\nn: Int = x::V()\nprint n\n",
		"import x\ndef f() -> String:\n    import \"a/x\"\n    x::V()\nprint f()\n",
	} {
		_, err := runIn(t, writeModules(t, identityModules()), src, true)
		if err == nil || !strings.Contains(err.Error(), "type mismatch") {
			t.Errorf("%q: got %v; want a type mismatch", src, err)
		}
	}
}

func TestModuleRunsOnce(t *testing.T) {
	dir := writeModules(t, identityModules())
	pairs := [][3]string{
		{"x", "./x", "[x]ss"},
		{"x", "a/../x", "[x]ss"},
		{"x", "/x", "[x]ss"},
		{"x", "../" + filepath.Base(dir) + "/x", "[x]ss"},
		{"d", "d/module", "[d]44"},
	}
	link := func(old, name string) bool {
		if err := os.Symlink(old, filepath.Join(dir, name)); err != nil {
			t.Log("no symlinks:", err)
			return false
		}
		return true
	}
	if link("x.les", "y.les") && link(".", "l") {
		pairs = append(pairs, [3]string{"x", "y", "[x]ss"}, [3]string{"x", "l/x", "[x]ss"})
	}
	cases := []identityCase{
		{"aliases and a function", "import x as p\nimport x as q\nimport x\ndef f() -> String:\n    import x\n    x::V()\nprint p::V(), q::V(), f(), f()\n", "[x]ssss"},
		{"through another module", "import x as p\nimport use\nprint p::V(), use::G()\n", "[x]ss"},
	}
	for _, pair := range pairs {
		for _, p := range [][2]string{{pair[0], pair[1]}, {pair[1], pair[0]}} {
			cases = append(cases, identityCase{p[0] + " then " + p[1],
				"import \"" + p[0] + "\" as p\nimport \"" + p[1] + "\" as q\nprint p::V(), q::V()\n", pair[2]})
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checkedAndUnchecked(t, func(t *testing.T, check bool) {
				got, err := runIn(t, dir, tc.src, check)
				if err != nil || got != tc.want {
					t.Fatalf("got %q, %v; want %q", got, err, tc.want)
				}
			})
		})
	}
	// A relative base directory and a link to an absolute path.
	t.Run("relative directory", func(t *testing.T) {
		if !link(filepath.Join(dir, "x.les"), "abs.les") {
			t.Skip("no symlinks")
		}
		t.Chdir(dir)
		checkedAndUnchecked(t, func(t *testing.T, check bool) {
			got, err := runIn(t, ".", "import x as p\nimport abs as q\nprint p::V(), q::V()\n", check)
			if err != nil || got != "[x]ss" {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	})
	// The loader and the type checker identify the file alike.
	t.Run("one type through a link", func(t *testing.T) {
		if !link("t.les", "u.les") {
			t.Skip("no symlinks")
		}
		checkedAndUnchecked(t, func(t *testing.T, check bool) {
			got, err := runIn(t, dir, "import t\nimport u\nv: u::T = t::Mk()\nprint v is u::T, v is t::T\n", check)
			if err != nil || got != "truetrue" {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	})
}

// An interface embeds what its own module means, whatever the importer calls
// its modules.
func TestModuleInterfaceEmbedding(t *testing.T) {
	const (
		foo  = "interface Base:\n    def Foo(self): Int\n"
		zed  = "interface Base:\n    def Zed(self): Int\n"
		sub  = "interface Sub:\n    Base\n    def Bar(self): Int\n"
		impl = "struct S:\n    P: Int\n    def Foo(self) -> Int: 1\n    def Bar(self) -> Int: 2\n"
	)
	files := map[string]string{
		"i.les": foo + sub, "o/i.les": zed + sub,
		"b.les": foo, "o/b.les": zed,
		"u.les":   "import b\ninterface Sub:\n    b::Base\n    def Bar(self): Int\n",
		"v.les":   "import \"o/i\" as v\ninterface Base:\n    def Foo(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n",
		"w.les":   "import \"./i\" as p\n",
		"pv.les":  "interface base:\n    def Foo(self): Int\ninterface Sub:\n    base\n    def Bar(self): Int\n",
		"gen.les": "interface base:\n    def Foo(self): Int\ninterface Sub[T]:\n    base\n    def Bar(self): T\n",
	}
	one := func(imports, iface string) string {
		return imports + impl + "def g(v): v is " + iface + "\nprint g(S(P: 1))\n"
	}
	two := func(imports, a, b string) string {
		return imports + impl + "def g(v): (v is " + a + ", v is " + b + ")\ny, n = g(S(P: 1))\nprint y, n\n"
	}
	runIdentityCases(t, files, []identityCase{
		{"two modules with the same names", two("import i as p\nimport \"o/i\" as m\n", "p::Sub", "m::Sub"), "truefalse"},
		{"an alias is the other module's path", two("import i as p\nimport \"o/i\" as i\n", "p::Sub", "i::Sub"), "truefalse"},
		{"shared file", two("import w\nimport i as q\nimport \"o/i\" as m\n", "q::Sub", "m::Sub"), "truefalse"},
		{"qualified, importer aliases the module", one("import b as q\nimport u\n", "u::Sub"), "true"},
		{"qualified, importer takes the name", one("import u\nimport \"o/b\" as b\n", "u::Sub"), "true"},
		{"qualified, not imported by the importer", one("import u\n", "u::Sub"), "true"},
		{"own module imports one of its name", one("import v\n", "v::Sub"), "true"},
		{"private", one("import pv\n", "pv::Sub"), "true"},
		{"generic", one("import gen\n", "gen::Sub[Int]"), "true"},
	})
}

// The host's modules and loader, without type checking.
func TestHostModulesAndLoader(t *testing.T) {
	module := func(name, val string) *ModuleValue {
		return &ModuleValue{Name: name, Exports: map[string]Value{"V": StringValue(val)}}
	}
	for _, tc := range []struct {
		name, want, loads string
		programs          []string
	}{
		{"registered", "host", "", []string{"import host\nprint host::V\n"}},
		{"registered with alias", "hosthost", "", []string{"import host as h\nprint h::V, host::V\n"}},
		{"alias of another module", "hosthost", "a/x", []string{"import \"a/x\" as host\nimport host as h\nprint h::V\nimport host\nprint host::V\n"}},
		{"one call for a path", "xxx", "x", []string{"import x\nimport x as y\ndef f():\n    import x\n    x::V\nprint f(), f(), y::V\n"}},
		{"a name is not a path", "p/foofoo", "p/foo foo", []string{"import \"p/foo\" as m\nimport foo\nprint m::V, foo::V\n"}},
		{"two programs", "x", "a/x x", []string{"import \"a/x\"\n\nimport x\n", "print x::V\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := NewEvaluator()
			var out strings.Builder
			var loads []string
			ev.SetOutput(&out)
			ev.globalEnv.RegisterModule(module("host", "host"))
			ev.SetModuleLoader(func(path string) (*ModuleValue, error) {
				loads = append(loads, path)
				return module(filepath.Base(path), path), nil
			})
			for _, src := range tc.programs {
				if _, err := ev.EvalProgram(parseMain(t, src)); err != nil {
					t.Fatal(err)
				}
			}
			if out.String() != tc.want || strings.Join(loads, " ") != tc.loads {
				t.Fatalf("got %q, loads %q; want %q, %q", out.String(), loads, tc.want, tc.loads)
			}
		})
	}

	// Modules see what is registered in the parent environment of the loader.
	parent := NewEnvironment(nil)
	parent.RegisterModule(module("host", "host"))
	fml := NewFileModuleLoader(writeModules(t, map[string]string{"m.les": "import host as h\nV = h::V\n"}))
	fml.SetParentEnv(parent)
	mod, err := fml.Load("m")
	if err != nil || Force(mod.Exports["V"]) != StringValue("host") {
		t.Fatal(mod, err)
	}
}

// Running an import again does not grow what a name remembers.
func TestImportInLoopKeepsBoundedHistory(t *testing.T) {
	ev := NewEvaluator()
	ev.SetModuleLoader(func(path string) (*ModuleValue, error) {
		return &ModuleValue{Name: "x", Exports: map[string]Value{}}, nil
	})
	src := "i = 0\nfor i < 100:\n    import \"a/x\"\n    import \"b/x\"\n    import \"c/x\"\n    i = i + 1\n"
	if _, err := ev.EvalProgram(parseMain(t, src)); err != nil {
		t.Fatal(err)
	}
	n := 0
	for m := ev.globalEnv.modules["x"]; m != nil; m = m.before {
		n++
	}
	if n > 3 {
		t.Fatalf("history of %d for 3 imports", n)
	}
}

func BenchmarkImportInFunction(b *testing.B) {
	dir := writeModules(b, map[string]string{"x.les": "def V() -> Int: 1\n", "a/m.les": "def V() -> Int: 1\n"})
	for _, tc := range []struct{ name, src string }{
		{"loaded", "import x\ndef F() -> Int:\n    import x\n    x::V()\n"},
		{"local", "def F() -> Int:\n    import x\n    x::V()\n"},
		{"alias", "import \"a/m\"\ndef F() -> Int:\n    import \"a/m\" as q\n    q::V()\n"},
		{"none", "import x\ndef F() -> Int: x::V()\n"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ev := NewEvaluator()
			ev.SetFileModuleLoader(NewFileModuleLoader(dir))
			if _, err := ev.EvalProgram(parseMain(b, tc.src)); err != nil {
				b.Fatal(err)
			}
			f, _ := ev.globalEnv.Get("F")
			b.ReportAllocs()
			for b.Loop() {
				v, err := ev.callValue(f, nil)
				if err != nil {
					b.Fatal(err)
				}
				Force(v)
			}
		})
	}
}

// embeddingModules has an Int t and a String t.
func embeddingModules() map[string]string {
	const tmpl = "struct T:\n    P: TYPE = LIT\n    def Who(): @P\ninterface I:\n    Who(): TYPE\ndef V(): LIT\n"
	num := strings.NewReplacer("TYPE", "Int", "LIT", "1").Replace(tmpl)
	str := strings.NewReplacer("TYPE", "String", "LIT", "\"s\"").Replace(tmpl)
	const uses = "import \"a/t\"\nstruct S:\n    t::T\ninterface J:\n    t::I\nimport t\n"
	return map[string]string{"a/t.les": num, "t.les": str, "o.les": "module t\ndef V(): \"o\"\n", "uses.les": uses}
}

// A declaration may be used after a later import, but the names it embeds keep
// the meaning they had where it was written.
func TestEmbeddedModuleNameAtDeclaration(t *testing.T) {
	const ints = "struct I3:\n    def Who(): 3\n"
	runIdentityCases(t, embeddingModules(), []identityCase{
		{"struct", "import \"a/t\"\nstruct S:\n    t::T\nimport t\nn: Int = S().Who()\nprint n\n", "1"},
		{"generic struct", "import \"a/t\"\nstruct S[Q]:\n    t::T\n    E: Q\nimport t\nn: Int = S[Int](E: 2).Who()\nprint n\n", "1"},
		{"struct with init", "import \"a/t\"\nstruct S:\n    t::T\n    def init(): 0\nimport t\nn: Int = S().Who()\nprint n\n", "1"},
		{"interface", "import \"a/t\"\ninterface J:\n    t::I\nimport t\n" + ints + "print I3() is J\n", "true"},
		{"generic interface", "import \"a/t\"\ninterface J[Q]:\n    t::I\n    Get(): Q\nimport t\n" +
			"struct G:\n    def Who(): 3\n    def Get(): 4\nprint G() is J[Int]\n", "true"},
		{"declared in a module", "import uses\n" + ints + "n: Int = uses::S().Who()\nprint n, I3() is uses::J\n", "1true"},
	})
}

// The type checker sees in a branch what was imported before the branch and in
// it, not what another branch imports.
func TestImportInBranch(t *testing.T) {
	const use = "    n: Int = t::V()\n    print n\n"
	runIdentityCases(t, embeddingModules(), []identityCase{
		{"else", "if false:\n    import t\n    0\nelse:\n    import \"a/t\"\n" + use, "1"},
		{"else after an import", "import \"a/t\"\nif false:\n    import t\n    0\nelse:\n" + use, "1"},
		{"else in a function", "import \"a/t\"\ndef f():\n    if false:\n        import t\n        0\n    else:\n        n: Int = t::V()\n        print n\nf()\n", "1"},
		{"nested", "if false:\n    import t\n    0\nelse:\n    if true:\n        import \"a/t\"\n        def g(): t::V()\n        n: Int = g()\n        print n\n", "1"},
		{"match case", "match 1:\n    case String:\n        import t\n        0\n    case _:\n        import \"a/t\"\n        n: Int = t::V()\n        print n\n", "1"},
		{"match case after an import", "import \"a/t\"\nmatch 1:\n    case String:\n        import t\n        0\n    case _:\n        n: Int = t::V()\n        print n\n", "1"},
		{"tuple case keeps its import", "import \"a/t\"\nmatch (1, 2):\n    case (x, y):\n        import t\n        print t::V()\nn: Int = t::V()\nprint n\n", "s1"},
		{"own name after a written one", "import \"a/t\" as t\nif true:\n    import o\n    n: Int = t::V()\n    print n\n", "1"},
		{"after an if in a match case", "import \"a/t\"\nmatch 1:\n    case _:\n        if true:\n            import t\n            0\n        n: String = t::V()\n        print n\n", "s"},
		{"import from an earlier turn", "i = 0\nfor i < 2:\n    import \"a/t\"\n    if i == 0:\n        import o\n    n: String = t::V()\n    print n\n    i = i + 1\n", "oo"},
	})
}

// Current behaviour, not a promise: rebinding is unspecified, and writing a
// name again changes what an earlier use of it means.
func TestImportRebinding(t *testing.T) {
	runIdentityCases(t, embeddingModules(), []identityCase{
		{"written again", "import \"a/t\" as m\nn = m::V()\nimport t as m\nprint n\n", "s"},
	})
}

func TestModuleNameByPosition(t *testing.T) {
	// The checker rejects the first program.
	got, err := runIn(t, writeModules(t, embeddingModules()), "def f(): t::V()\nimport t\nprint f()\n", false)
	if err != nil || got != "s" {
		t.Fatalf("use in a function before any import: got %q, %v", got, err)
	}
	runIdentityCases(t, embeddingModules(), []identityCase{
		{"same line", "import \"a/t\"; x: Int = t::V(); import t; y: String = t::V()\nprint x, y\n", "1s"},
	})
}
