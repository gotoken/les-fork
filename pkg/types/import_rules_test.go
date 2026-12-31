package types

import (
	"slices"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
)

func parseImports(t *testing.T, src string) *ast.Program {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse %q: %v", src, p.Errors())
	}
	return prog
}

// stubModules loads any path as a module whose V is a String; "no..." fails.
func stubModules(calls *[]string) func(string) (*ModuleType, error) {
	return func(path string) (*ModuleType, error) {
		*calls = append(*calls, path)
		if strings.HasPrefix(path, "no") {
			return nil, &moduleMissing{path}
		}
		return &ModuleType{Name: path[strings.LastIndex(path, "/")+1:], Exports: map[string]Type{"V": TypeString}}, nil
	}
}

type moduleMissing struct{ path string }

func (e *moduleMissing) Error() string { return "no module " + e.path }

// Each input of an inferencer belongs to one file. A rejected input leaves no
// names and no uses behind.
func TestImportRulesAcrossInputs(t *testing.T) {
	type input struct{ src, err string } // err "" means accepted
	for _, tc := range []struct {
		name   string
		inputs []input
	}{
		{"nested import", []input{
			{"import \"p/x\" as m\nif true:\n    import b\n", "import must be at the top level"},
			{"import \"q/x\" as m\n", ""},
			// The rejected input is counted.
			{"import \"p/x\" as m\n", "'m' already names module \"q/x\" imported at line 1 (input 2)"},
		}},
		{"clash", []input{
			{"import \"p/x\" as m\n", ""},
			{"import \"q/x\" as n\nimport \"q/x\" as m\n", "'m' already names module \"p/x\" imported at line 1 (input 1)"},
			{"import b as n\n", ""},
		}},
		{"type error after an import", []input{
			{"import \"p/x\" as m\nn: Int = m::V\n", "type mismatch"},
			{"import \"q/x\" as m\n", ""},
		}},
		{"failed load", []input{
			{"import nox as m\n", "no module nox"},
			{"import x as m\n", ""},
		}},
		{"built-in used by a rejected input", []input{
			{"math::Abs(1)\nbad: Int = \"\"\n", "type mismatch"},
			{"import \"a/x\" as math\n", ""},
		}},
		{"built-in used by an accepted input", []input{
			{"math::Abs(1)\n", ""},
			{"import \"a/x\" as math\n", "'math' was already used for the built-in module at line 1 (input 1)"},
		}},
		{"use before import is rejected at once", []input{
			{"def f(): b::V\n", "module 'b' not found or not imported"},
			{"import b\ns: String = b::V\n", ""},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			inf := NewInferencer()
			inf.SetModuleLoader(stubModules(&calls))
			for _, in := range tc.inputs {
				err := inf.InferProgram(parseImports(t, in.src))
				if in.err == "" && err != nil || in.err != "" && (err == nil || !strings.Contains(err.Error(), in.err)) {
					t.Fatalf("%q: error %v, want %q", in.src, err, in.err)
				}
			}
		})
	}
}

func TestImportRulesAndTheLoader(t *testing.T) {
	for _, tc := range []struct {
		name, src, err string
		calls          []string
	}{
		{name: "one call per import", src: "import x\nimport x as y\nimport \"a/b\"\n", calls: []string{"x", "x", "a/b"}},
		// Modules are loaded first, but errors come in the order of the file.
		{name: "earlier type error wins", src: "n: Int = \"\"\nimport nox\n", err: "type mismatch", calls: []string{"nox"}},
		{name: "nothing is loaded for a nested import", src: "if true:\n    import x\n", err: "top level"},
		{name: "module registered from Go", src: "import \"a/x\" as host\nimport host as h\nn: Int = h::V\ns: String = host::V\n", calls: []string{"a/x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			inf := NewInferencer()
			inf.SetModuleLoader(stubModules(&calls))
			inf.RegisterModule("host", &ModuleType{Name: "host", Exports: map[string]Type{"V": TypeInt}})
			err := inf.InferProgram(parseImports(t, tc.src))
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Errorf("error %v, want %q", err, tc.err)
			}
			if !slices.Equal(calls, tc.calls) {
				t.Errorf("loader calls %q, want %q", calls, tc.calls)
			}
		})
	}
}
