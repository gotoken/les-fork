package eval

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// A StructInstance built by Go code can lack either map and still be the base
// of a copy-update.
func TestCopyUpdateOfInstanceWithoutMaps(t *testing.T) {
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	run := func(code string) {
		t.Helper()
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("parse errors: %v", p.Errors())
		}
		if _, err := ev.EvalProgram(prog); err != nil {
			t.Fatalf("run failed: %v", err)
		}
	}
	run(`struct C:
    v: Int = 1
struct D:
    C
    z: Int = 4
d = D()
print d.z`)
	v, ok := ev.globalEnv.Get("d")
	if !ok {
		t.Fatal("missing d")
	}
	def := Force(v).(*StructInstance).Def
	ev.globalEnv.Set("noFields", &StructInstance{Def: def})
	ev.globalEnv.Set("noEmbedded", &StructInstance{Def: def, Fields: map[string]Value{"z": NewIntValue(4)}})
	out.Reset()
	run(`a = D(noFields, C: C(v: 5))
b = D(noFields, z: 7)
c = D(noEmbedded, C: C(v: 6))
e = D(noEmbedded, z: 8)
print a.v, b.z, c.v, c.z, e.z`)
	if got := out.String(); got != "57648" {
		t.Fatalf("unexpected output %q", got)
	}
}
