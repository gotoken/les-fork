package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/elab"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typerep"
	"les/pkg/types"
)

func TestTypeInfoAcrossModules(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"left": `module left
struct Item:
    val: Int
`,
		"right": `module right
struct Item:
    val: Int
`,
		"boxes": `module boxes
struct Box[T]:
    val: T
    def Again() -> Box[T]:
        Box(val: val)
def Wrap[T](x: T) -> Box[T]:
    Box(val: x)
def Delay[T](x: T) -> () -> Box[T]:
    ||: Box(val: x)
def DelayExplicit[T](x: T) -> () -> Box[T]:
    ||: Box[T](val: x)
`,
		"relay": `module relay
import boxes as bx
def Relay[T](x: T) -> bx::Box[T]:
    bx::Wrap(x)
`,
		"maker": `module maker
import left as private_name
import boxes as bx
def Make() -> bx::Box[private_name::Item]:
    bx::Wrap[private_name::Item](private_name::Item(val: 8))
`,
	}
	for name, code := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".les"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	code := `import left
import left as alias_left
import right
import boxes
import relay
import maker
struct Item:
    val: Int
def effect() -> Int:
    print "forced"
    42
x = left::Item(val: effect())
y = alias_left::Item(val: 3)
z = right::Item(val: 4)
m = Item(val: 5)
a = relay::Relay(x)
b = boxes::Wrap(y)
c = boxes::Wrap(z)
d = boxes::Wrap(m)
e = boxes::Wrap[left::Item](y)
f = maker::Make()
g = a.Again()
later = boxes::Delay(x)
later2 = boxes::Delay(z)
h = later()
i = later2()
j = boxes::Box(val: y)
k = boxes::Wrap(a)
later3 = boxes::DelayExplicit(z)
l = later3()
`
	filename := filepath.Join(dir, "main.les")
	p := parser.NewParser(lexer.NewLexer(code))
	p.SetFilename(filename)
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	cat := elab.NewCatalog()
	tl := types.NewFileModuleLoader(dir)
	tl.SetInferenceObserver(cat.RegisterModule)
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.SetModuleLoader(tl.Load)
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	info := cat.Elaborate(filename, []byte(code), inf)
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	ev.SetInferencer(inf)
	ev.SetElaboration(info)
	vl := NewFileModuleLoader(dir)
	vl.SetTypeCatalog(cat)
	ev.SetFileModuleLoader(vl)
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatal(err)
	}
	value := func(name string) *StructInstance {
		t.Helper()
		v, ok := ev.globalEnv.Get(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		// The thunk's static evidence belongs to the caller's independently parsed AST.
		s, ok := Force(v).(*StructInstance)
		if !ok {
			t.Fatalf("%s not struct", name)
		}
		actual := s.typeRep()
		if !actual.Known() {
			t.Errorf("%s: runtime identity unavailable: args=%#v", name, s.typeArgsRep)
		}
		if th, ok := v.(*Thunk); ok {
			if !typerep.Identical(th.staticRep, actual) {
				t.Errorf("%s: static/runtime identity mismatch (static=%#v, runtime=%#v)", name, th.staticRep, actual)
			}
		} else {
			t.Errorf("%s: not a thunk", name)
		}
		return s
	}
	x, y, z, m := value("x"), value("y"), value("z"), value("m")
	if !typerep.Identical(x.typeRep(), y.typeRep()) || typerep.Identical(x.typeRep(), z.typeRep()) || typerep.Identical(x.typeRep(), m.typeRep()) || typerep.Identical(z.typeRep(), m.typeRep()) {
		t.Error("alias or same-name declaration identity")
	}
	for _, tc := range []struct {
		name string
		want typerep.Rep
	}{{"a", x.typeRep()}, {"b", x.typeRep()}, {"c", z.typeRep()}, {"d", m.typeRep()}, {"e", x.typeRep()}, {"f", x.typeRep()}, {"g", x.typeRep()}, {"h", x.typeRep()}, {"i", z.typeRep()}, {"j", x.typeRep()}, {"k", value("a").typeRep()}, {"l", z.typeRep()}} {
		t.Run(tc.name, func(t *testing.T) {
			s := value(tc.name)
			if len(s.typeArgsRep) != 1 || !typerep.Identical(s.typeArgsRep[0], tc.want) {
				t.Errorf("incorrect argument identity: %#v", s.typeArgsRep)
			}
		})
	}
	if out.Len() != 0 {
		t.Fatalf("metadata forced payload: %q", out.String())
	}
	Force(x.Fields["val"])
	if strings.TrimSpace(out.String()) != "forced" {
		t.Fatalf("payload demand: %q", out.String())
	}
}

// Failed inference is still ignored by the legacy module evaluator, but the
// trial must not label a partial snapshot as a successfully checked module.
func TestTypeInfoUncheckedModule(t *testing.T) {
	dir := t.TempDir()
	code := `module unchecked
struct Item:
    val: Int
Bad: Int = "not an Int"
`
	if err := os.WriteFile(filepath.Join(dir, "unchecked.les"), []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		ev := NewEvaluator()
		loader := NewFileModuleLoader(dir)
		ev.SetFileModuleLoader(loader)
		if enabled {
			loader.SetTypeCatalog(elab.NewCatalog())
		}
		mod, err := loader.Load("unchecked")
		if err != nil {
			t.Fatalf("enabled=%v legacy module load: %v", enabled, err)
		}
		d, ok := mod.Exports["Item"].(*StructDefValue)
		if !ok || d.declRep.Valid() {
			t.Fatalf("enabled=%v: unchecked declaration has evidence", enabled)
		}
	}
}
