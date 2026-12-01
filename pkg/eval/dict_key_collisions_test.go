package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func TestDictKeyTupleAdditionalEdges(t *testing.T) {
	code := `
d_empty_var = {("", ...): 1, (",...",): 2, ("",): 3, (): 4, (...): 5}
d_prefix = {("06:String1:x",): 1, ("6:String1:x",): 2, ("1", "a"): 3, ("1:a",): 4}

x = 1 + 2
d_lazy = {(x, "a"): 10}

dag = ("a",)
d_dag = {(dag, dag): 99}

b1 = "a,Bytes:b".Bytes()
b2 = "a".Bytes()
b3 = "b,Bytes:c".Bytes()
b4 = "c".Bytes()
d_bytes = {(b1, b4): 1, (b2, b3): 2, ("a,Bytes:b", "c"): 3}

cyc1 = (1, cyc1)
cyc2 = (1, cyc2)
d_cyc = {cyc1: "first", (1, ("x",)): "second"}

print d_empty_var.Len(), " ", d_empty_var[("", ...)], " ", d_empty_var[(",...",)], " ", d_empty_var[("",)], " ", d_empty_var[()], " ", d_empty_var[(...)], "|"
print d_prefix.Len(), " ", d_prefix[("06:String1:x",)], " ", d_prefix[("6:String1:x",)], " ", d_prefix[("1", "a")], " ", d_prefix[("1:a",)], "|"
print d_lazy[(3, "a")], "|", d_dag[(("a",), ("a",))], "|"
print d_bytes.Len(), " ", d_bytes[(b1, b4)], " ", d_bytes[(b2, b3)], " ", d_bytes[("a,Bytes:b", "c")], "|"
print d_cyc.Len(), " ", d_cyc[cyc1], " ", d_cyc[cyc2]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "5 1 2 3 4 5|4 1 2 3 4|10|99|3 1 2 3|2 first first"
	if out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestDictKeyNegativeZeroFloat(t *testing.T) {
	code := `
pz = 0.0
nz = -0.0
d = {pz: "zero", (pz,): "tup_zero"}
d2 = {pz: 1, nz: 2}
d3 = {(pz,): 1, (nz,): 2}
print (pz == nz), "|", d[nz], "|", d[(nz,)], "|", d2.Len(), "|", d2[pz], "|", d3.Len(), "|", d3[(pz,)]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "true|zero|tup_zero|1|2|1|2"
	if out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestDictKeyNestedDictAndCycle(t *testing.T) {
	code := `
d1 = {1: "a, 2: b"}
d2 = {1: "a", 2: "b"}
dd = {d1: 1, d2: 2}
dt = {(d1,): 10, (d2,): 20}

t1 = {1: 1}
t2 = {1: "1"}
dtv = {t1: "int", t2: "str", (t1,): "tup_int", (t2,): "tup_str"}

computed = 1 + 2
d_lazy = {1: computed}
dlookup = {d_lazy: "lazy_ok"}

cyc = {"self": cyc}
d_cyc = {cyc: "cyc_ok", {"self": "x"}: "other"}

print dd.Len(), " ", dd[{1: "a, 2: b"}], " ", dd[d2], "|"
print dt.Len(), " ", dt[(d1,)], " ", dt[({1: "a", 2: "b"},)], "|"
print dtv.Len(), " ", dtv[t1], " ", dtv[t2], " ", dtv[(t1,)], " ", dtv[(t2,)], "|"
print dlookup[{1: 3}], "|", d_cyc.Len(), " ", d_cyc[cyc]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "2 1 2|2 10 20|4 int str tup_int tup_str|lazy_ok|2 cyc_ok"
	if out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestDictKeyStructFieldsInspectGenericsAndOpaque(t *testing.T) {
	code := `
import rand

struct Pair:
    a: String
    b: String

p1 = Pair("x, b: y", "z")
p2 = Pair("x", "y, b: z")
dp = {p1: 1, p2: 2, (p1,): 3, (p2,): 4}

struct Box[T]:
    v: T

b_int = Box(1)
b_int_explicit = Box[Int](1)
b_str = Box("1")
db = {b_int: "one", b_str: "str_one"}

struct Tag[T]:
    def Kind(self) -> Int:
        0

d_tag = {Tag[Int](): "int_tag", Tag[String](): "str_tag"}

struct Inner:
    id: Int

struct Outer:
    Inner
    name: String

o1 = Outer(Inner(1), "a")
o2 = Outer(Inner(2), "a")
d_emb = {o1: "first", o2: "second"}

struct CustomInspect:
    n: Int
    def Inspect(self) -> String:
        "same"

ci1 = CustomInspect(1)
ci2 = CustomInspect(2)
d_ci = {ci1: "first", ci2: "second"}

r1 = rand::Rand(rand::Seed(42))
r2 = rand::Rand(rand::Seed(42))
d_rand = {r1: "r1", r2: "r2", (r1,): "tr1", (r2,): "tr2"}

print dp.Len(), " ", dp[Pair("x, b: y", "z")], " ", dp[p2], " ", dp[(p1,)], " ", dp[(p2,)], "|"
print db.Len(), " ", db[b_int_explicit], " ", db[b_str], "|"
print d_tag.Len(), " ", d_tag[Tag[Int]()], " ", d_tag[Tag[String]()], "|"
print d_emb.Len(), " ", d_emb[Outer(Inner(1), "a")], " ", d_emb[Outer(Inner(2), "a")], "|"
print d_ci.Len(), " ", d_ci[CustomInspect(1)], " ", d_ci[CustomInspect(2)], "|"
print d_rand.Len(), " ", d_rand[r1], " ", d_rand[r2], " ", d_rand[(r1,)], " ", d_rand[(r2,)]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "4 1 2 3 4|2 one str_one|2 int_tag str_tag|2 first second|2 first second|4 r1 r2 tr1 tr2"
	if out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestDictKeyCrossModuleStructsAndDefs(t *testing.T) {
	tempDir := t.TempDir()

	modACode := `
module moda

struct Key:
    id: Int
`
	modBCode := `
module modb

struct Key:
    id: Int
`
	if err := os.WriteFile(filepath.Join(tempDir, "moda.les"), []byte(modACode), 0644); err != nil {
		t.Fatalf("failed to write moda.les: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "modb.les"), []byte(modBCode), 0644); err != nil {
		t.Fatalf("failed to write modb.les: %v", err)
	}

	testCode := `
import moda
import modb

ka = moda::Key(id: 1)
kb = modb::Key(id: 1)
d_inst = {ka: "a", kb: "b", (ka,): "ta", (kb,): "tb"}
d_def = {moda::Key: "def_a", modb::Key: "def_b"}

res = d_inst.Len() == 4 && d_inst[moda::Key(id: 1)] == "a" && d_inst[modb::Key(id: 1)] == "b" && d_inst[(ka,)] == "ta" && d_inst[(kb,)] == "tb" && d_def.Len() == 2 && d_def[moda::Key] == "def_a" && d_def[modb::Key] == "def_b"
`
	ev := NewEvaluator()
	ev.SetFileModuleLoader(NewFileModuleLoader(tempDir))
	p := parser.NewParser(lexer.NewLexer(testCode))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatalf("eval error: %v", err)
	}
	resVal, ok := ev.globalEnv.Get("res")
	if !ok || Force(resVal) != BoolValue(true) {
		t.Fatalf("expected res to be true, got %v", resVal)
	}
}

func TestDictKeyFunctionsAndMatchNilRegex(t *testing.T) {
	code := `
def fn1(x: Int) -> Int:
    x + 1

def fn2(x: Int) -> Int:
    x + 2

d = {fn1: 1, fn2: 2, (fn1,): 10, (fn2,): 20}
print d.Len(), " ", d[fn1], " ", d[fn2], " ", d[(fn1,)], " ", d[(fn2,)]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if want := "4 1 2 10 20"; strings.TrimSpace(out) != want {
		t.Fatalf("expected %q, got %q", want, out)
	}

	mNil := &MatchValue{Target: "a", Regex: nil, Spans: [][2]int{{0, 1}}}
	mEmpty := &MatchValue{Target: "a", Regex: &RegexValue{Pattern: "", Flags: ""}, Spans: [][2]int{{0, 1}}}
	if MakeDictKey(mNil) == MakeDictKey(mEmpty) {
		t.Fatalf("expected distinct DictKeys for nil vs empty Regex MatchValue, got identical %v", MakeDictKey(mNil))
	}
}

func TestDictKeySpecializedDefsCyclicAndEmptyStructs(t *testing.T) {
	code := `
struct Box[T]:
    v: T

d_defs = {Box[Int]: "int", Box[String]: "str", Box: "raw"}

struct Node:
    v: Int
    next: Node | Nil

n1 = Node(1, n1)
n2 = Node(1, n2)
n3 = Node(2, n3)
d_cyc = {n1: "one", n3: "two"}

struct GNode[T]:
    v: T
    next: GNode[T] | Nil

gn1 = GNode[Int](1, gn1)
gn2 = GNode(1, gn2)
d_gcyc = {gn1: "first", gn2: "second"}

struct EmptyA:
    def Kind(self) -> Int:
        1

struct EmptyB:
    def Kind(self) -> Int:
        1

d_empty = {EmptyA(): "a", EmptyB(): "b"}

print d_defs.Len(), " ", d_defs[Box[Int]], " ", d_defs[Box[String]], " ", d_defs[Box], "|"
print d_cyc.Len(), " ", d_cyc[n2], " ", d_cyc[n3], "|"
print d_gcyc.Len(), " ", d_gcyc[gn1], "|"
print d_empty.Len(), " ", d_empty[EmptyA()], " ", d_empty[EmptyB()]
`
	out, err := runLesCode(code)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	want := "3 int str raw|2 one two|1 second|2 a b"
	if out != want {
		t.Fatalf("expected %q, got %q", want, out)
	}
}

func TestDictKeyBinaryBytesNulBoundaries(t *testing.T) {
	k1 := MakeDictKey(&TupleValue{Elements: []Value{BytesValue("a\x00,Bytes:b"), BytesValue("c")}})
	k2 := MakeDictKey(&TupleValue{Elements: []Value{BytesValue("a\x00"), BytesValue("b,Bytes:c")}})
	k3 := MakeDictKey(&TupleValue{Elements: []Value{StringValue("a\x00,Bytes:b"), StringValue("c")}})
	if k1 == k2 || k1 == k3 || k2 == k3 {
		t.Fatalf("expected distinct keys for binary Bytes and String tuples, got k1=%v k2=%v k3=%v", k1, k2, k3)
	}
}
