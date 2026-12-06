package eval

import (
	"les/pkg/ast"
	"les/pkg/elab"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typerep"
	"les/pkg/types"
	"testing"
)

func TestTypeEvidenceFallbackReasons(t *testing.T) {
	env := NewEnvironment(nil)
	var events []typeEvidenceEvent
	env.setTypeObserver(func(e typeEvidenceEvent) { events = append(events, e) })
	e := &ast.IsExpr{}
	if !env.checkObservedPattern(NewIntValue(1), e, -1, "Int") || len(events) != 1 || events[0].reason != evidenceNoInfo {
		t.Fatalf("unchecked legacy: %+v", events)
	}
	p := parser.NewParser(lexer.NewLexer("struct P:\n    x: Int\n"))
	prog := p.ParseProgram()
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	env.setTypeInfo(elab.Elaborate(inf))
	id := inf.DeclarationID(prog.Body[0].Pos())
	key := env.typeInfo().Identity(prog.Body[0].(*ast.StructDef))
	expr := typerep.Named(key)
	cases := []struct {
		name    string
		val     Value
		pattern elab.Pattern
		reason  typeEvidenceReason
	}{
		{"unrecorded", NewIntValue(1), elab.Pattern{}, evidenceUnrecordedPattern},
		{"legacy", NewIntValue(1), elab.Pattern{Kind: elab.PatternLegacy}, evidenceLegacyPattern},
		{"missing-declaration", NewIntValue(1), elab.Pattern{Kind: elab.PatternNamed}, evidenceMissingDeclaration},
		{"unsupported-target", NewIntValue(1), elab.Pattern{Kind: elab.PatternParameter}, evidenceUnrepresentableTarget},
		{"unbound", NewIntValue(1), elab.Pattern{Kind: elab.PatternParameter, Expr: typerep.Param(id)}, evidenceUnboundTarget},
		{"missing-actual", &StructInstance{Def: &StructDefValue{Name: "P"}}, elab.Pattern{Kind: elab.PatternNamed, Decl: key, Expr: expr}, evidenceMissingActual},
		{"missing-static", NewActionThunk(func() (Value, error) { t.Fatal("evidence forced action"); return NilValue{}, nil }), elab.Pattern{Kind: elab.PatternNamed, Decl: key, Expr: expr}, evidenceMissingStatic},
		{"known-negative", NewIntValue(1), elab.Pattern{Kind: elab.PatternNamed, Decl: key, Expr: expr}, evidenceDecided},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			yes, reason := env.matchTypeEvidence(tc.val, tc.pattern)
			if yes || reason != tc.reason {
				t.Fatalf("got %v/%d want false/%d", yes, reason, tc.reason)
			}
		})
	}
}

func TestLexicalDeclarationsThroughGenericConstructor(t *testing.T) {
	got, err := runCheckedLesCode(`struct Box[T]:
    val: T
def f():
    struct Local:
        x: Int
    Box(val: Local(x: 1))
def g():
    struct Local:
        y: Int
    Box(val: Local(y: 2))
print f().val.x, " ", g().val.y, "\n"
`)
	if err != nil || got != "1 2" {
		t.Fatalf("got %q, error %v", got, err)
	}
}
