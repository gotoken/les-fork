#!/usr/bin/env python3
"""cases/gen.py with expectations for the confirmed name rules, plus cases for them.
usage: gen-c.py LES..."""
import os, sys
here = os.path.dirname(os.path.abspath(__file__))
src = open(os.path.join(here, 'cases/gen.py')).read()
src = src.replace('HERE = os.path.dirname(os.path.abspath(__file__))', 'HERE = "/tmp/cases64c"')
g = {"__name__": "gen"}
exec(compile(src.split('if __name__ == "__main__":')[0], "gen", "exec"), g)
# The name is used after "as": now an error.
over = {"implicit-own-name": "ERR", "symlink": "ERR"}
for k in g["CASES"]:
    k["want"] = over.get(k["name"], k["want"])
c, J, F3 = g["c"], g["J"], g["F3"]
c("noalias-x-ax", 'import x\nimport "a/x"\nn: String = x::V()\nprint n\n', "[init x][init a/x]s")
c("noalias-x-ax-func", 'import "a/x"\ndef f() -> String:\n    import x\n    x::V()\nn: Int = x::V()\nprint f(), n\n', "[init a/x][init x]s1")
c("path-name-over-builtin", 'import "a/json"\nprint json::V()\n', "1", files=J)
c("ajson-then-json", 'import "a/json"\nimport json\nprint json::Stringify([1])!\n', "[1]", files=J)
c("json-then-ajson", 'import json\nimport "a/json"\nprint json::Stringify([1])!\n', "[1]", files=J)
os.makedirs("/tmp/cases64c", exist_ok=True)
g["write"]()
for les in sys.argv[1:]:
    n = 0
    for k in g["CASES"]:
        t, o = g["run"](les, k)
        if not (o == k["want"] or (k["want"] == "ERR" and o.startswith("ERR"))):
            n += 1
            if les == sys.argv[1]:
                print(f"BAD {k['cls']:3} {k['name']:24} want={k['want']!r} types={t} out={o!r}")
    print(les, len(g["CASES"]), "cases, bad", n)
