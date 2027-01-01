package types

import (
	"fmt"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typeid"
)

func inferNested(t *testing.T, src string) error {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	return NewInferencer().InferProgram(prog)
}

// The name of an inner type parameter must not matter: every program is checked
// with "$" as the name of the outer parameter T and as another name.
func TestNestedTypeParamNames(t *testing.T) {
	const (
		box  = "struct Box[T]:\n    v: T\n    def with[$](y: $) -> Box[$]: Box(y)\n    def bad[$](y: $) -> $: %s\n"
		each = "def each[A, B](xs: (A, ...), &b: (A) -> B) -> (B, ...): xs.Map(b)\n"
		id   = "def id[$](x: $) -> $: x\n"
		use  = "def use[T](h: (T) -> T, x: T) -> T: h(x)\n"
		impl = "interface I:\n    m[T](x: T): T\nstruct S:\n    a: Int\n"
		two  = "interface A:\n    m[T%s](x: T): T\ninterface B:\n    m[$%s]%s\ninterface C:\n    A\n    B\n"
	)
	embed := func(c1, c2, sig string) string {
		return fmt.Sprintf(two, c1, c2, sig)
	}
	const (
		// A constraint that the method checked for it meets by assumption.
		self = "interface I:\n    m(x: Self): Int\nstruct S:\n    a: Int\n    def m[$: I](x: $) -> Int: 1\ni: I = S(1)\n"
	)
	tests := []struct {
		name, src, wantErr string
	}{
		{"declared return", "def f[T](x: T):\n    def g[$](y: $) -> $: x\n    g(1)\n", "return type mismatch in function 'g'"},
		{"inferred return", "def f[T](x: T):\n    def g[$](y: $): x\n    g(1)\nn: Int = f(\"s\")\n", "expected Int, got String"},
		{"inferred return used", "def f[T](x: T) -> T:\n    def g[$](y: $): x\n    g(1)\nn: String = f(\"s\")\n", ""},
		{"argument", "def f[T](x: T, h: (T) -> Int) -> Int:\n    def g[$](y: $) -> Int: h(y)\n    g(1)\n", "type mismatch in argument 1"},
		{"type argument", "struct Cell[A]:\n    v: A\ndef f[T](x: T):\n    def g[$](y: $) -> Cell[$]: Cell(x)\n    g(1)\n", "return type mismatch in function 'g'"},
		{"method", strings.Replace(box, "%s", "y", 1) + "b: Box[String] = Box(1).with(\"s\")\n", ""},
		{"method returns field", strings.Replace(box, "%s", "self.v", 1), "return type mismatch in method 'bad'"},
		{"local struct", "def f[T](x: T):\n    struct L[$]:\n        v: $\n        def get() -> $: x\n    L(1).get()\n", "return type mismatch in method 'get'"},
		{"recursion", "def f[T](x: T, n: Int) -> Int:\n    def g[$](y: $) -> Int: f((x, y), n - 1)\n    if n == 0: return 0\n    g(\"s\")\n", ""},
		{"block", each + "def f[T](xs: (T, ...)) -> (T, ...):\n    def g[$](z: $):\n        each(xs) do |y|:\n            y\n    g(\"s\")\n", ""},
		{"both in a union", "def two[A](xs: (A, ...)) -> Int: 2\ndef f[T](x: T) -> Int:\n    def g[$](y: $) -> Int: two((x, y))\n    g(\"s\")\n", ""},
		{"function value", id + "def f[T](xs: (T, ...)) -> (T, ...): xs.Map(id)\n", ""},
		{"wrong function value", id + "h: (Int) -> String = id\n", "expected (Int) -> String"},
		{"interface method", impl + "    def m[$](x: $) -> $: x\ni: I = S(1)\n", ""},
		{"constrained method", impl + "    def m[$: Int](x: $) -> $: x\ni: I = S(1)\n", "expected I, got S"},
		{"recursive constraint", self, ""},
		{"wrong interface method", "interface I:\n    m[T, V](x: T, y: V): T\nstruct S:\n    a: Int\n    def m[T, $](x: T, y: T) -> T: x\ni: I = S(1)\n", "expected I, got S"},
		{"embedded interfaces", embed("", "", "(x: $): $"), ""},
		{"embedded equal constraints", embed(": Int", ": Int", "(x: $): $"), ""},
		{"embedded other constraints", embed(": Int", ": String", "(x: $): $"), ""},
		{"embedded one constraint", embed("", ": Int", "(x: $): $"), ""},
		{"embedded unused parameter", embed("", ", V", "(x: $): $"), ""},
		{"embedded other signatures", embed("", "", "(x: $): Int"), "conflicting method signatures"},
		{"greater or equal, struct operand", "struct S[T]:\n    v: T\n    def <[$](y: $) -> Bool: false\nprint(S(1) >= S(\"a\"))\n", ""},
		{"at most, struct operand", "struct S[T]:\n    v: T\n    def <[$](y: $) -> Bool: false\nprint(S(1) <= S(\"a\"))\n", ""},
		{"greater, literal operand", "struct S[T]:\n    v: T\n    def <[$](y: $) -> Bool: false\nprint(S(1) > \"a\")\n", "type mismatch in operator"},
		{"greater or equal, literal operand", "struct S[T]:\n    v: T\n    def <[$](y: $) -> Bool: false\nprint(S(1) >= 2)\n", "type mismatch in operator"},
		{"generic block argument", "def each[A, B](xs: (A, ...), &b: (A) -> B) -> (B, ...): xs.Map(b)\ndef f[T]():\n    def g[$](z: $):\n        ns: (Int, ...) = each((\"a\", \"b\")) do |y|:\n            y\n", "expected (Int, ...)"},
		{"function value before its argument", id + use + "n: Int = use(id, 1)\n", ""},
		{"function value result", id + use + "s: String = use(id, 1)\n", "expected String, got Int"},
		{"builtin method", "def f[$](xs: ($, ...)) -> (Int, ...): xs.Map(|x: $|: 1)\n", ""},
	}
	for _, tt := range tests {
		for _, name := range []string{"T", "U"} {
			// One list cannot declare a name twice.
			if name == "T" && strings.Contains(tt.src, "[T, $]") {
				continue
			}
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				err := inferNested(t, strings.ReplaceAll(tt.src, "$", name))
				if tt.wantErr == "" {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got %v, want an error with %q", err, tt.wantErr)
				}
			})
		}
	}
}

func TestNestedTypeParamMessage(t *testing.T) {
	err := inferNested(t, "def f[T](x: T):\n    def g[T](y: T) -> T: x\n    g(1)\n")
	want := "expected T (declared at 2:11), got T (declared at 1:7)"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// A position is shown only where one name stands for two parameters.
func TestNestedTypeParamMessageWithoutPositions(t *testing.T) {
	for _, src := range []string{
		"def f[T](x: T):\n    def g[U](y: U) -> U: x\n    g(1)\n",
		"def f[T](x: T) -> Int: x\n",
	} {
		if err := inferNested(t, src); err == nil || strings.Contains(err.Error(), "declared at") {
			t.Fatalf("%q: got %v", src, err)
		}
	}
}

// Two declarations of a parameter named T.
func twoParams() (TypeParamDef, TypeParamDef) {
	return TypeParamDef{ParamID: typeid.ID{Source: "a", Line: 1, Col: 1}, Name: "T"},
		TypeParamDef{ParamID: typeid.ID{Source: "a", Line: 2, Col: 1}, Name: "T"}
}

func TestTypeParamDefKeepsDeclaration(t *testing.T) {
	outer, inner := twoParams()
	if outer.param().Equals(inner.param()) || !outer.param().Equals(outer.param()) {
		t.Fatal("param lost the declaration")
	}
	generic := &FuncType{
		TypeParams: []TypeParamDef{{ParamID: outer.ParamID, Name: "T", Constraint: &SelfType{}}},
		Arg:        &TupleType{},
		Ret:        TypeInt,
	}
	if got := SubstituteSelf(generic, TypeInt).(*FuncType).TypeParams[0].ParamID; got != outer.ParamID {
		t.Fatalf("SubstituteSelf kept ID %v", got)
	}
}

// The second constraint mentions the first parameter, which is found by its key.
func TestInterfaceConstraintMentionsParameter(t *testing.T) {
	first, second := twoParams()
	second.Name = "U"
	second.Constraint = &TupleType{Elems: []Type{first.param()}, IsVariadic: true}
	target := &InterfaceType{
		Name:       "I",
		TypeParams: []TypeParamDef{first, second},
		TypeArgs:   []Type{TypeInt, &TupleType{Elems: []Type{TypeString}, IsVariadic: true}},
	}
	if ImplementsInterface(TypeInt, target) {
		t.Fatal("type arguments break the constraint of the second parameter")
	}
}

func TestSubstituteLeavesShadowedConstraint(t *testing.T) {
	def, _ := twoParams()
	def.Constraint = &TupleType{Elems: []Type{def.param()}}
	generic := &FuncType{TypeParams: []TypeParamDef{def}, Arg: &TupleType{}, Ret: TypeInt}
	for _, key := range []ParamKey{def.Key(), ParamNamed(def.Name)} {
		got := Substitute(generic, map[ParamKey]Type{key: TypeInt}).(*FuncType).TypeParams[0].Constraint
		if !got.Equals(def.Constraint) {
			t.Fatalf("binding %v: constraint is %s", key, got)
		}
	}
}

func TestGenericSignatureEquality(t *testing.T) {
	x, y := twoParams()
	unused := TypeParamDef{ParamID: typeid.ID{Source: "a", Line: 3, Col: 1}, Name: "V"}
	sig := func(used TypeParamDef, rest ...TypeParamDef) *FuncType {
		return &FuncType{
			TypeParams: append([]TypeParamDef{used}, rest...),
			Arg:        &TupleType{Elems: []Type{used.param()}},
			Ret:        used.param(),
		}
	}
	other := unused
	other.ParamID.Line = 4
	if !sig(x, unused).Equals(sig(y, other)) {
		t.Fatal("an unused parameter stands for the one at its position")
	}
	if sig(x).Equals(sig(y, other)) || sig(x, unused).Equals(sig(y)) {
		t.Fatal("signatures with different numbers of parameters are equal")
	}
}

func TestFirstBlockParameterTypeStays(t *testing.T) {
	inf := NewInferencer()
	block := &ast.BlockLiteral{Params: []ast.FuncParam{{Name: "x"}}}
	for _, param := range []Type{TypeInt, TypeString} {
		inf.annotateBlock(block, &FuncType{Arg: &TupleType{Elems: []Type{param}}, Ret: TypeInt})
	}
	if got := inf.blockParamTypes[&block.Params[0]]; got != TypeInt {
		t.Fatalf("got %s", got)
	}
}

func TestBareParameterTakesTheBindingWithAnID(t *testing.T) {
	def, other := twoParams()
	bare := &TypeParamType{ParamID: bareID, Name: def.Name}
	// The order of a map must not decide.
	for range 100 {
		got := Substitute(bare, map[ParamKey]Type{def.Key(): def.param(), other.Key(): bare})
		if p, ok := got.(*TypeParamType); !ok || p.ParamID != def.ParamID {
			t.Fatalf("got %#v", got)
		}
	}
}
