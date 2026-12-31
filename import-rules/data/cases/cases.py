#!/usr/bin/env python3
"""Judgement examples.
usage: cases.py write                       write the sources next to this file
       cases.py run DIR > results.jsonl     DIR holds les-base les-trial api-base api-trial f2check
Fields a/b are PREDICTIONS of the two proposed rules: a value printed, or "!rule" for a static diagnosis.
"runs" of base (9b3e68a) and trial (b8cd5b7) are measured."""
import json, os, shutil, subprocess, sys, tempfile
HERE = os.path.dirname(os.path.abspath(__file__))
X = 'print "[x]"\ndef V() -> String: "s"\n'
A = 'print "[a/x]"\ndef V() -> Int: 1\n'
P = 'print "[p]"\ndef V() -> String: "p"\n'
Q = 'print "[q]"\ndef V() -> String: "q"\n'
F = {"x.les": X, "a/x.les": A, "p/x.les": P, "q/x.les": Q}
C = []
def c(id, main, a, b=None, files=None, links=None, stdin="", note="", inputs=None, api=None, extra=None, t=None):
    """inputs: several inputs of one Evaluator (Go API only). api: extra flags of apirun."""
    f = dict(F if files is None else files); f.update(extra or {})
    if inputs is None: f["main.les"] = main; inputs = ["main.les"]; cli = api is None
    else: f.update(inputs); inputs = list(inputs); cli = False
    C.append(dict(id=id, files=f, links=links or {}, inputs=inputs, cli=cli, api=api or [], stdin=stdin, a=a, b=a if b is None else b, t=t, note=note))

# ---- 1 placement and initialization order
AB = {"a.les": 'print "[a]"\ndef V() -> Int: 1\n', "b.les": 'print "[b]"\ndef V() -> Int: 2\n'}
c("order-interleaved", 'import a\nprint a::V()\nimport b\nprint b::V()\n', "[a]1[b]2", "!position", AB)
c("order-moved", 'import a\nimport b\nprint a::V()\nprint b::V()\n', "[a][b]12", files=AB, note="order-interleaved after moving import b up: other output")
G = {"a.les": 'def V() -> Int: 1\n', "b.les": 'L = gets()!\ndef V(): L\n'}
c("input-interleaved", 'import a\nn = gets()!\nimport b\nprint "main=", n, " b=", b::V()\n', "main=one b=two", "!position", G, stdin="one\ntwo\n")
c("input-moved", 'import a\nimport b\nn = gets()!\nprint "main=", n, " b=", b::V()\n', "main=two b=one", files=G, stdin="one\ntwo\n")
c("exit-before-import", 'import a\nif a::V() == 1:\n    exit(0)\nimport b\nprint b::V()\n', "[a]", "!position", AB)
c("exit-moved", 'import a\nimport b\nif a::V() == 1:\n    exit(0)\nprint b::V()\n', "[a][b]", files=AB)
c("decl-comment-blank", '# c\nmodule m\n\n# c\nimport a\n\n# c\nimport b\nprint a::V(), b::V()\n', "[a][b]12", files=AB)
c("semicolons", 'import a; print a::V(); import b; print b::V()\n', "[a]1[b]2", "!position", AB)
c("semicolons-head", 'import a; import b; print a::V(), b::V()\n', "[a][b]12", files=AB)
c("explicit-indent", 'if true: +; import a; print a::V();;\n', "!block", files=AB)
c("string-statement-first", '"doc"\nimport a\nprint a::V()\n', "[a]1", "!position", AB)
c("struct-first", 'struct S:\n    P: Int\nimport a\nprint a::V()\n', "[a]1", "!position", AB)
# ---- 2 use before import
c("early-top", 'print b::V()\nimport b\n', "!early", files=AB, note="b also reports the position")
c("early-func", 'def f(): b::V()\nimport b\nprint f()\n', "!early", files=AB)
c("early-builtin", 'print json::Stringify([1])!\nimport "a/json"\nprint json::V()\n', "!conflict", files={"a/json.les": 'def V() -> Int: 1\n'})
c("early-builtin-func", 'def f(): json::Stringify([1])!\nimport "a/json"\nprint f()\n', "!conflict", files={"a/json.les": 'def Stringify(v): "mine"\n'})
c("builtin-mid", 'n = 1\nprint math::Abs(-n)\nimport math\nprint math::Abs(-n)\n', "11", "!position", files={}, note="same module before and after")
# ---- 3 one name, two modules
c("issue65-func", 'import x\ndef f() -> String: x::V()\nimport "a/x" as x\nn: String = f()\nprint n\n', "!conflict")
c("issue65-thunk", 'import x\np = (x::V(), 0)\nimport "a/x" as x\ns: String = p[0]\nprint s\n', "!conflict")
c("same-type-func", 'import "p/x" as db\ndef f() -> String: db::V()\nimport "q/x" as db\nprint f()\n', "!conflict", note="no type can tell")
c("same-type-thunk", 'import "p/x" as db\nn: String = db::V()\nimport "q/x" as db\nprint n\n', "!conflict")
c("same-type-forced", 'import "p/x" as db\nprint db::V()\nimport "q/x" as db\nprint db::V()\n', "!conflict", note="works today")
c("same-type-tail", 'import "p/x"\nn: String = x::V()\nimport "q/x"\nprint n\n', "!conflict")
c("same-type-migrated", 'import "p/x" as p\nimport "q/x" as q\ndef f() -> String: p::V()\nprint f(), q::V()\n', "[p][q]pq")
T = {"x.les": 'struct T:\n    P: Int\ndef Mk() -> T: T(P: 1)\n', "a/x.les": 'struct T:\n    P: String\ndef Mk() -> T: T(P: "q")\n'}
c("annot-rebind", 'import x\ndef f(v: x::T) -> Int: v.P\nw = x::Mk()\nimport "a/x" as x\nprint f(w)\n', "!conflict", files=T)
c("is-rebind", 'import x\ndef f(v): v is x::T\nw = x::Mk()\nimport "a/x" as x\nprint f(w)\n', "!conflict", files=T)
c("embed-rebind", 'import x\nstruct C:\n    x::T\nimport "a/x" as x\nc = C(P: 3)\nn: Int = c.P\nprint n\n', "!conflict", files=T)
c("default-rebind", 'import x\ndef f(v: String = x::V()) -> String: v\nimport "a/x" as x\ns: String = f()\nprint s\n', "!conflict")
c("generic-rebind", 'import x\ndef id[U](v: U) -> U: v\ndef f(): id[x::T](x::Mk()).P\nimport "a/x" as x\nprint f()\n', "!conflict", files=T)
c("iface-sig-rebind", 'import x\ninterface I:\n    def Get(self): x::T\nstruct S:\n    P: Int\n    def Get(self) -> x::T: x::Mk()\nv = S(P: 1)\nr = v is I\nimport "a/x" as x\nprint r\n', "!conflict", files=T)
c("same-module-again", 'import x\nprint x::V()\nimport x\nimport x as k\nprint k::V()\n', "[x]ss", "!position")
c("same-file-spellings", 'import x\nimport "./x"\nimport "a/../x" as x\nprint x::V()\n', "[x]s")
c("same-file-symlink", 'import x\nimport "l/x"\nprint x::V()\n', "[x]s", links={"l/x.les": "../x.les"})
# ---- 4 issue #64 and limitations 1..6
c("i64-ax-x", 'import "a/x" as m\nimport "x" as k\nprint m::V(), " ", k::V()\n', "[a/x][x]1 s")
c("i64-x-ax", 'import "x" as k\nimport "a/x" as m\nprint m::V(), " ", k::V()\n', "[x][a/x]1 s")
c("i64-lazy-alias", 'import x\nn: String = x::V()\nimport "a/x" as m\nprint n\n', "[x][a/x]s", "!position")
c("review-dead-branch", 'if false:\n    import x\nimport "a/x"\nn: String = x::V()\nprint n\n', "!block")
c("limit1", 'import "a/x" as x\nn: Int = x::V()\nimport x\nprint n\n', "!conflict")
c("limit2-false", 'if false:\n    import x\nelse:\n    import "a/x"\nn: Int = x::V()\nprint n\n', "!block")
c("limit2-true", 'if true:\n    import x\nelse:\n    import "a/x"\nn: Int = x::V()\nprint n\n', "!block")
c("limit3-loop", 'i = 0\nfor i < 2:\n    if i == 0:\n        import x\n    else:\n        import "a/x"\n        n: Int = x::V()\n        print n\n    i = i + 1\n', "!block")
c("limit4-outside", 'def f() -> Int:\n    import "a/x" as m\n    m::V()\nprint f(), m::V()\n', "!block")
c("limit4-embed", 'def f() -> Int:\n    import x\n    1\nprint f()\nimport "a/x" as m\nstruct C:\n    x::T\nprint C(P: "z").P\n', "!block", files=T)
IF = {"i.les": 'interface Base:\n    def Foo(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n', "o/i.les": 'interface Base:\n    def Zed(self): Int\ninterface Sub:\n    Base\n    def Bar(self): Int\n'}
S = 'struct S:\n    P: Int\n    def Foo(self) -> Int: 1\n    def Bar(self) -> Int: 2\n'
c("limit5-is", 'import "o/i"\n' + S + 'def f(v): v is i::Sub\nimport i\nprint f(S(P: 1))\n', "!conflict", files=IF)
c("limit5-migrated", 'import "o/i" as oi\nimport i\n' + S + 'def f(v): v is oi::Sub\nprint f(S(P: 1)), S(P: 1) is i::Sub\n', "falsetrue", files=IF)
# ---- 5 blocks
c("func-import", 'print "start "\ndef f() -> String:\n    import x\n    x::V()\nprint f(), f()\n', "!block")
c("func-moved", 'import x\nprint "start "\ndef f() -> String: x::V()\nprint f(), f()\n', "[x]start ss")
c("func-shadow", 'import x\ndef f() -> String:\n    n: String = x::V()\n    import "a/x" as x\n    n\nprint f()\n', "!block")
c("lambda-import", 'import x\ng = ||:\n    import "a/x" as x\n    x::V()\nn: String = x::V()\nprint n, g()\n', "!block")
c("method-import", 'struct Q:\n    P: Int\n    def F(self) -> Int:\n        import "a/x" as m\n        m::V()\nprint Q(P: 1).F()\n', "!block")
c("match-import", 'match 1:\n    case Int:\n        import x\n        print x::V()\n    case _:\n        print "no"\n', "!block")
c("choose-init", 'debug = false\nif debug:\n    import x as db\nelse:\n    import "p/x" as db\nprint db::V()\n', "!block", note="only the chosen module is initialized today")
c("choose-moved", 'import x as real\nimport "p/x" as fake\ndebug = false\nV = debug ? real::V : fake::V\nprint V()\n', "[x][p]p", note="both initialized")
c("uninitialized-branch", 'if false:\n    import x\nprint x::V()\n', "!block", note="one name, one module, still not initialized: what f1 leaves open")
c("missing-in-dead-branch", 'if false:\n    import nox\nprint "ok"\n', "!block", note="a missing file is already a type error")
c("cycle-in-func", 'import u\nprint u::G()\n', "!block", files={"u.les": 'def G() -> Int:\n    import w\n    w::H()\n', "w.les": 'import u\ndef H() -> Int: 3\n'}, note="a cycle through a function import")
c("block-in-module", 'print "start "\nimport u\nprint "end"\n', "!block", extra={"u.les": 'def G() -> String:\n    import x\n    x::V()\n'}, note="the diagnosis is about u.les")
# ---- 6 names: declared, tail, built-in
D = {"a/y.les": 'def V() -> Int: 1\n', "q.les": 'module y\ndef V() -> String: "q"\n', "o/q.les": 'module y\ndef V() -> String: "oq"\n'}
c("declared-tail-used", 'import q\nprint q::V()\n', "q", t="q", files=D)
c("declared-name-used", 'import q\nprint y::V()\n', "q", t="!declared", files=D, note="works today")
c("declared-path-tail", 'import "o/q"\nprint q::V()\n', "!unknown", t="oq", files=D, note="a type error today")
c("declared-path-decl", 'import "o/q"\nprint y::V()\n', "oq", t="!declared", files=D, note="works today")
c("declared-no-clash", 'import "a/y"\nimport q\nn: Int = y::V()\nprint n, q::V()\n', "!conflict", t="1q", files=D)
c("declared-alias", 'import "a/y"\nimport q as m\nn: Int = y::V()\nprint n, m::V()\n', "1q", t="1q", files=D)
c("declared-not-ident", 'import "my-mod"\nprint my_mod::V()\n', "5", t="!declared", files={"my-mod.les": 'module my_mod\ndef V() -> Int: 5\n'})
c("tail-clash", 'import x\nimport "a/x"\nn: Int = x::V()\nprint n\n', "!conflict", note="the last one wins today")
c("tail-not-ident", 'import "my-mod"\nimport "d/module"\nprint "ok"\n', "[m][d]ok", files={"my-mod.les": 'print "[m]"\n', "d/module.les": 'print "[d]"\n'})
c("as-hides-tail", 'import "a/x" as m\nprint x::V()\n', "!unknown", note="works today")
J = {"a/json.les": 'def V() -> Int: 1\n', "json.les": 'def V() -> Int: 7\n'}
c("json-file-ignored", 'import json\nprint json::Stringify([1])!\n', "[1]", files=J, note="json.les in the same directory is never used")
c("json-dot", 'import "./json"\nprint json::V()\n', "7", files=J)
c("json-shadow", 'import "a/json"\nprint json::V()\n', "1", files=J)
c("json-both", 'import json\nimport "a/json"\nprint json::V()\n', "!conflict", files=J)
c("json-alias-both", 'import "a/json" as m\nimport json\nprint m::V(), json::Stringify([1])!\n', "1[1]", files=J)
c("json-as", 'import json\nimport "a/json" as m\nprint m::V(), json::Stringify([1])!\n', "1[1]", files=J)
c("alias-over-builtin", 'import "a/json" as math\nimport math as mm\nprint math::V(), mm::Abs(-3)\n', "13", files=J)
c("alias-over-io", 'import "a/x" as io\nimport bufio\nr = bufio::Reader(Stdin)\nprint r.ReadLine()!, io::V()\n', "[a/x]hi1", stdin="hi\n", note="bufio looks up the name io in the main program")
c("silent-builtin", 'import "a/json" as m\nprint json::Stringify([1])!\n', "[1]", files={"a/json.les": 'def Stringify(v): "mine"\n'}, note="SILENT change: today json is a/json even with as")
c("silent-as-tail", 'import "p/x"\nimport "q/x" as m\nprint x::V()\n', "[p][q]p", note="SILENT change: today x is q/x")
c("silent-declared", 'import "a/y"\nimport q\nprint y::V()\n', "!conflict", t="1", files=D, note="SILENT with the tail rule change: today y is q.les, which declares module y")
c("var-same-name", 'import x\nx = 5\nprint x, x::V()\n', "[x]5s")
# ---- 7 paths, cycles, several files
c("cycle", 'import u\n', "!cycle", files={"u.les": "import w\n", "w.les": "import u\n"})
c("cycle-spelling", 'import u\n', "!cycle", files={"u.les": 'import "./u" as z\n'})
c("main-imported", 'import u\nprint "main "\n', "!cycle", files={"u.les": 'import main\n'})
c("other-file-same-name", 'import x\nimport u\nprint x::V(), u::G()\n', "[x][a/x]s1", extra={"u.les": 'import "a/x"\ndef G() -> Int: x::V()\n'})
c("path-from-main", 'import "a/m" as m\nprint m::G()\n', "[x]s", extra={"a/m.les": 'import x\ndef G() -> String: x::V()\n'}, note="a/m.les imports x.les of the main directory, not a/x.les")
c("hardlink-like-copy", 'import "p/x" as m\nimport "c/x" as k\nprint m::V(), k::V()\n', "[p][p]pp", extra={"c/x.les": P}, note="same text, two files: two modules")
# ---- 8 names of one file resolved in the scope of another (#43, #44)
c("i43-init-default", 'import m\nimport x\nb = m::Box()\nn: Int = b.v\nprint n\n', "[a/x][x]1", extra={"m.les": 'import "a/x"\nstruct Box:\n    v: Int\n    def init(self, v: Int = x::V()):\n        self.v = v\n'}, note="prediction needs the fix of #43; with the import rule alone it stays s")
c("i43-func-default", 'import m\nimport x\nn: Int = m::F()\nprint n\n', "[a/x][x]1", extra={"m.les": 'import "a/x"\ndef F(v: Int = x::V()) -> Int: v\n'})
c("i44-iface-sig", 'import m\nimport x\nprint m::Make() is m::I\n', "true", files={**T, "m.les": 'import "a/x"\ninterface I:\n    def Get(self): x::T\nstruct S:\n    P: Int\n    def Get(self) -> x::T: x::Mk()\ndef Make(): S(P: 1)\n'}, note="prediction needs the fix of #44")
c("iface-embed-qualified", 'import u\nimport "o/b"\n' + S + 'def g(v): v is u::Sub\nprint g(S(P: 1))\n', "true", files={"b.les": 'interface Base:\n    def Foo(self): Int\n', "o/b.les": 'interface Base:\n    def Zed(self): Int\n', "u.les": 'import b\ninterface Sub:\n    b::Base\n    def Bar(self): Int\n'}, note="#64: embedded name must be resolved in u.les")
def cross(id, body, use, want, note=""):
    c("cross-" + id, 'import m\nimport x\n' + use, want, files={**T, "m.les": 'import "a/x"\n' + body}, note=note)
cross("is", 'def F(v): v is x::T\ndef Mk(): x::Mk()\n', 'print m::F(m::Mk()), m::F(x::Mk())\n', "truefalse")
cross("match", 'def F(v):\n    match v:\n        case x::T:\n            "mine"\n        case _:\n            "other"\ndef Mk(): x::Mk()\n', 'print m::F(m::Mk()), " ", m::F(x::Mk())\n', "mine other")
cross("embed", 'struct C:\n    x::T\n', 'print m::C(P: "z").P\n', "z")
cross("field-default", 'struct C:\n    v: String = x::Mk().P\n', 'n: String = m::C().v\nprint n\n', "q")
cross("init-default", 'struct C:\n    v: String\n    def init(self, v: String = x::Mk().P):\n        self.v = v\n', 'n: String = m::C().v\nprint n\n', "q", "prediction needs the fix of #43")
cross("typearg", 'def id[U](v: U) -> U: v\ndef F(): id[x::T](x::Mk())\n', 'print m::F().P\n', "q")
cross("generic-is", 'struct Box[U]:\n    V: U\ndef F(v): v is Box[x::T]\ndef Mk(): Box[x::T](V: x::Mk())\n', 'print m::F(m::Mk())\n', "true")
cross("iface-param", 'interface I:\n    def Put(self, v: x::T): Int\nstruct S:\n    P: Int\n    def Put(self, v: x::T) -> Int: 1\ndef Make(): S(P: 1)\n', 'print m::Make() is m::I\n', "true", "prediction needs the fix of #44")
cross("iface-constraint", 'interface I:\n    def Get(self): x::T\nstruct S:\n    P: Int\n    def Get(self) -> x::T: x::Mk()\ndef F[U: I](v: U) -> String: v.Get().P\ndef Make(): S(P: 1)\n', 'print m::F(m::Make())\n', "q")
cross("thunk", 'V = (x::Mk().P, 0)\n', 'print m::V[0]\n', "q")
# ---- 8b module registered from Go (visible to modules only through the public API)
H = {"a/h.les": 'def V(): 1\n'}
def host(id, body, a, b=None, note=""):
    c("host-" + id, 'import m\nprint m::G()\n', a, b, files={**H, "m.les": body}, api=["-host"], note=note)
host("no-import", 'def G(): host::V\n', "host", note="usable without import, like built-ins")
host("import", 'import host\ndef G(): host::V\n', "host")
host("both", 'import host\nimport "a/h" as host\ndef G(): host::V\n', "!conflict")
host("alias-then-import", 'import "a/h" as host\nimport host as k\ndef G(): k::V\n', "host", note="today k is a/h")
host("use-then-alias", 'def G(): host::V\nimport "a/h" as host\n', "!conflict")
# ---- 8c the file that was checked is not the file that runs
W = 'fs::WriteFile("g.les", "def V() -> String: \\"zz\\"\\n")!\n'
I1 = {"g.les": 'def V() -> Int: 1\n'}
c("version-chdir", 'import os\nos::Chdir("d")!\nimport g\nn: Int = g::V()\nprint n\n', "1", "!position", files={**I1, "d/g.les": 'def V() -> String: "zz"\n'})
c("version-chdir-init", 'import a\nimport g\nn: Int = g::V()\nprint n\n', "1", files={**I1, "d/g.les": 'def V() -> String: "zz"\n', "a.les": 'import os\nos::Chdir("d")!\n'})
c("version-write", 'import fs\n' + W + 'import g\nn: Int = g::V()\nprint n\n', "!version", "!position", files=I1)
c("version-write-init", 'import a\nimport g\nn: Int = g::V()\nprint n\n', "!version", files={**I1, "a.les": 'import fs\n' + W})
c("write-new", 'import fs\n' + W + 'import g\nprint g::V()\n', "!missing", "!position", files={}, note="without type checking the names are checked when the import runs: zz as today")
# ---- 9 several inputs of one Evaluator (Go API without type checking)
R2 = 'import "b/x"\nprint f()\n'
for n in (0, 6):
    c(f"session-review-{n}", None, "!conflict", inputs={"1.les": 'import "a/x"\ndef f(): x::V\n', "2.les": "\n" * n + R2}, files={}, api=["-loader", "path"])
c("session-same-again", None, "[x]ss", inputs={"1.les": 'import x\nprint x::V()\n', "2.les": 'import x\nprint x::V()\n'})
c("session-new-module", None, "[a]1[b]2", inputs={"1.les": 'import a\nprint a::V()\n', "2.les": 'import b\nprint b::V()\n'}, files=AB, note="b: accepted only if 'leading' is judged per input")
c("session-mid", None, "[a]1[b]2", "!position", inputs={"1.les": 'import a\n', "2.les": 'print a::V()\nimport b\nprint b::V()\n'}, files=AB)
c("session-forward", None, "[b]2", inputs={"1.les": 'def f(): b::V()\n', "2.les": 'import b\nprint f()\n'}, files=AB, note="unresolved in input 1: rejected by the type checker, accepted without it as today")
c("session-builtin-flip", None, "!conflict", inputs={"1.les": 'def f(): json::Stringify([1])!\n', "2.les": 'import "a/json"\nprint f()\n'}, files={"a/json.les": 'def Stringify(v): "mine"\n'})
c("session-independent", None, "!conflict", inputs={"1.les": 'import "p/x" as db\nprint db::V()\n', "2.les": 'import "q/x" as db\nprint db::V()\n'}, note="two unrelated scripts on one Evaluator: right today")
c("session-fail-after-import", None, "!conflict", inputs={"1.les": 'import "p/x" as db\nprint 1 / 0\n', "2.les": 'import "q/x" as db\nprint db::V()\n'})
c("session-fail-same-again", None, "[p]<input 1 error>p", inputs={"1.les": 'import "p/x" as db\nprint 1 / 0\n', "2.les": 'import "p/x" as db\nprint db::V()\n'})
c("session-fail-builtin", None, "!conflict", inputs={"1.les": 'print 1 / 0, json::Stringify([1])!\n', "2.les": 'import "a/json"\nprint json::V()\n'}, files={"a/json.les": 'def V() -> Int: 1\n'})
c("session-failed-import", None, "<input 1 error>[x]s", inputs={"1.les": 'import "nox" as m\n', "2.les": 'import x as m\nprint m::V()\n'}, note="a failed import introduces no name")
# ---- 10 custom loader
c("loader-calls", 'import x\nimport x as y\nprint x::V, y::V\n', "xx", files={}, api=["-loader", "path"])
c("loader-spelling", 'import x\nimport "./x"\nprint x::V\n', "!conflict", files={}, api=["-loader", "path"], note="identity unknown: different path strings count as different")
c("loader-spelling-as", 'import x\nimport "./x" as y\nprint x::V, y::V\n', "x./x", files={}, api=["-loader", "path"])
c("loader-tail", 'import "p/foo" as m\nimport foo\nprint m::V, " ", foo::V\n', "p/foo foo", files={}, api=["-loader", "path"], note="today foo is never loaded")

def write():
    for k in C:
        d = os.path.join(HERE, k["id"])
        for p, s in k["files"].items():
            f = os.path.join(d, p); os.makedirs(os.path.dirname(f), exist_ok=True); open(f, "w").write(s)
        for l, t in k["links"].items():
            f = os.path.join(d, l); os.makedirs(os.path.dirname(f), exist_ok=True)
            if not os.path.islink(f): os.symlink(t, f)
def fresh(k):
    """Some programs write files: every run gets its own copy."""
    d = os.path.join(tempfile.mkdtemp(prefix="les-case-"), k["id"]); shutil.copytree(os.path.join(HERE, k["id"]), d, symlinks=True); return d
def sh(cmd, k):
    r = subprocess.run(["timeout", "-k", "5", "20"] + cmd, cwd=fresh(k), input=k["stdin"], capture_output=True, text=True)
    err = [l for l in r.stderr.splitlines() if "Warning" not in l]
    return dict(code=r.returncode, out=r.stdout, err=" / ".join(err))
def run(b):
    b = os.path.abspath(b)
    for k in C:
        r = {x: k[x] for x in ("id", "a", "b", "t", "note", "inputs")}
        for v in ("base", "trial"):
            if k["cli"]:
                r[v + "-t"] = sh([f"{b}/les-{v}", "-t", "main.les"], k); r[v] = sh([f"{b}/les-{v}", "main.les"], k)
            r[v + "-api"] = sh([f"{b}/api-{v}"] + k["api"] + k["inputs"], k)
        f = subprocess.run([f"{b}/f2check"] + (["-session"] if len(k["inputs"]) > 1 else []) + (["-pathids"] if "path" in k["api"] else []) + (["-host"] if "-host" in k["api"] else []) + k["inputs"], cwd=os.path.join(HERE, k["id"]), capture_output=True, text=True)
        r["check"] = f.stdout.splitlines()
        if k["t"]:
            f = subprocess.run([f"{b}/f2check", "-names", "tail"] + k["inputs"], cwd=os.path.join(HERE, k["id"]), capture_output=True, text=True)
            r["check_tail"] = f.stdout.splitlines()
        print(json.dumps(r, ensure_ascii=False))
if __name__ == "__main__":
    write()
    if sys.argv[1] == "run": run(sys.argv[2])
