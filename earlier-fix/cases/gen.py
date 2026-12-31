#!/usr/bin/env python3
"""Write each counterexample as <name>/... and list what a correct run prints.
usage: gen.py            write the programs
       gen.py run LES... run them with the given binaries and print a table"""
import os, subprocess, sys
HERE = os.path.dirname(os.path.abspath(__file__))
I = 'print "[init x]"\ndef V() -> String: "s"\n'      # x.les
A = 'print "[init a/x]"\ndef V() -> Int: 1\n'         # a/x.les
B = 'print "[init b/x]"\ndef V() -> Float: 2.5\n'     # b/x.les
S = 'struct T:\n    P: Int\ndef Mk() -> T: T(P: 1)\n'
F3 = {"x.les": I, "a/x.les": A, "b/x.les": B}
def c(name, main, want, cls="i", files=None, links=None, note=""):
    f = dict(F3 if files is None else files); f["main.les"] = main
    CASES.append(dict(name=name, files=f, want=want, cls=cls, links=links or {}, note=note))
CASES = []
# --- order and alias
c("order-ax-x", 'import "a/x" as m\nimport "x" as k\nprint m::V(), " ", k::V()\n', "[init a/x][init x]1 s")
c("order-x-ax", 'import "x" as k\nimport "a/x" as m\nprint m::V(), " ", k::V()\n', "[init x][init a/x]1 s")
c("order-ax-bx", 'import "a/x" as m\nimport "b/x" as k\nprint m::V(), " ", k::V()\n', "[init a/x][init b/x]1 2.5")
c("order-ax-bx-x", 'import "a/x" as m\nimport "b/x" as k\nimport x\nprint m::V(), " ", k::V(), " ", x::V()\n', "[init a/x][init b/x][init x]1 2.5 s")
c("typed-ax-then-x", 'import "a/x" as m\nimport x\nn: String = x::V()\nprint n\n', "[init a/x][init x]s")
c("noalias-ax-x", 'import "a/x"\nimport x\nn: String = x::V()\nprint n\n', "[init a/x][init x]s")
c("noalias-ax-only", 'import "a/x"\nprint x::V()\n', "[init a/x]1")
c("alias-is-other-name", 'import other as lz\nimport lz as q\nn: Int = q::V()\nprint n\n', "1", files={"other.les": 'def V() -> String: "s"\n', "lz.les": "def V() -> Int: 1\n"})
c("alias-is-other-path", 'import "b/x" as x\nimport "x" as k\nprint x::V(), " ", k::V()\n', "[init b/x][init x]2.5 s", "ii", note="the unwritten path name x replaces the written alias x")
c("module-decl-name", 'import p as m\nimport q as k\nprint m::V(), " ", k::V()\n', "1 s", files={"p.les": "module q\ndef V() -> Int: 1\n", "q.les": 'def V() -> String: "s"\n'})
c("same-decl-name", 'import p as m\nimport q as k\nprint m::V(), " ", k::V()\n', "1 s", files={"p.les": "module z\ndef V() -> Int: 1\n", "q.les": 'module z\ndef V() -> String: "s"\n'})
c("path-hides-alias", 'import other as lz\nimport lz as q\nprint lz::V()\n', "s", "ii", files={"other.les": 'def V() -> String: "s"\n', "lz.les": "def V() -> Int: 1\n"}, note="the unwritten path name lz replaces the written alias lz, in both")
# --- one file, several spellings
c("twice", 'import x\nimport x\nprint x::V()\n', "[init x]s")
c("twice-aliases", 'import x as p\nimport x as q\nprint p::V(), q::V()\n', "[init x]ss")
c("dot-then-plain", 'import "./x" as p\nimport x as q\nprint p::V(), q::V()\n', "[init x]ss")
c("plain-then-dot", 'import x as p\nimport "./x" as q\nprint p::V(), q::V()\n', "[init x]ss")
c("dotdot-then-plain", 'import "a/../x" as p\nimport x as q\nprint p::V(), q::V()\n', "[init x]ss")
c("plain-then-dotdot", 'import x as p\nimport "a/../x" as q\nprint p::V(), q::V()\n', "[init x]ss")
c("symlink", 'import x as p\nimport y as q\nprint p::V(), q::V(), y::V()\n', "[init x]sss", links={"y.les": "x.les"})
c("symlink-type", 'import x as p\nimport y as q\nv: q::T = p::Mk()\nprint v is q::T, v is p::T\n', "truetrue", files={"x.les": S}, links={"y.les": "x.les"})
c("dir-module", 'import d as p\nimport "d/module" as q\nprint p::V(), q::V()\n', "[init d]11", files={"d/module.les": 'print "[init d]"\ndef V() -> Int: 1\n'})
# --- function-local, conditional, transitive
c("func-import", 'import "a/x" as m\ndef f() -> String:\n    import x\n    x::V()\nprint m::V(), f(), f()\n', "[init a/x][init x]1ss")
c("func-import-alias", 'import other as lz\ndef f() -> Int:\n    import lz\n    lz::V()\nn: Int = f()\nprint n\n', "1", files={"other.les": 'def V() -> String: "s"\n', "lz.les": "def V() -> Int: 1\n"})
c("repl-lz", 'def f() -> Int:\n    import lz\n    lz::V()\nimport other as lz\nn: Int = f()\nprint n, lz::V()\n', "1s", files={"other.les": 'def V() -> String: "s"\n', "lz.les": "def V() -> Int: 1\n"})
c("func-shadows-global", 'import x\ndef f() -> Int:\n    import "a/x" as x\n    x::V()\nn: String = x::V()\nprint n, f(), x::V()\n', "[init x][init a/x]s1s", note="checker keeps the function's x")
c("func-ownname-leak", 'import x\ndef f() -> Int:\n    import "a/x" as m\n    m::V()\nn: String = x::V()\nprint n, f(), x::V()\n', "[init x][init a/x]s1s", note="checker leaks a/x's own name from the function")
c("func-out-of-scope", 'def f() -> Int:\n    import "a/x" as m\n    m::V()\nprint f()\nprint m::V()\n', "ERR", "iii", note="checker accepts, evaluator: not imported")
c("lambda-import", 'import x\ng = ||:\n    import "a/x" as x\n    x::V()\nn: String = x::V()\nprint n, g()\n', "[init x][init a/x]s1")
c("method-import", 'import x\nstruct Q:\n    P: Int\n    def F(self) -> Int:\n        import "a/x" as x\n        x::V()\nn: String = x::V()\nprint n, Q(P: 1).F()\n', "[init x][init a/x]s1")
c("if-import", 'if true:\n    import "a/x" as m\nprint m::V()\n', "[init a/x]1")
c("if-both", 'if false:\n    import "a/x" as m\nelse:\n    import "x" as m\nprint m::V()\n', "[init x]s", "ii")
c("for-import", 'i = 0\nfor i < 3:\n    import "a/x" as m\n    import x\n    print m::V(), x::V()\n    i = i + 1\n', "[init a/x][init x]1s1s1s")
c("match-import", 'import "a/x" as m\nmatch 1:\n    case Int:\n        import x\n        print x::V()\nprint m::V()\n', "[init a/x][init x]s1")
c("trans-main-ax", 'import "a/x" as m\nimport u\nprint m::V(), u::G()\n', "[init a/x][init x]1s", files={**F3, "u.les": "import x\ndef G() -> String: x::V()\n"})
c("trans-u-first", 'import u\nimport "a/x" as x\nprint x::V(), u::G()\n', "[init x][init a/x]1s", files={**F3, "u.les": "import x\ndef G() -> String: x::V()\n"})
c("trans-inside", 'import u\nprint u::G()\n', "[init a/x][init x]1s", files={**F3, "u.les": 'import "a/x" as m\nimport x\ndef G() -> (Int, String): (m::V(), x::V())\n'.replace("(Int, String)", "String").replace("(m::V(), x::V())", 'm::V().String() + x::V()')})
c("trans-no-leak", 'import u\nprint x::V()\n', "ERR", files={**F3, "u.les": "import x\ndef G() -> String: x::V()\n"})
c("trans-once", 'import u\nimport w\nimport "./x" as x\nprint u::G(), w::G(), x::V()\n', "[init x]sss", files={**F3, "u.les": "import x\ndef G() -> String: x::V()\n", "w.les": 'import "a/../x" as q\ndef G() -> String: q::V()\n'})
c("trans-func", 'import u\nprint u::G()\nimport "a/x" as x\nprint u::G()\n', "[init x]s[init a/x]s", files={**F3, "u.les": "def G() -> String:\n    import x\n    x::V()\n"})
c("rel-from-module", 'import "a/m" as m\nprint m::G()\n', "[init x]s", files={**F3, "a/m.les": "import x\ndef G() -> String: x::V()\n"}, note="paths are relative to the main program in both")
# --- built-in modules
J = {"a/json.les": 'def V() -> Int: 1\n', "x.les": I, "a/x.les": A, "json.les": 'def V() -> Int: 7\n'}
c("json-after-ajson", 'import "a/json" as m\nimport json\nprint m::V(), json::Stringify([1])!\n', "1[1]", files=J)
c("json-before-ajson", 'import json\nimport "a/json" as m\nprint m::V(), json::Stringify([1])!\n', "1[1]", "ii", files=J, note="own name of a/json hides the built-in; rejected by the checker")
c("json-file-same-name", 'import json\nprint json::Stringify([1])!\n', "[1]", files=J)
c("json-dot-file", 'import "./json" as j\nprint j::V()\n', "7", files=J)
c("alias-json", 'import "a/x" as json\nimport json as j\nprint json::V(), j::Stringify([1])!\n', "[init a/x]1[1]", "ii", files=J, note="import json as j also binds json (path) again")
c("alias-json-only", 'import "a/x" as json\nprint json::V()\n', "[init a/x]1", files=J)
c("builtin-under-other", 'import math as json\nimport json as j\nprint j::Stringify([1])!\n', "[1]", files=J)
c("builtin-no-import", 'print json::Stringify([1])!\n', "[1]", files=J)
c("builtin-alias-func", 'import math as json\ndef f() -> String | Error:\n    import json\n    json::Stringify([1])\nprint f()\n', "[1]", files=J)
c("module-sees-builtin", 'import "a/x" as json\nimport u\nprint u::G(), json::V()\n', "[init a/x][1]1", files={**J, "u.les": "import json\ndef G() -> String | Error: json::Stringify([1])\n"})
# --- implicit own name / rebinding
c("implicit-own-name", 'import "a/x" as m\nprint x::V()\n', "[init a/x]1", "ii", note="works in both today")
c("ownname-hides-x", 'import x\nimport "a/x" as m\nn: String = x::V()\nprint n\n', "[init x][init a/x]s", "ii", note="checker rejects: own name of a/x replaces x")
c("ownname-hides-x-lazy", 'import x\nn: String = x::V()\nimport "a/x" as m\nprint n\n', "[init x][init a/x]s", "ii", note="n: String gets 1")
c("ownname-hides-x-closure", 'import x\ndef f() -> String: x::V()\nimport "a/x" as m\nn: String = f()\nprint n\n', "[init x][init a/x]s", "ii")
c("rebind-lazy", 'import x\nn: String = x::V()\nimport "a/x" as x\nprint n, x::V()\n', "[init x][init a/x]s1", "ii")
c("rebind-closure", 'import x\ndef f() -> String: x::V()\nimport "a/x" as x\nn: String = f()\nprint n, x::V()\n', "[init x][init a/x]s1", "ii")
c("rebind-alias", 'import "a/x" as m\nprint m::V()\nimport "b/x" as m\nprint m::V()\n', "[init a/x]1[init b/x]2.5", "ii")
c("shadow-after-use", 'import x\ndef f() -> String:\n    n: String = x::V()\n    import "a/x" as x\n    n\nprint f()\n', "[init x][init a/x]s", "ii")
c("var-same-name", 'import x\nx = 5\nprint x, x::V()\n', "[init x]5s", note="variables and modules are separate tables in both")
# --- types
TA = {"x.les": 'struct T:\n    P: Int\ndef Mk() -> T: T(P: 1)\n', "a/x.les": 'struct T:\n    P: String\ndef Mk() -> T: T(P: "q")\n'}
c("type-is", 'import "a/x" as m\nimport x\nv = x::Mk()\nw = m::Mk()\nprint v is x::T, v is m::T, w is x::T, w is m::T\n', "truefalsefalsetrue", files=TA)
c("type-annot", 'import "a/x" as m\nimport x\nv: x::T = x::T(P: 1)\nn: Int = v.P\nprint n\n', "1", files=TA)
c("type-match", 'import "a/x" as m\nimport x\ndef k(v: x::T | m::T):\n    match v:\n        case m::T:\n            "m"\n        case x::T:\n            "x"\nprint k(x::Mk()), k(m::Mk())\n', "xm", files=TA)
c("type-embed", 'import "a/x" as m\nimport x\nstruct C:\n    x::T\nc = C(P: 3)\nn: Int = c.P\nprint n\n', "3", files=TA)
c("type-same-two-aliases", 'import x as p\nimport "./x" as q\nv: q::T = p::Mk()\nprint v is q::T, v is p::T, p::Mk() is q::T\n', "truetruetrue", files=TA)
c("type-generic", 'import "a/g" as m\nimport g\nv = g::Box[Int](V: 1)\nprint v is g::Box[Int], v is m::Box[Int]\n', "truefalse", files={"g.les": "struct Box[T]:\n    V: T\n", "a/g.les": "struct Box[T]:\n    V: T\n"})
IF = {"i.les": 'interface Base:\n    def Foo(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n', "a/i.les": 'interface Base:\n    def Zed(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n'}
IM = 'struct S:\n    P: Int\n    def Foo(self) -> Int: 1\n    def Bar(self) -> Int: 2\n'
c("iface-embed", 'import "a/i" as m\nimport i\n' + IM + 'def g(v): (v is i::Sub, v is m::Sub)\na, b = g(S(P: 1))\nprint a, b\n', "truefalse", files=IF)
c("iface-embed-rev", 'import i\nimport "a/i" as m\n' + IM + 'def g(v): v is m::Sub\nprint g(S(P: 1))\n', "false", files=IF)
c("iface-embed-alias", 'import i as p\nimport "a/i" as i\n' + IM + 'def g(v): (v is p::Sub, v is i::Sub)\na, b = g(S(P: 1))\nprint a, b\n', "truefalse", files=IF, note="owner module of Sub is looked up by path 'i' in the user's scope")
c("iface-embed-func", 'import "a/i" as i\n' + IM + 'def g(v):\n    import "i" as p\n    v is p::Sub\nprint g(S(P: 1))\n', "true", files=IF)
IQ = {"b.les": 'interface Base:\n    def Foo(self): Int\n', "o/b.les": 'interface Base:\n    def Zed(self): Int\n', "u.les": 'import b\ninterface Sub:\n    b::Base\n    def Bar(self): Int\n'}
c("iface-embed-qualified", 'import u\n' + IM + 'def g(v): v is u::Sub\nprint g(S(P: 1))\n', "true", files=IQ, note="u's own import of b is not visible to main")
c("iface-embed-qualified-other", 'import u\nimport "o/b" as b\n' + IM + 'def g(v): v is u::Sub\nprint g(S(P: 1))\n', "true", files=IQ)
c("iface-embed-private", 'import u\n' + IM + 'def g(v): v is u::Sub\nprint g(S(P: 1))\n', "true", files={"u.les": 'interface base:\n    def Foo(self): Int\ninterface Sub:\n    base\n    def Bar(self): Int\n'})
c("func-type-used-outside", 'def f():\n    import x\n    x::Mk()\nv: x::T = f()\nprint v.P\n', "1", files=TA, note="annotation with a module imported only in the function: accepted and works today")
c("func-hides-builtin", 'def f() -> Int:\n    import "a/x" as json\n    json::V()\nprint f(), json::Stringify([1])!\n', "[init a/x]1[1]")
c("generic-local-shadow", 'import x\ndef id[T](v: T) -> T: v\ndef f():\n    import "a/x" as x\n    id[x::T](x::Mk()).P\nprint f(), id[x::T](x::Mk()).P\n', "q1", files=TA)
c("nested-func", 'import x\ndef f() -> String:\n    import "a/x" as x\n    def g() -> Int:\n        x::V()\n    def h() -> String:\n        import x\n        x::V()\n    g().Chr() + h()\nprint f().Len(), x::V()\n', "[init x][init a/x]2s")
# --- cycles and failures
c("cycle", 'import p\n', "ERR", files={"p.les": "import q\ndef V() -> Int: 1\n", "q.les": "import p\ndef V() -> Int: 1\n"})
c("cycle-spelling", 'import p\n', "ERR", files={"p.les": 'import "./p" as z\ndef V() -> Int: 1\n'})
c("missing", 'import "a/x" as m\nimport nox\n', "ERR")
c("missing-x-after-ax", 'import "a/x" as m\nimport x\nprint x::V()\n', "ERR", files={"a/x.les": A}, note="x.les does not exist")
c("case", 'import x\nimport "X" as k\nprint x::V(), k::V()\n', "[init x]s7", files={"x.les": I, "X.les": "def V() -> Int: 7\n"})
c("reexport-no", 'import u\nprint u::x::V()\n', "ERR", files={**F3, "u.les": "import x\n"})

def write():
    for k in CASES:
        d = os.path.join(HERE, k["name"])
        for p, s in k["files"].items():
            f = os.path.join(d, p); os.makedirs(os.path.dirname(f), exist_ok=True)
            open(f, "w").write(s)
        for l, t in k["links"].items():
            f = os.path.join(d, l)
            if not os.path.islink(f): os.symlink(t, f)
def run(les, k):
    m = os.path.join(HERE, k["name"], "main.les")
    e = lambda r: next((l for l in r.stderr.splitlines() if "Error" in l), "").replace(os.path.join(HERE, k["name"]) + "/", "")
    t = subprocess.run([les, "-t", m], capture_output=True, text=True, timeout=20)
    if t.returncode: return "TYPE: " + e(t)[12:110], "ERR"
    r = subprocess.run([les, m], capture_output=True, text=True, timeout=20)
    return "ok", ("ERR " + r.stdout + " " + e(r)[:110]) if r.returncode else r.stdout
if __name__ == "__main__":
    write()
    if sys.argv[1:2] == ["run"]:
        for k in CASES:
            for les in sys.argv[2:]:
                t, o = run(les, k); ok = o == k["want"] or (k["want"] == "ERR" and o.startswith("ERR"))
                print(f"{'ok ' if ok else 'BAD'} {k['cls']:3} {k['name']:24} {os.path.basename(les):9} want={k['want']!r} types={t} out={o!r}")
