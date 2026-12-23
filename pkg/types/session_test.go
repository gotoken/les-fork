package types

import (
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
)

func sessionProg(t testing.TB, src string) *ast.Program {
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	return prog
}

func inferNext(t testing.TB, inf *Inferencer, src string) (*Inferencer, error) {
	n := inf.Next()
	if n == nil {
		t.Fatal("Next returned nil")
	}
	return n, n.InferProgram(sessionProg(t, src))
}

func sessionInferencer() *Inferencer {
	inf := NewInferencer()
	inf.EnableTypeEvidence()
	inf.EnableStatementSnapshots()
	return inf
}

func TestNextIsolation(t *testing.T) {
	base := sessionInferencer()
	prog := sessionProg(t, "x = 1\nstruct P:\n    a: Int\n")
	if err := base.InferProgram(prog); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{
		"y = 2\nbad: Int = \"s\"\n",
		"struct Q:\n    a: Int\nz: Int = \"s\"\n",
		"def f():\n    import io\n    w: Int = \"s\"\n",
		"if true:\n    v: Int = \"s\"\n",
		"g = |a|:\n    b: Int = \"s\"\n",
		"struct R[T]:\n    v: T\n    def m():\n        u: Int = \"s\"\n",
	} {
		failed, err := inferNext(t, base, src)
		if err == nil {
			t.Fatalf("%q accepted", src)
		}
		if failed.Next() != nil || failed.NextAfter(0) != nil {
			t.Error("Next after a failed inference")
		}
		for _, name := range []string{"y", "Q", "z", "f", "g", "R"} {
			if _, ok := base.Scope().Lookup(name); ok {
				t.Errorf("%q: %s leaked", src, name)
			}
		}
		if _, ok := base.modules["io"]; !ok {
			continue
		}
	}
	n, err := inferNext(t, base, "y: String = \"s\"\np = P(x)\n")
	if err != nil {
		t.Fatal(err)
	}
	if !n.CheckedProgram(n.checkedProgram) || n.inferenceRuns != 1 || len(n.Warnings()) != 0 {
		t.Error("not a fresh snapshot")
	}
	if _, ok := base.Scope().Lookup("y"); ok {
		t.Error("base modified")
	}
}

func TestNextAfter(t *testing.T) {
	base := sessionInferencer()
	if err := base.InferProgram(sessionProg(t, "x = 1\n")); err != nil {
		t.Fatal(err)
	}
	src := "a = 1\nstruct P:\n    v: Int\nx = 2\nimport nothing\nb = \"s\"\n"
	base.SetModuleLoader(func(string) (*ModuleType, error) { return &ModuleType{Name: "nothing"}, nil })
	full, err := inferNext(t, base, src)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"x", "a", "P", "b"}
	for n, want := range []string{"x", "x a", "x a P", "x a P", "x a P", "x a P b"} {
		next := full.NextAfter(n)
		var got []string
		for _, name := range names {
			if _, ok := next.Scope().Lookup(name); ok {
				got = append(got, name)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("NextAfter(%d): %v, want %s", n, got, want)
		}
		if _, ok := next.modules["nothing"]; ok != (n >= 4) {
			t.Errorf("NextAfter(%d): module %v", n, ok)
		}
		if n >= 2 {
			a, _ := next.Scope().LookupType("P")
			b, _ := full.Scope().LookupType("P")
			if a != b {
				t.Error("declaration was inferred again")
			}
		}
	}
	if full.NextAfter(6) != nil || full.NextAfter(-1) != nil {
		t.Error("out of range accepted")
	}
	plain := NewInferencer()
	if err := plain.InferProgram(sessionProg(t, "x = 1\n")); err != nil {
		t.Fatal(err)
	}
	if plain.NextAfter(0) != nil || plain.journal != nil {
		t.Error("snapshots taken without request")
	}
}

func TestCompactKeepsTypeNames(t *testing.T) {
	inf := sessionInferencer()
	if err := inf.InferProgram(sessionProg(t, "x = 1\nstruct P:\n    a: Int\n")); err != nil {
		t.Fatal(err)
	}
	next := inf.Next()
	inf.Compact()
	if _, ok := inf.Scope().Lookup("x"); ok {
		t.Error("value binding kept")
	}
	if _, ok := inf.Scope().LookupType("P"); !ok {
		t.Error("type name dropped")
	}
	if _, ok := next.Scope().Lookup("x"); !ok || inf.Next() != nil || inf.NextAfter(0) != nil {
		t.Error("successor affected or compacted inferencer still derivable")
	}
}
