package types

import (
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func inferCallTest(t *testing.T, code string) (*Inferencer, error) {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(code))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	inf := NewInferencer()
	return inf, inf.InferProgram(prog)
}

func TestInferRejectsNonCallableTypes(t *testing.T) {
	for _, tc := range []struct {
		name string
		code string
		typ  string
	}{
		{"int", "value = 42\nresult = value()", "Int"},
		{"string", "result = \"text\"()", "String"},
		{"tuple", "result = (1, 2)()", "(Int, Int)"},
		{"dict", "result = {\"x\": 1}()", "{String: Int}"},
		{"nil", "result = nil()", "Nil"},
		{"safe call", "result = 42?.()", "Int"},
		{"safe call after narrowing", `def invoke(value: Int | Nil):
    value?.()`, "Int"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := inferCallTest(t, tc.code)
			want := "cannot call non-function type " + tc.typ
			if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), " at col ") {
				t.Fatalf("expected positioned error containing %q, got %v", want, err)
			}
		})
	}
}

func TestInferCallsWithUnresolvedCalleeTypes(t *testing.T) {
	for _, tc := range []struct {
		name string
		code string
	}{
		{"unannotated", `def invoke(value):
    value(42)`},
		{"type parameter", `def invoke[T](value: T):
    value(42)`},
		{"constrained type parameter", `def invoke[T: Int](value: T):
    value(42)`},
		{"function or nil", `def invoke(value: ((Int) -> String) | Nil):
    value(42)`},
		{"function or function", `def invoke(value: ((Int) -> String) | ((Int) -> Int)):
    value(42)`},
		{"primitive union", `def invoke(value: Int | String):
    value(42)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inf, err := inferCallTest(t, tc.code)
			if err != nil {
				t.Fatal(err)
			}
			invoke, _ := inf.scope.Lookup("invoke")
			if got := invoke.(*FuncType).Ret; got != TypeUnknown {
				t.Fatalf("expected Unknown call result, got %s", got)
			}
		})
	}
}

func TestInferUnresolvedCallStillChecksArguments(t *testing.T) {
	_, err := inferCallTest(t, `def invoke(value):
    value(~"text")`)
	if err == nil || !strings.Contains(err.Error(), "cannot perform ~ operation on String") {
		t.Fatalf("expected argument type error, got %v", err)
	}
}

func TestInferKnownCallableTypes(t *testing.T) {
	inf, err := inferCallTest(t, `struct Box:
    value: Int

def identity(value: Int):
    value

number = identity(1)
box = Box(value: 1)
err = Error("failed")

def invoke(value: ((Int) -> String) | Nil):
    value?.(42)`)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"number": "Int",
		"box":    "Box",
		"err":    "Error",
	} {
		got, ok := inf.scope.Lookup(name)
		if !ok || got.String() != want {
			t.Errorf("expected %s to have type %s, got %v", name, want, got)
		}
	}
	invoke, _ := inf.scope.Lookup("invoke")
	want := NewUnionType(TypeString, TypeNil)
	if got := invoke.(*FuncType).Ret; !got.Equals(want) {
		t.Errorf("expected safe call to return %s, got %s", want, got)
	}
}
