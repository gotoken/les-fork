package eval

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
)

// hostValue is a Value of a type that the evaluator does not know.
type hostValue struct{ calls *int }

func (v hostValue) String() string {
	*v.calls++
	return "host text"
}

// runHostCode runs code with the exports of a host program as module ext.
func runHostCode(t *testing.T, exports map[string]Value, code string) (string, error) {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer("import \"ext\"\n" + code + "\n"))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	var buf bytes.Buffer
	ev := NewEvaluator()
	ev.SetInput(&noInput{})
	ev.SetOutput(&buf)
	ev.SetModuleLoader(func(path string) (*ModuleValue, error) {
		if path != "ext" {
			return nil, errors.New("no module " + path)
		}
		return &ModuleValue{Name: "ext", Exports: exports}, nil
	})
	_, err := ev.EvalProgram(prog)
	return buf.String(), err
}

// builtinHandle returns the value of expr, for a host program to work with.
func builtinHandle(t *testing.T, imp, expr string) *StructInstance {
	t.Helper()
	var got Value
	keep := &BuiltinFunc{Name: "Keep", Fn: func(args []Value) (Value, error) {
		got = Force(args[0])
		return NilValue{}, nil
	}}
	code := "import \"" + imp + "\"\next::Keep!(" + expr + ")"
	if _, err := runHostCode(t, map[string]Value{"Keep": keep}, code); err != nil {
		t.Fatal(err)
	}
	si, ok := got.(*StructInstance)
	if !ok {
		t.Fatalf("%s = %T, want *StructInstance", expr, got)
	}
	return si
}

// Neither a diagnostic nor dict equality, which discards it, calls a function
// that a host program supplied, however it got into the operand.
func TestDiagnosticDoesNotCallHostFunctions(t *testing.T) {
	calls := 0
	host := func(name string) *BuiltinFunc {
		return &BuiltinFunc{Name: name, Fn: func([]Value) (Value, error) {
			calls++
			return StringValue("host text"), nil
		}}
	}
	lazy := func() Value {
		return NewActionThunk(func() (Value, error) {
			calls++
			return StringValue("host text"), nil
		})
	}
	foreign := func() *StructInstance {
		return &StructInstance{Def: &StructDefValue{Name: "Foreign"}, Fields: map[string]Value{"Inspect": host("Inspect")}}
	}
	builder := func() *StructInstance { return builtinHandle(t, "strings", "strings::Builder()") }

	wrapped := foreign()
	wrapped.Fields["Inspect"] = &BuiltinFunc{Name: "Inspect", Fn: func([]Value) (Value, error) {
		calls++
		return StringValue("host text"), nil
	}, TypeDef: builder().Def}
	lazyMember := foreign()
	lazyMember.Fields["Inspect"] = lazy()
	embedding := &StructInstance{
		Def:      &StructDefValue{Name: "Outer", FieldOrder: []string{"Foreign"}, EmbeddedNames: []string{"Foreign"}},
		Embedded: map[string]*StructInstance{"Foreign": foreign()},
	}

	// Handles that the host changed.
	replaced := builder()
	replaced.Fields["Inspect"] = host("Inspect")
	copied := *builder()
	copied.Fields = map[string]Value{"Inspect": host("Inspect")}
	overwritten := builder()
	overwritten.Fields["Inspect"].(*BuiltinFunc).Fn = host("Inspect").Fn
	copiedFunc := *builder().Fields["Inspect"].(*BuiltinFunc)
	copiedFunc.Fn = host("Inspect").Fn
	borrowed := foreign()
	borrowed.Fields["Inspect"] = &copiedFunc

	nilEntry := foreign()
	nilEntry.Embedded = map[string]*StructInstance{"B": nil}
	embeddedNoDef := &StructInstance{
		Def:      &StructDefValue{Name: "Outer", EmbeddedNames: []string{"B"}},
		Embedded: map[string]*StructInstance{"B": {Fields: map[string]Value{"Inspect": host("Inspect")}}},
	}

	re, err := CompileRegex("a", "")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		v    Value
		want string
	}{
		{"struct", foreign(), "Foreign(...)"},
		{"wrapper of a handle", wrapped, "Foreign(...)"},
		{"lazy Inspect", lazyMember, "Foreign()"},
		{"embedded", embedding, "Outer(...)"},
		{"handle with another Inspect", replaced, "Builder(...)"},
		{"copied handle with another Inspect", &copied, "Builder(...)"},
		{"handle with its function overwritten", overwritten, "strings::Builder(len=0)"},
		{"copied function of a handle", borrowed, "Foreign(...)"},
		{"field of a struct", &StructInstance{
			Def:    &StructDefValue{Name: "P", FieldOrder: []string{"x", "f"}},
			Fields: map[string]Value{"x": foreign(), "f": host("f")},
		}, "P(x: Foreign(...), f: <builtin f>)"},
		{"tuple", &TupleValue{Elements: []Value{foreign(), lazy(), hostValue{&calls}}}, "(Foreign(...), <thunk>, <eval.hostValue>)"},
		{"dict", NewEmptyDict().Set(MakeDictKey(NewIntValue(1)), NewIntValue(1), foreign()), "{1: Foreign(...)}"},
		{"dict key", NewEmptyDict().Set(DictKey{Type: "T", Key: "k"}, foreign(), NewIntValue(1)), "{Foreign(...): 1}"},
		{"host type", hostValue{&calls}, "<eval.hostValue>"},
		{"host type as dict key", NewEmptyDict().Set(DictKey{Type: "T", Key: "k"}, hostValue{&calls}, NewIntValue(1)), "{<eval.hostValue>: 1}"},
		{"type embedding a tuple", struct{ *TupleValue }{&TupleValue{Elements: []Value{lazy()}}}, "<struct { *eval.TupleValue }>"},
		{"match with host groups", &MatchValue{Regex: re, Groups: []Value{StringValue("a"), foreign()}}, "<Match ...>"},
		{"module", &ModuleValue{Name: "m", Exports: map[string]Value{"Inspect": host("Inspect")}}, "<module m>"},
		{"function", host("f"), "<builtin f>"},
		{"error", newSimpleError(nil, "boom"), "Error: boom"},
		{"nil embedded struct", nilEntry, "Foreign(...)"},
		{"nil pointer", (*RegexValue)(nil), "<nil>"},
		{"nil pointer in a tuple", &TupleValue{Elements: []Value{(*BuiltinFunc)(nil)}}, "<*eval.TupleValue>"},
		{"nil element", &TupleValue{Elements: []Value{nil}}, "(<nil>,)"},
		{"embedded struct with no Def", embeddedNoDef, "<*eval.StructInstance>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exports := map[string]Value{"X": tt.v}
			calls = 0
			for _, op := range []struct{ code, want string }{
				{"print ext::X - 1", "2: unsupported binary operation " + tt.want + " - 1 at col 14"},
				{"print 1 - ext::X", "2: unsupported binary operation 1 - " + tt.want + " at col 9"},
			} {
				if out, err := runHostCode(t, exports, op.code); err == nil || err.Error() != op.want || out != "" {
					t.Errorf("%s: output = %q, error = %v, want %q", op.code, out, err, op.want)
				}
			}
			code := `print {"a": ext::X} == {"a": 1}, {"a": ext::X} != {"a": 1}, {"a": 1} == {"a": ext::X}`
			if out, err := runHostCode(t, exports, code); err != nil || out != "falsetruefalse" {
				t.Errorf("dict equality: output = %q, error = %v", out, err)
			}
			if calls != 0 {
				t.Errorf("host functions were called %d times", calls)
			}
		})
	}

	calls = 0
	want := "2: unsupported binary operation Foreign(...) + 1 at col 14"
	if out, err := runHostCode(t, map[string]Value{"X": foreign()}, "print ext::X + 1"); err == nil || err.Error() != want || out != "" || calls != 0 {
		t.Errorf("addition: output = %q, error = %v, calls = %d", out, err, calls)
	}

	// A struct with no Def is tried as the right operand only: as the left one
	// the operation itself fails on it.
	calls = 0
	noDef := map[string]Value{"X": &StructInstance{Fields: map[string]Value{"Inspect": host("Inspect")}}}
	want = "2: unsupported binary operation 1 - <*eval.StructInstance> at col 9"
	if out, err := runHostCode(t, noDef, "print 1 - ext::X"); err == nil || err.Error() != want || out != "" {
		t.Errorf("struct with no Def: output = %q, error = %v", out, err)
	}
	if out, err := runHostCode(t, noDef, `print {"a": 1} == {"a": ext::X}, {"a": 1} != {"a": ext::X}`); err != nil || out != "falsetrue" || calls != 0 {
		t.Errorf("struct with no Def: output = %q, error = %v, calls = %d", out, err, calls)
	}

	// Displaying a value still does.
	shown := foreign()
	shown.Def.Methods = map[string]*ast.FuncDef{"Inspect": {Name: "Inspect", ReturnType: "String"}}
	for _, code := range []string{"print ext::X", "print ext::X.Inspect()"} {
		calls = 0
		if out, err := runHostCode(t, map[string]Value{"X": shown}, code); err != nil || out != "host text" || calls != 1 {
			t.Errorf("%s: output = %q, error = %v, calls = %d", code, out, err, calls)
		}
	}
}

// A host struct that embeds itself does not make a diagnostic recurse forever.
// The check runs in a child process, as a stack overflow would end this one.
func TestDiagnosticOfSelfEmbeddingStruct(t *testing.T) {
	const child = "LES_SELF_EMBEDDING_CHILD"
	if os.Getenv(child) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDiagnosticOfSelfEmbeddingStruct$")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%.2000s", err, out)
		}
		return
	}
	debug.SetMaxStack(16 << 20)
	si := &StructInstance{
		Def:    &StructDefValue{Name: "Foreign", FieldOrder: []string{"Inspect"}},
		Fields: map[string]Value{"Inspect": &BuiltinFunc{Name: "Inspect"}},
	}
	si.Embedded = map[string]*StructInstance{"Foreign": si}
	if got := diagString(si); got != "Foreign(...)" {
		t.Errorf("diagString = %q", got)
	}
}

// Every built-in handle is shown as print shows it, without its method.
func TestDiagnosticShowsBuiltinHandlesAsPrintDoes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(file))
	prelude := "import \"strings\"\nimport \"bytes\"\nimport \"fs\"\nimport \"signal\"\nimport \"term\"\n" +
		"struct W:\n    strings::Builder\n    x: Int\nb = strings::Builder()\nb.WriteString(\"abc\")\n"
	for _, tt := range []struct{ expr, want string }{
		{`b`, "strings::Builder(len=3)"},
		{`bytes::Buffer("abc".Bytes())`, "bytes::Buffer(len=3)"},
		{`fs::Open("a.txt")`, `fs::File("a.txt")`},
		{`fs::Stat("a.txt")`, `fs::FileInfo(Name: "a.txt", Size: 3, IsDir: false, ModTime: `},
		{`fs::ReadDir(".")[0]`, `fs::DirEntry(Name: "a.txt", IsDir: false)`},
		{`signal::Interrupt`, "signal::Interrupt"},
		{`term::Stdin`, "term::Stdin"},
		{`term::Both`, "term::Both"},
		{`term::MakeRaw()`, "term::State(active)"},
		{`W(Builder: b, x: 1)`, "strings::Builder(len=3)"},
		{`W(W(Builder: b, x: 1), x: 2)`, "strings::Builder(len=3)"},
		{`(b, {1: b})`, "(strings::Builder(len=3), {1: strings::Builder(len=3)})"},
	} {
		t.Run(tt.expr, func(t *testing.T) {
			mock := &mockTermBackend{ttyFDs: map[int]bool{0: true, 1: true}}
			code := prelude + "x = " + tt.expr + "\ndef f(a): a - 1\nprint x\nprint f(x)\n"
			out, _, err := evalTermScript(t, code, mock, strings.NewReader(""))
			if !strings.HasPrefix(out, tt.want) || err == nil || !strings.Contains(err.Error(), "operation "+out+" - 1") {
				t.Errorf("output = %q, error = %v, want %q", out, err, tt.want)
			}
		})
	}
}

// A struct that a host program copies from a handle is still that handle.
func TestDiagnosticShowsCopiedHandle(t *testing.T) {
	c := *builtinHandle(t, "signal", "signal::Interrupt")
	if got := diagString(&c); got != "signal::Interrupt" {
		t.Errorf("diagString = %q", got)
	}
}
