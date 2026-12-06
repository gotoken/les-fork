package eval

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"les/pkg/elab"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// Exercise the same checked/evidence pipeline used by cmd/les, including
// independent parses and inference of the imported modules.
func TestIssue2NominalPatternsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	modules := map[string]string{
		"a": `module a
struct Item:
    val: Int
`,
		"b": `module b
struct Item:
    text: String
`,
		"boxes": `module boxes
struct Item:
    val: Int
struct Box[T]:
    val: T
    def Again() -> Box[T]:
        Box(val: val)
def Wrap[T](x: T) -> Box[T]:
    Box(val: x)
def Delay[T](x: T) -> () -> Box[T]:
    ||: Box[T](val: x)
def Check[T](x: T) -> Bool:
    x is T
def CheckBox[T](x: T) -> Bool:
    b = Box(val: x)
    b is Box[T]
def Mixed[T, U](x: T, y: U) -> Bool:
    y is Item | T
def Group[T, U](x: T, y: U) -> Bool:
    y is (Item | T)
def CheckOther[T, U](x: T, y: U) -> Bool:
    y is T
def CheckTuple[T, U](x: T, y: U) -> Bool:
    y is (T, Int)
`,
		"relay": `module relay
import a as aa
import boxes as bx
def Make() -> bx::Box[aa::Item]:
    bx::Wrap[aa::Item](aa::Item(val: 8))
def Forward[T](x: T) -> bx::Box[T]:
    bx::Wrap(x)
`,
	}
	for name, code := range modules {
		if err := os.WriteFile(filepath.Join(dir, name+".les"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	symlinkAvailable := true
	if err := os.Symlink(filepath.Join(dir, "a.les"), filepath.Join(dir, "aliased.les")); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		symlinkAvailable = false
		t.Logf("symlink unavailable on Windows: %v", err)
	}
	code := `import a
import a as alias_a
import aliased
import b
import boxes
import relay
struct Item:
    n: Int
struct Pair[T, U = Int]:
    first: T
    second: U
def effect() -> Int:
    print "forced"
    42
x = a::Item(val: effect())
y = Item(n: 3)
z = b::Item(text: "s")
local_ok = y is Item
wrong_local = x is Item
wrong_qualified = y is a::Item
alias_ok = x is alias_a::Item
symlink_ok = x is aliased::Item
other_wrong = x is b::Item
wrong_union = x is Item | Int
right_union = x is Item | a::Item
wrong_grouped = x is (Item)
right_grouped = x is (a::Item)
wrong_tuple = (x, 1) is (Item, Int)
right_tuple = (x, 1) is (a::Item, Int)
wrong_dict = {"a": x} is {String: Item}
right_dict = {"a": x} is {String: a::Item}
box = relay::Forward(x)
box_ok = box is boxes::Box[a::Item]
box_alias_ok = box is boxes::Box[alias_a::Item]
box_wrong = box is boxes::Box[Item]
box_other_wrong = box is boxes::Box[b::Item]
box_union_ok = box is boxes::Box[a::Item | b::Item]
box_bare_ok = box is boxes::Box
nested_box = boxes::Wrap(box)
nested_ok = nested_box is boxes::Box[boxes::Box[a::Item]]
nested_wrong = nested_box is boxes::Box[boxes::Box[Item]]
method_ok = box.Again() is boxes::Box[a::Item]
maker_ok = relay::Make() is boxes::Box[a::Item]
later = boxes::Delay(x)
later2 = boxes::Delay(z)
delay_ok = later() is boxes::Box[a::Item]
delay_other_ok = later2() is boxes::Box[b::Item]
delay_wrong = later2() is boxes::Box[a::Item]
param_ok = boxes::Check(x)
param_box_ok = boxes::CheckBox(x)
mixed_same = boxes::Mixed(x, x)
mixed_other = boxes::Mixed(x, z)
group_other = boxes::Group(x, z)
param_union_other = boxes::CheckOther[a::Item | Int, b::Item](x, z)
param_union_same = boxes::CheckOther[a::Item | Int, a::Item](x, x)
param_tuple_same = boxes::CheckTuple(x, (x, 1))
param_tuple_other = boxes::CheckTuple(x, (b::Item(text: "fresh"), 1))
nested_tuple_correct = boxes::Box(val: (x, 1)) is boxes::Box[(a::Item, Int)]
nested_tuple_other = boxes::Box(val: (x, 1)) is boxes::Box[(b::Item, Int)]
nested_tuple_local = boxes::Box(val: (x, 1)) is boxes::Box[(Item, Int)]
with_default = Pair[a::Item](first: x, second: 2)
default_correct = with_default is Pair[a::Item]
default_full = with_default is Pair[a::Item, Int]
default_local = with_default is Pair[Item]
default_other = with_default is Pair[b::Item]
def narrow(v: Item | a::Item) -> Int:
    if v is Item:
        v.n
    else:
        v.val
local_narrow = narrow(y)
import_narrow = narrow(a::Item(val: 7))
def bymatch(v: Item | a::Item) -> Int:
    match v:
        case Item:
            v.n
        case a::Item:
            v.val
local_match = bymatch(y)
import_match = bymatch(a::Item(val: 9))
`
	if !symlinkAvailable {
		code = strings.Replace(code, "import aliased\n", "", 1)
		code = strings.Replace(code, "symlink_ok = x is aliased::Item\n", "", 1)
	}
	filename := filepath.Join(dir, "main.les")
	p := parser.NewParser(lexer.NewLexer(code))
	p.SetFilename(filename)
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	cat := elab.NewCatalog()
	tl := types.NewFileModuleLoader(dir)

	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	inf.SetModuleLoader(tl.Load)
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	ev := NewEvaluator()
	var evidence []typeEvidenceEvent
	observe := func(event typeEvidenceEvent) { evidence = append(evidence, event) }
	ev.globalEnv.evidenceObserver = observe
	ev.builtinsEnv.evidenceObserver = observe
	verifyEvidence := func(t *testing.T) {
		t.Helper()
		decided := 0
		for _, event := range evidence {
			if event.reason == evidenceDecided {
				decided++
				continue
			}
			if event.kind == elab.PatternNamed || event.kind == elab.PatternParameter || event.reason == evidenceNoInfo || event.reason == evidenceUnrecordedPattern {
				t.Errorf("unexpected fallback %s:%v %q: kind=%d reason=%d", event.file, event.expr.Pos(), event.pattern, event.kind, event.reason)
			}
		}
		if decided == 0 {
			t.Error("test did not exercise elaborated matching")
		}
	}

	var out strings.Builder
	ev.SetOutput(&out)
	ev.SetInferencer(inf)
	ev.SetElaboration(cat.Elaborate(inf))
	vl := NewFileModuleLoader(dir)
	vl.SetTypeCatalog(cat)
	ev.SetFileModuleLoader(vl)
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"local_ok", true}, {"wrong_local", false}, {"wrong_qualified", false}, {"alias_ok", true}, {"symlink_ok", true}, {"other_wrong", false},
		{"wrong_union", false}, {"right_union", true}, {"wrong_grouped", false}, {"right_grouped", true}, {"wrong_tuple", false}, {"right_tuple", true}, {"wrong_dict", false}, {"right_dict", true},
		{"box_ok", true}, {"box_alias_ok", true}, {"box_wrong", false}, {"box_other_wrong", false}, {"box_union_ok", true}, {"box_bare_ok", true}, {"nested_ok", true}, {"nested_wrong", false}, {"method_ok", true}, {"maker_ok", true}, {"delay_ok", true}, {"delay_other_ok", true}, {"delay_wrong", false}, {"param_ok", true}, {"param_box_ok", true}, {"mixed_same", true}, {"mixed_other", false}, {"group_other", false}, {"param_union_other", false}, {"param_union_same", true}, {"param_tuple_same", true}, {"param_tuple_other", false}, {"nested_tuple_correct", true}, {"nested_tuple_other", false}, {"nested_tuple_local", false}, {"default_correct", true}, {"default_full", true}, {"default_local", false}, {"default_other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence = nil
			if tc.name == "symlink_ok" && !symlinkAvailable {
				t.Skip("symlink not available")
			}
			v, ok := ev.globalEnv.Get(tc.name)
			if !ok {
				t.Fatal("missing")
			}
			if got := Force(v); got != BoolValue(tc.want) {
				t.Errorf("got %v want %v", got, tc.want)
			}
			verifyEvidence(t)
		})
	}
	for _, tc := range []struct{ name, want string }{{"local_narrow", "3"}, {"import_narrow", "7"}, {"local_match", "3"}, {"import_match", "9"}} {
		t.Run(tc.name, func(t *testing.T) {
			evidence = nil
			v, ok := ev.globalEnv.Get(tc.name)
			if !ok {
				t.Fatal("missing")
			}
			if got := Force(v).String(); got != tc.want {
				t.Errorf("got %s want %s", got, tc.want)
			}
			verifyEvidence(t)
		})
	}
	if out.Len() != 0 {
		t.Fatalf("type predicates forced payload: %q", out.String())
	}
	v, _ := ev.globalEnv.Get("x")
	Force(Force(v).(*StructInstance).Fields["val"])
	if strings.TrimSpace(out.String()) != "forced" {
		t.Fatalf("field demand: %q", out.String())
	}
}
