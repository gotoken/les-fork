package eval

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Programs checked against the import rules. Both modes must give the same
// output and diagnostic. importFiles are present in every case.
var importFiles = map[string]string{
	"x.les":      "print \"[x]\"\ndef V() -> String: \"s\"\n",
	"a/x.les":    "print \"[a/x]\"\ndef V() -> Int: 1\n",
	"p/x.les":    "print \"[p]\"\ndef V() -> String: \"p\"\n",
	"q/x.les":    "print \"[q]\"\ndef V() -> String: \"q\"\n",
	"a.les":      "print \"[a]\"\ndef V() -> Int: 1\n",
	"b.les":      "print \"[b]\"\ndef V() -> Int: 2\n",
	"a/y.les":    "def V() -> Int: 1\n",
	"q.les":      "module y\ndef V() -> String: \"q\"\n",
	"o/q.les":    "module y\ndef V() -> String: \"oq\"\n",
	"a/json.les": "def V() -> Int: 1\n",
	"json.les":   "def V() -> Int: 7\n",
}

// structFiles are x.les and a/x.les declaring types that differ.
var structFiles = map[string]string{
	"x.les":   "struct T:\n    P: Int\ndef Mk() -> T: T(P: 1)\n",
	"a/x.les": "struct T:\n    P: String\ndef Mk() -> T: T(P: \"q\")\n",
}

type importCase struct {
	name  string
	src   string
	files map[string]string // added to importFiles
	links map[string]string // symbolic links: name to target
	stdin string
	want  string // output of an accepted program
	err   string // part of the diagnostic of a rejected one
	// ran is what an unchecked run prints before the diagnostic. A checked
	// run prints nothing.
	ran string
}

var importCases = append([]importCase{
	// accepted
	{name: "initialization where the import is written", src: "import a\nprint a::V()\nimport b\nprint b::V()\n", want: "[a]1[b]2"},
	{name: "imports first", src: "import a\nimport b\nprint a::V()\nprint b::V()\n", want: "[a][b]12"},
	{name: "stdin is consumed in order", src: "import a\nn = gets()!\nimport b\nprint \"main=\", n, \" b=\", b::V()\n", files: map[string]string{"a.les": "def V() -> Int: 1\n", "b.les": "L = gets()!\ndef V(): L\n"}, stdin: "one\ntwo\n", want: "main=one b=two"},
	{name: "stdin consumed by a module first", src: "import a\nimport b\nn = gets()!\nprint \"main=\", n, \" b=\", b::V()\n", files: map[string]string{"a.les": "def V() -> Int: 1\n", "b.les": "L = gets()!\ndef V(): L\n"}, stdin: "one\ntwo\n", want: "main=two b=one"},
	{name: "exit before a later import", src: "import a\nif a::V() == 1:\n    exit(0)\nimport b\nprint b::V()\n", want: "[a]"},
	{name: "two aliases instead of rebinding", src: "import \"p/x\" as p\nimport \"q/x\" as q\ndef f() -> String: p::V()\nprint f(), q::V()\n", want: "[p][q]pq"},
	{name: "import moved out of a function", src: "import x\nprint \"start \"\ndef f() -> String: x::V()\nprint f(), f()\n", want: "[x]start ss"},
	{name: "choose between two modules by value", src: "import x as real\nimport \"p/x\" as fake\ndebug = false\nV = debug ? real::V : fake::V\nprint V()\n", want: "[x][p]p"},
	{name: "same module again", src: "import x\nprint x::V()\nimport x\nimport x as k\nprint k::V()\n", want: "[x]ss"},
	{name: "alias then plain module of the same last element", src: "import \"a/x\" as m\nimport \"x\" as k\nprint m::V(), \" \", k::V()\n", want: "[a/x][x]1 s"},
	{name: "later alias does not change an earlier thunk", src: "import x\nn: String = x::V()\nimport \"a/x\" as m\nprint n\n", want: "[x][a/x]s"},
	{name: "several names, one initialization", src: "import x as p\nimport x as q\nimport x\nimport \"lk/x\" as r\nprint p::V(), q::V(), x::V(), r::V()\n", links: map[string]string{"lk/x.les": "../x.les"}, want: "[x]ssss"},
	{name: "same file through a symlink", src: "import x\nimport \"l/x\"\nprint x::V()\n", links: map[string]string{"l/x.les": "../x.les"}, want: "[x]s"},
	{name: "another file uses the name differently", src: "import x\nimport u\nprint x::V(), u::G()\n", files: map[string]string{"u.les": "import \"a/x\"\ndef G() -> Int: x::V()\n"}, want: "[x][a/x]s1"},
	{name: "local json under an alias", src: "import json\nimport \"a/json\" as m\nprint m::V(), json::Stringify([1])!\n", want: "1[1]"},
	{name: "alias before the built-in json", src: "import \"a/json\" as m\nimport json\nprint m::V(), json::Stringify([1])!\n", want: "1[1]"},
	{name: "alias takes an unused built-in name", src: "import \"a/json\" as math\nimport math as mm\nprint math::V(), mm::Abs(-3)\n", want: "13"},
	{name: "alias io does not affect bufio", src: "import \"a/x\" as io\nimport bufio\nr = bufio::Reader(Stdin)\nprint r.ReadLine()!, io::V()\n", stdin: "hi\n", want: "[a/x]hi1"},
	{name: "built-in io imported under another name", src: "import \"a/x\" as io\nimport io as i\nimport bufio\nr = bufio::Reader(i::Stdin)\ns = bufio::Reader(Stdin)\nprint r.ReadLine()!, s.ReadLine()!, io::V()\n", stdin: "one\ntwo\n", want: "[a/x]onetwo1"},
	{name: "alias of a module with a declaration", src: "import \"a/y\"\nimport q as m\nn: Int = y::V()\nprint n, m::V()\n", want: "1q"},
	{name: "path that is not a name", src: "import \"my-mod\"\nprint my_mod::V()\n", files: map[string]string{"my-mod.les": "module my_mod\ndef V() -> Int: 5\n"}, want: "5"},
	{name: "std module and local file under an alias", src: "import \"std/yaml\"\nimport yaml as y2\nprint y2::V(), yaml::Parse(\"a: 1\\n\")[\"a\"]\n", files: map[string]string{"yaml.les": "def V() -> String: \"local\"\n"}, want: "local1"},
	{name: "std module under an alias", src: "import \"std/yaml\" as sy\nimport yaml\nd = sy::Parse(\"a: 1\\n\")\nif d is Error:\n    print \"err\"\nelse:\n    print yaml::V(), d[\"a\"]\n", files: map[string]string{"yaml.les": "def V() -> String: \"local\"\n"}, want: "local1"},
	{name: "std module imported again", src: "import \"std/yaml\"\nimport \"std/yaml\" as y\nimport \"std/yaml\"\nprint yaml::Parse is Error, y::Parse is Error\n", want: "falsefalse"},
	{name: "variable with the name of a module", src: "import x\nx = 5\nprint x, x::V()\n", want: "[x]5s"},
	{name: "qualifier in a string or regex literal", src: "print \"x::V\"\nr = /x::V/\nimport x\nprint x::V()\n", want: "x::V[x]s"},
	{name: "qualifier in a regex type", src: "def g(v): v is /x::V/\nimport x\nprint x::V()\n", want: "[x]s"},
	{name: "built-in used before its own import", src: "n = 1\nprint math::Abs(-n)\nimport math\nprint math::Abs(-n)\n", want: "11"},
	{name: "same path again after chdir", src: "import os\nimport \"p/x\" as a\nos::Chdir(\"d\")!\nimport \"p/x\" as b\nimport \"q/x\" as e\nprint a::V(), b::V(), e::V()\n", files: map[string]string{"d/p/x.les": "print \"[a/x]\"\ndef V() -> Int: 1\n", "d/q/x.les": "print \"[a/x]\"\ndef V() -> Int: 1\n"}, want: "[p][q]ppq"},
	// values that changed
	{name: "as adds no name for the path", src: "import \"a/x\"\nimport x as m\nprint x::V(), m::V()\n", want: "[a/x][x]1s"},
	{name: "as with the path adds no declared name", src: "import \"a/y\"\nimport q as q\nprint y::V(), q::V()\n", want: "1q"},
	{name: "as keeps the built-in (preserved)", src: "import \"a/json\" as m\nprint json::Stringify([1])!\n", files: map[string]string{"a/json.les": "def Stringify(v): \"mine\"\n"}, want: "[1]"},
	{name: "as keeps the earlier module (preserved)", src: "import \"p/x\"\nimport \"q/x\" as m\nprint x::V()\n", want: "[p][q]p"},
	{name: "interfaces of two modules under two names", src: "import \"o/i\" as oi\nimport i\nstruct S:\n    P: Int\n    def Foo(self) -> Int: 1\n    def Bar(self) -> Int: 2\ndef f(v): v is oi::Sub\nprint f(S(P: 1)), S(P: 1) is i::Sub\n", files: map[string]string{"i.les": "interface Base:\n    def Foo(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n", "o/i.les": "interface Base:\n    def Zed(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n"}, want: "falsetrue"},
	// hidden by as
	{name: "as hides the last element", src: "import \"a/x\" as m\nprint x::V()\n", err: "main.les:2: module 'x' not found or not imported at col 7", ran: "[a/x]"},
	{name: "as hides the path", src: "import x as m\nprint x::V()\n", err: "main.les:2: module 'x' not found or not imported at col 7", ran: "[x]"},
	{name: "as hides the declared name", src: "import q as q\nprint y::V()\n", err: "main.les:2: module 'y' not found or not imported at col 7"},
	{name: "local file under an alias does not replace std name", src: "import \"std/yaml\"\nimport yaml as y2\nprint yaml::V()\n", files: map[string]string{"yaml.les": "def V() -> String: \"local\"\n"}, err: "module 'yaml'"},
	// used before the import
	{name: "used before import at top level", src: "print b::V()\nimport b\n", err: "main.les:2: module 'b' is used at main.les:1, before its import at col 1"},
	{name: "used before import in a function", src: "def f(): b::V()\nimport b\nprint f()\n", err: "main.les:2: module 'b' is used at main.les:1, before its import at col 1"},
	{name: "built-in used then taken", src: "print json::Stringify([1])!\nimport \"a/json\"\nprint json::V()\n", err: `main.les:2: 'json' was already used for the built-in module at main.les:1; use 'as' to give "a/json" another name at col 1`},
	{name: "built-in used in a function then taken", src: "def f(): json::Stringify([1])!\nimport \"a/json\"\nprint f()\n", files: map[string]string{"a/json.les": "def Stringify(v): \"mine\"\n"}, err: `main.les:2: 'json' was already used for the built-in module at main.les:1; use 'as' to give "a/json" another name at col 1`},
	{name: "declared name used before import", src: "def f(): y::V()\nimport q\nprint f()\n", err: "main.les:2: module 'y' is used at main.les:1, before its import at col 1"},
	{name: "declared name is a used built-in", src: "def f(): json::Stringify([1])!\nimport q\nprint f()\n", files: map[string]string{"q.les": "module json\ndef Stringify(v): \"mine\"\n"}, err: `main.les:2: 'json' was already used for the built-in module at main.les:1; "q" declares module json, use 'as' to give it another name at col 1`},
	{name: "alias used before import", src: "def f(): m::Abs(-1)\nimport math as m\nprint f()\n", err: "main.les:2: module 'm' is used at main.les:1, before its import at col 1"},
	{name: "std name used before import", src: "def f(): yaml::Parse(\"a: 1\")\nimport \"std/yaml\"\nprint 1\n", err: "main.les:2: module 'yaml' is used at main.les:1, before its import at col 1"},
	// one name, two modules
	{name: "function uses the first module", src: "import x\ndef f() -> String: x::V()\nimport \"a/x\" as x\nn: String = f()\nprint n\n", err: `main.les:3: 'x' already names module "x" imported at main.les:1; use 'as' to give "a/x" another name at col 1`},
	{name: "thunk uses the first module", src: "import x\np = (x::V(), 0)\nimport \"a/x\" as x\ns: String = p[0]\nprint s\n", err: `main.les:3: 'x' already names module "x" imported at main.les:1; use 'as' to give "a/x" another name at col 1`},
	{name: "alias rebound with the same type", src: "import \"p/x\" as db\ndef f() -> String: db::V()\nimport \"q/x\" as db\nprint f()\n", err: `main.les:3: 'db' already names module "p/x" imported at main.les:1; use 'as' to give "q/x" another name at col 1`},
	{name: "last element rebound", src: "import \"p/x\"\nn: String = x::V()\nimport \"q/x\"\nprint n\n", err: `main.les:3: 'x' already names module "p/x" imported at main.les:1; use 'as' to give "q/x" another name at col 1`},
	{name: "name in a type annotation rebound", src: "import x\ndef f(v: x::T) -> Int: v.P\nw = x::Mk()\nimport \"a/x\" as x\nprint f(w)\n", files: structFiles, err: `main.les:4: 'x' already names module "x" imported at main.les:1; use 'as' to give "a/x" another name at col 1`},
	{name: "name in is rebound", src: "import x\ndef f(v): v is x::T\nw = x::Mk()\nimport \"a/x\" as x\nprint f(w)\n", files: structFiles, err: `main.les:4: 'x' already names module "x" imported at main.les:1; use 'as' to give "a/x" another name at col 1`},
	{name: "name in an embedded struct rebound", src: "import x\nstruct C:\n    x::T\nimport \"a/x\" as x\nc = C(P: 3)\nn: Int = c.P\nprint n\n", files: structFiles, err: `main.les:4: 'x' already names module "x" imported at main.les:1; use 'as' to give "a/x" another name at col 1`},
	{name: "typed use then plain import", src: "import \"a/x\" as x\nn: Int = x::V()\nimport x\nprint n\n", err: `main.les:3: 'x' already names module "a/x" imported at main.les:1; use 'as' to give "x" another name at col 1`},
	{name: "interface name rebound", src: "import \"o/i\"\nstruct S:\n    P: Int\n    def Foo(self) -> Int: 1\n    def Bar(self) -> Int: 2\ndef f(v): v is i::Sub\nimport i\nprint f(S(P: 1))\n", files: map[string]string{"i.les": "interface Base:\n    def Foo(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n", "o/i.les": "interface Base:\n    def Zed(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n"}, err: `main.les:7: 'i' already names module "o/i" imported at main.les:1; use 'as' to give "i" another name at col 1`},
	{name: "typed use then another path", src: "import x\nn: String = x::V()\nimport \"a/x\"\nprint n\n", err: `main.les:3: 'x' already names module "x" imported at main.les:1; use 'as' to give "a/x" another name at col 1`},
	{name: "another path then plain name", src: "import \"a/x\"\nimport x\nn: String = x::V()\nprint n\n", err: `main.les:2: 'x' already names module "a/x" imported at main.les:1; use 'as' to give "x" another name at col 1`},
	{name: "two paths with the same last element", src: "import x\nimport \"a/x\"\nn: Int = x::V()\nprint n\n", err: `main.les:2: 'x' already names module "x" imported at main.les:1; use 'as' to give "a/x" another name at col 1`},
	{name: "alias rebound to the plain module", src: "import \"a/x\" as m\nimport x as m\nprint m::V()\n", err: `main.les:2: 'm' already names module "a/x" imported at main.les:1; use 'as' to give "x" another name at col 1`},
	{name: "declared name clashes", src: "import \"a/y\"\nimport q\nn: Int = y::V()\nprint n, q::V()\n", err: `main.les:2: 'y' already names module "a/y" imported at main.les:1; "q" declares module y, use 'as' to give it another name at col 1`},
	{name: "declared name replaced silently before", src: "import \"a/y\"\nimport q\nprint y::V()\n", err: `main.les:2: 'y' already names module "a/y" imported at main.les:1; "q" declares module y, use 'as' to give it another name at col 1`},
	{name: "std module and local file share a name", src: "import \"std/yaml\"\nimport yaml\nprint yaml::V()\n", files: map[string]string{"yaml.les": "def V() -> String: \"local\"\n"}, err: `main.les:2: 'yaml' already names module "std/yaml" imported at main.les:1; use 'as' to give "yaml" another name at col 1`},
	{name: "built-in imported then local file", src: "import json\nimport \"a/json\"\nprint json::V()\n", err: `main.les:2: 'json' already names module "json" imported at main.les:1; use 'as' to give "a/json" another name at col 1`},
	{name: "local file then built-in", src: "import \"a/json\"\nimport json\nprint json::V()\n", err: `main.les:2: 'json' already names module "a/json" imported at main.les:1; use 'as' to give "json" another name at col 1`},
	// not at the top level
	{name: "explicit indent block", src: "if true: +; import a; print a::V();;\n", err: "main.les:1: import must be at the top level of a file at col 13"},
	{name: "if block", src: "if true:\n    import x\n    print x::V()\n", err: "main.les:2: import must be at the top level of a file at col 5"},
	{name: "dead branch", src: "if false:\n    import x\nimport \"a/x\"\nn: String = x::V()\nprint n\n", err: "main.les:2: import must be at the top level of a file at col 5"},
	{name: "else branch taken", src: "if false:\n    import x\nelse:\n    import \"a/x\"\nn: Int = x::V()\nprint n\n", err: "main.les:2: import must be at the top level of a file at col 5"},
	{name: "else branch not taken", src: "if true:\n    import x\nelse:\n    import \"a/x\"\nn: Int = x::V()\nprint n\n", err: "main.les:2: import must be at the top level of a file at col 5"},
	{name: "loop", src: "i = 0\nfor i < 2:\n    if i == 0:\n        import x\n    else:\n        import \"a/x\"\n        n: Int = x::V()\n        print n\n    i = i + 1\n", err: "main.les:4: import must be at the top level of a file at col 9"},
	{name: "alias used outside the function", src: "def f() -> Int:\n    import \"a/x\" as m\n    m::V()\nprint f(), m::V()\n", err: "main.les:2: import must be at the top level of a file at col 5"},
	{name: "function then embed", src: "def f() -> Int:\n    import x\n    1\nprint f()\nimport \"a/x\" as m\nstruct C:\n    x::T\nprint C(P: \"z\").P\n", err: "main.les:2: import must be at the top level of a file at col 5"},
	{name: "function body", src: "print \"start \"\ndef f() -> String:\n    import x\n    x::V()\nprint f(), f()\n", err: "main.les:3: import must be at the top level of a file at col 5"},
	{name: "function body after a use", src: "import x\ndef f() -> String:\n    n: String = x::V()\n    import \"a/x\" as x\n    n\nprint f()\n", err: "main.les:4: import must be at the top level of a file at col 5"},
	{name: "lambda", src: "import x\ng = ||:\n    import \"a/x\" as x\n    x::V()\nn: String = x::V()\nprint n, g()\n", err: "main.les:3: import must be at the top level of a file at col 5"},
	{name: "method", src: "struct Q:\n    P: Int\n    def F(self) -> Int:\n        import \"a/x\" as m\n        m::V()\nprint Q(P: 1).F()\n", err: "main.les:4: import must be at the top level of a file at col 9"},
	{name: "match case", src: "match 1:\n    case Int:\n        import x\n        print x::V()\n    case _:\n        print \"no\"\n", err: "main.les:3: import must be at the top level of a file at col 9"},
	{name: "missing module in a dead branch", src: "if false:\n    import nox\nprint \"ok\"\n", err: "main.les:2: import must be at the top level of a file at col 5"},
	// inside a module
	{name: "import in a function of a module", src: "print \"start \"\nimport u\nprint \"end\"\n", files: map[string]string{"u.les": "def G() -> String:\n    import x\n    x::V()\n"}, err: "u.les:2: import must be at the top level of a file at col 5", ran: "start "},
	{name: "cycle broken by a function import", src: "import u\nprint u::G()\n", files: map[string]string{"u.les": "def G() -> Int:\n    import w\n    w::H()\n", "w.les": "import u\ndef H() -> Int: 3\n"}, err: "u.les:2: import must be at the top level of a file at col 5"},
	{name: "clash in a module", src: "import x\nprint \"main \"\nimport u\nprint \"end\"\n", files: map[string]string{"u.les": "import \"p/x\" as m\nimport \"q/x\" as m\n"}, err: `u.les:2: 'm' already names module "p/x" imported at u.les:1; use 'as' to give "q/x" another name at col 1`, ran: "[x]main "},
	{name: "use before import in a module", src: "import u\nprint u::G()\n", files: map[string]string{"u.les": "def G(): x::V()\nimport x\n"}, err: "u.les:2: module 'x' is used at u.les:1, before its import at col 1"},
}, earlyUseCases()...)

// Raised to runModes once the type checker applies the rules too.
var importModes = runModes[1:]

// earlyUseCases puts a use of x:: in every kind of place before the import. It
// counts as a use there, even in code that never runs.
func earlyUseCases() (cases []importCase) {
	for _, tc := range []struct {
		name, code string
		line       int // of the use
	}{
		{"var annot", "def g():\n    v: x::T = nil\n    v\n", 2},
		{"param annot", "def g(v: x::T): 1\n", 1},
		{"return annot", "def g() -> x::T: 1\n", 1},
		{"default", "def g(v = x::Mk()): v\n", 1},
		{"typeparam", "def g[U: x::T](v: U): v\n", 1},
		{"typeparam default", "struct G[U = x::T]:\n    P: Int\n", 1},
		{"typearg", "def id[U](v: U) -> U: v\ndef g(): id[x::T](1)\n", 2},
		{"typearg nested", "def id[U](v: U) -> U: v\ndef g(): id[(Int, x::T)](1)\n", 2},
		{"field", "struct S:\n    a: x::T\n", 2},
		{"field default", "struct S:\n    a: Int = x::Mk().P\n", 2},
		{"embed", "struct S:\n    x::T\n", 2},
		{"method", "struct S:\n    a: Int\n    def M(self) -> Int: x::Mk().P\n", 3},
		{"iface embed", "interface I:\n    x::B\n", 1},
		{"iface sig", "interface I:\n    def M(self, v: x::T): Int\n", 2},
		{"iface ret", "interface I:\n    def M(self): x::T\n", 2},
		{"is", "def g(v): v is x::T\n", 1},
		{"case", "def g(v):\n    match v:\n        case x::T:\n            1\n        case _:\n            2\n", 3},
		{"union", "def g(v: Nil | [x::T]): 1\n", 1},
		{"func type", "def g(v: (Int) -> x::T): 1\n", 1},
		{"lambda", "g = |v|: x::Mk()\n", 1},
		{"lambda annot", "g = |v: x::T|: 1\n", 1},
		{"thunk", "g = (x::Mk(), 1)\n", 1},
		{"dead branch", "if false:\n    print x::Mk()\n", 2},
		{"loop", "def g():\n    for false:\n        x::Mk()\n", 3},
		{"else", "def g(v): v else x::Mk()\n", 1},
		{"do block", "def g(v): v.Each() do |e|: x::Mk()\n", 1},
		{"pipe", "def g(v): v |> x::F\n", 1},
		{"dict", "def g(): {\"a\": x::Mk()}\n", 1},
		{"index", "def g(v): v[x::Mk().P]\n", 1},
		{"safe chain", "def g(v): v?.F(x::Mk())\n", 1},
		{"force ternary", "def g(v): true ? x::Mk()! : 1\n", 1},
	} {
		cases = append(cases, importCase{
			name: tc.name + " before import",
			src:  tc.code + "import x\nprint \"ran\"\n",
			err: fmt.Sprintf("main.les:%d: module 'x' is used at main.les:%d, before its import at col 1",
				strings.Count(tc.code, "\n")+1, tc.line),
		})
	}
	return cases
}

// setup writes the files of a program and returns false if a link it needs
// cannot be made.
func (c importCase) setup(t *testing.T) bool {
	t.Helper()
	files := maps.Clone(importFiles)
	maps.Copy(files, c.files)
	writeFiles(t, files)
	return makeLinks(t, c.links)
}

func makeLinks(t *testing.T, links map[string]string) bool {
	t.Helper()
	for name, target := range links {
		name = filepath.FromSlash(name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.FromSlash(target), name); err != nil {
			return false
		}
	}
	return true
}

func TestImportRules(t *testing.T) {
	for _, tc := range importCases {
		for _, mode := range importModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				if !tc.setup(t) {
					t.Skip("symbolic links are not available")
				}
				out, err := runFiles(t, tc.src, tc.stdin, mode.checked)
				var exit *ExitError
				if errors.As(err, &exit) && exit.Code == 0 {
					err = nil
				}
				if tc.err == "" {
					if err != nil || out != tc.want {
						t.Fatalf("output %q, error %v; want %q", out, err, tc.want)
					}
					return
				}
				ran := tc.ran
				if mode.checked {
					ran = ""
				}
				if err == nil || !strings.Contains(err.Error(), tc.err) || out != ran {
					t.Fatalf("output %q, error %v; want output %q and %q", out, err, ran, tc.err)
				}
			})
		}
	}
}
