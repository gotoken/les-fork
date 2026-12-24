package eval

import (
	"os"
	"path/filepath"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

// Experiment only: after re-specialization, the short name, the qualified name
// and Embedded must reach the same instance.
func TestEmbedExperimentAliases(t *testing.T) {
	const src = `
import "lib"
struct Outer[T]:
    lib::Inner[T]
    w: T
struct Init[T]:
    lib::Inner[T]
    w: T
    def init(x: lib::Inner[T], w: T):
        self.Inner = x
        self.w = w
i = lib::Inner(v: 1)
plain = Outer(Inner: i, w: "s")
viaInit = Init(i, "s")
auto = Outer(w: "s")
base = Outer(w: 1)
copied = Outer(base, w: 2)
replaced = Outer(base, Inner: i)
`
	const lib = `
module lib

struct Inner[T]:
    v: T
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lib.les"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	defer func(old string) { EmbedMode = old }(EmbedMode)
	for _, mode := range []string{"", "a", "akeep", "b", "bstrict"} {
		EmbedMode = mode
		ev := NewEvaluator()
		ev.SetFileModuleLoader(NewFileModuleLoader(dir))
		if _, err := ev.EvalProgram(parser.NewParser(lexer.NewLexer(src)).ParseProgram()); err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
		get := func(name string) *StructInstance {
			v, ok := ev.globalEnv.Get(name)
			if !ok {
				t.Fatalf("mode %q: missing %s", mode, name)
			}
			return Force(v).(*StructInstance)
		}
		orig := get("i")
		for _, name := range []string{"plain", "viaInit", "auto", "base", "copied", "replaced"} {
			o := get(name)
			emb := o.Embedded["lib::Inner"]
			for _, k := range []string{"Inner", "lib::Inner"} {
				got, _ := Force(o.Fields[k]).(*StructInstance)
				if got != emb {
					t.Errorf("mode %q %s: Fields[%q]=%p, Embedded=%p", mode, name, k, got, emb)
				}
			}
			t.Logf("mode %q %s: Embedded.TypeArgs=%v sameAsI=%v i.TypeArgs=%v", mode, name, emb.TypeArgs, emb == orig, orig.TypeArgs)
		}
	}
}
