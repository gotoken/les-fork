package types

import (
	"os"
	"path/filepath"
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
		{"float", "value = 3.14\nresult = value()", "Float"},
		{"bool", "value = true\nresult = value()", "Bool"},
		{"string", "result = \"text\"()", "String"},
		{"bytes", "value = Bytes(\"text\")\nresult = value()", "Bytes"},
		{"regex", "value = /abc/\nresult = value()", "Regex"},
		{"match safe call", "m = \"a\" =~ /a/\nresult = m?.()", "Match"},
		{"tuple", "result = (1, 2)()", "(Int, Int)"},
		{"dict", "result = {\"x\": 1}()", "{String: Int}"},
		{"nil", "result = nil()", "Nil"},
		{"safe call", "result = 42?.()", "Int"},
		{"safe call after narrowing", `def invoke(value: Int | Nil):
    value?.()`, "Int"},
		{"struct instance", `struct Box:
    value: Int
b = Box(value: 1)
result = b(2)`, "Box"},
		{"struct returned from function", `struct Box:
    value: Int
def makeBox() -> Box:
    Box(value: 1)
result = makeBox()(2)`, "Box"},
		{"struct instance member field", `struct Box:
    value: Int
struct Holder:
    box: Box
h = Holder(box: Box(value: 1))
result = h.box(2)`, "Box"},
		{"struct instance safe call", `struct Box:
    value: Int
def invoke(b: Box | Nil):
    b?.(value: 2)`, "Box"},
		{"generic struct instance explicit type args", `struct GenBox[T]:
    v: T
gb = GenBox[Int](v: 1)
result = gb[String](v: "hi")`, "GenBox[String]"},
		{"builtin global Stdin", "result = Stdin()", "bufio.Reader"},
		{"module instance term Stdin", "import term\nresult = term::Stdin()", "term.Stream"},
		{"module instance signal Interrupt", "import signal\nresult = signal::Interrupt()", "signal.Signal"},
		{"module instance io Stdout", "import io\nresult = io::Stdout()", "io.Stdout"},
		{"module interface instance io Stdin", "import io\nresult = io::Stdin()", "io.ReadCloser"},
		{"module interface def io Reader", "import io\nresult = io::Reader()", "io.Reader"},
		{"error instance", `e = Error("failed")
result = e(1)`, "Error"},
		{"interface def Show", "result = Show()", "Show"},
		{"custom interface def", `interface Named:
    Name(): String
result = Named()`, "Named"},
		{"custom interface value", `interface Named:
    Name(): String
def invoke(x: Named):
    x()`, "Named"},
		{"interface with incompatible Inspect signature", `interface OddShow:
    Inspect(x: Int): String
def invoke(x: OddShow):
    x()`, "OddShow"},
		{"primitive union", `def invoke(value: Int | String):
    value(42)`, "Int | String"},
		{"primitive or nil without safe call", `def invoke(value: Int | Nil):
    value(42)`, "Int | Nil"},
		{"struct instance or nil union", `struct Box:
    value: Int
def invoke(value: Box | Nil):
    value(42)`, "Box | Nil"},
		{"error instance or nil union", `def invoke(value: Error | Nil):
    value(42)`, "Error | Nil"},
		{"type parameter constrained to Int", `def invoke[T: Int](value: T):
    value(42)`, "T"},
		{"type parameter constrained to Struct", `struct Box:
    value: Int
def invoke[T: Box](value: T):
    value(42)`, "T"},
		{"direct call on Struct-constrained type parameter", `struct Box:
    value: Int
def invoke[T: Box]():
    T(value: 1)`, "T"},
		{"type parameter constrained to Error", `def invoke[T: Error](value: T):
    value(42)`, "T"},
		{"direct call on Error-constrained type parameter", `def invoke[T: Error]():
    T("boom")`, "T"},
		{"type parameter constrained to non-callable interface", `interface Named:
    Name(): String
def invoke[T: Named](value: T):
    value()`, "T"},
		{"type parameter constrained to non-callable union", `def invoke[T: Int | String](value: T):
    value(42)`, "T"},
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
		{"type parameter constrained to Show", `def invoke[T: Show](value: T):
    value()`},
		{"type parameter constrained to callable union", `def invoke[T: ((Int) -> String) | Nil](value: T):
    value(42)`},
		{"Show interface value", `def invoke(value: Show):
    value()`},
		{"embedded Show interface value", `interface SubShow:
    Show
def invoke(value: SubShow):
    value()`},
		{"function or nil", `def invoke(value: ((Int) -> String) | Nil):
    value(42)`},
		{"function or non-callable", `def invoke(value: ((Int) -> String) | Int):
    value(42)`},
		{"function or function", `def invoke(value: ((Int) -> String) | ((Int) -> Int)):
    value(42)`},
		{"Show or nil", `def invoke(value: Show | Nil):
    value()`},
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

struct Pair[A, B]:
    first: A
    second: B

def identity(value: Int):
    value

def applyConstrained[F: (Int) -> String](f: F, x: Int) -> String:
    f(x)

number = identity(1)
box = Box(value: 1)
pair = Pair[Int, String](first: 1, second: "ok")
err = Error("failed")
str = applyConstrained(|n: Int|: "ok", 1)

def invoke(value: ((Int) -> String) | Nil):
    value?.(42)`)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"number": "Int",
		"box":    "Box",
		"pair":   "Pair[Int, String]",
		"err":    "Error",
		"str":    "String",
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

func TestInferModuleExportedConstructorsAndInstances(t *testing.T) {
	tmpDir := t.TempDir()
	modCode := `module m

struct Box[T]:
    v: T

interface Named:
    Name(): String

Instance = Box[Int](v: 1)
`
	if err := os.WriteFile(filepath.Join(tmpDir, "m.les"), []byte(modCode), 0o600); err != nil {
		t.Fatal(err)
	}

	loader := NewFileModuleLoader(tmpDir)

	t.Run("valid constructor and generic constructor from module", func(t *testing.T) {
		code := `import m
b = m::Box[String](v: "hi")`
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("parser errors: %v", p.Errors())
		}
		inf := NewInferencer()
		inf.SetModuleLoader(loader.Load)
		if err := inf.InferProgram(prog); err != nil {
			t.Fatal(err)
		}
		b, ok := inf.scope.Lookup("b")
		if !ok || b.String() != "Box[String]" {
			t.Fatalf("expected Box[String], got %v", b)
		}
	})

	for _, tc := range []struct {
		name string
		code string
		want string
	}{
		{"exported struct instance", "import m\nx = m::Instance(v: 2)", "cannot call non-function type Box[Int]"},
		{"exported interface def", "import m\nx = m::Named()", "cannot call non-function type Named"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.NewParser(lexer.NewLexer(tc.code))
			prog := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}
			inf := NewInferencer()
			inf.SetModuleLoader(loader.Load)
			err := inf.InferProgram(prog)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestInferRhsParenOmittedCalls(t *testing.T) {
	t.Run("rhs paren-omitted call infers return type", func(t *testing.T) {
		code := "def f(x: Int) -> Int:\n    x + 1\ny = f 42\nz = f\nw: Int = y\ng: (Int) -> Int = z\n"
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("parser errors: %v", p.Errors())
		}
		inf := NewInferencer()
		if err := inf.InferProgram(prog); err != nil {
			t.Fatalf("unexpected type error: %v", err)
		}
	})

	t.Run("non-callable ident rhs paren-omitted call fails type check", func(t *testing.T) {
		code := "x = 10\ny = x 42\n"
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatalf("parser errors: %v", p.Errors())
		}
		inf := NewInferencer()
		err := inf.InferProgram(prog)
		if err == nil || !strings.Contains(err.Error(), "cannot call non-function type Int") {
			t.Fatalf("expected non-function type error, got %v", err)
		}
	})
}
