package eval

import (
	"strings"
	"testing"

	"les/pkg/elab"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typerep"
	"les/pkg/types"
)

func TestTypeInfoTransport(t *testing.T) {
	code := `struct Box[T]:
    val: T
    def nested() -> Box[T]:
        Box(val: val)
def wrap[T](x: T) -> Box[T]:
    Box(val: x)
def outer[T](x: T) -> Box[T]:
    def inner[T](y: T) -> Box[T]:
        wrap(y)
    wrap(x)
def mixed[T](x: T) -> (Box[T], Box[String]):
    def shadow[T](y: T) -> Box[T]:
        wrap(y)
    (wrap(x), shadow("s"))
def effect() -> Int:
    print "forced"
    42
a = outer(effect())
b = outer("s")
c = wrap[Int](7)
d = a.nested()
pair = mixed(9)
`
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatal(p.Errors())
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	ev := NewEvaluator()
	var out strings.Builder
	ev.SetOutput(&out)
	ev.SetInferencer(inf)
	plan := elab.Elaborate(inf)
	ev.setElaboration(plan)
	if _, err := ev.EvalProgram(prog); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, prim string }{{"a", "Int"}, {"b", "String"}, {"c", "Int"}, {"d", "Int"}} {
		v, ok := ev.globalEnv.Get(tc.name)
		if !ok {
			t.Fatal(tc.name)
		}
		s, ok := Force(v).(*StructInstance)
		if !ok {
			t.Fatalf("%s: not a struct", tc.name)
		}
		want := plan.Registry().Resolve(typerep.Primitive(tc.prim), typerep.Bindings{})
		if len(s.typeArgsRep) != 1 || s.typeArgsRep[0] != want {
			t.Errorf("%s: missing/wrong evidence %#v", tc.name, s.typeArgsRep)
		}
	}
	pair, _ := ev.globalEnv.Get("pair")
	tuple := Force(pair).(*TupleValue)
	for i, prim := range []string{"Int", "String"} {
		s := Force(tuple.Elements[i]).(*StructInstance)
		want := plan.Registry().Resolve(typerep.Primitive(prim), typerep.Bindings{})
		if len(s.typeArgsRep) != 1 || s.typeArgsRep[0] != want {
			t.Errorf("pair[%d]: incorrect bound type %#v", i, s.typeArgsRep)
		}
	}
	if out.Len() != 0 {
		t.Fatalf("metadata forced payload: %q", out.String())
	}
	v, _ := ev.globalEnv.Get("a")
	a := Force(v).(*StructInstance)
	if th, ok := v.(*Thunk); !ok || !th.staticType.Resolve().Known() {
		t.Error("missing static evidence on captured thunk")
	}
	Force(a.Fields["val"])
	if strings.TrimSpace(out.String()) != "forced" {
		t.Fatalf("payload demand: %q", out.String())
	}
}

// The plan is optional: even an unchecked/partial plan never authorizes evaluation.
func TestTypeInfoDoesNotChangeObservableBehavior(t *testing.T) {
	code := `struct Box[T]:
    val: T
def wrap[T](x: T) -> Box[T]:
    Box(val: x)
print wrap(42).val, " ", wrap("s").val
`
	run := func(enable bool) (string, error) {
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatal(p.Errors())
		}
		inf := types.NewInferencer()
		if enable {
			inf.EnableTypeEvidence()
		}
		if err := inf.InferProgram(prog); err != nil {
			t.Fatal(err)
		}
		ev := NewEvaluator()
		var out strings.Builder
		ev.SetOutput(&out)
		ev.SetInferencer(inf)
		if enable {
			ev.setElaboration(elab.Elaborate(inf))
		}
		_, err := ev.EvalProgram(prog)
		return out.String(), err
	}
	a, err := run(false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := run(true)
	if err != nil {
		t.Fatal(err)
	}
	if a != b || strings.TrimSpace(a) != "42 s" {
		t.Fatalf("baseline=%q evidence=%q", a, b)
	}
}
