package eval

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// writeFiles writes files under a new directory and makes it the working
// directory until the test ends.
func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for name, src := range files {
		name = filepath.FromSlash(name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func parseMain(t *testing.T, src string) *ast.Program {
	t.Helper()
	p := parser.NewParser(lexer.NewLexer(src))
	p.SetFilename("main.les")
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse: %v", p.Errors())
	}
	return prog
}

// runFiles runs src as main.les in the working directory, the way the command
// does when checked, or with EvalProgram alone.
func runFiles(t *testing.T, src, stdin string, checked bool) (string, error) {
	t.Helper()
	prog := parseMain(t, src)
	var out bytes.Buffer
	ev := NewEvaluator()
	ev.SetOutput(&out)
	ev.SetInput(strings.NewReader(stdin))
	ev.SetScriptName("main.les")
	var inf *types.Inferencer
	if checked {
		inf = types.NewInferencer()
		inf.EnableTypeEvidence()
		inf.SetModuleLoader(types.NewFileModuleLoader(".").Load)
		if err := inf.InferProgram(prog); err != nil {
			return "", err
		}
	}
	ev.SetFileModuleLoader(NewFileModuleLoader("."))
	var err error
	if checked {
		_, err = ev.EvalCheckedProgram(prog, inf)
	} else {
		_, err = ev.EvalProgram(prog)
	}
	return out.String(), err
}

var runModes = []struct {
	name    string
	checked bool
}{{"checked", true}, {"unchecked", false}}

// A change of the working directory must not move the modules.
func TestImportAfterChdir(t *testing.T) {
	moved := map[string]string{
		"g.les":   "def V() -> Int: 1\n",
		"d/g.les": "def V() -> String: \"zz\"\n",
		"a.les":   "import os\nos::Chdir(\"d\")!\n",
		"w.les":   "import g\ndef G() -> Int: g::V()\n",
	}
	for _, tc := range []struct{ name, src string }{
		{"main", "import os\nos::Chdir(\"d\")!\nimport g\nn: Int = g::V()\nprint n\n"},
		{"module initialization", "import a\nimport g\nn: Int = g::V()\nprint n\n"},
		{"import in a module", "import os\nos::Chdir(\"d\")!\nimport w\nprint w::G()\n"},
	} {
		for _, mode := range runModes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				writeFiles(t, moved)
				out, err := runFiles(t, tc.src, "", mode.checked)
				if err != nil || out != "1" {
					t.Fatalf("output %q, error %v; want \"1\"", out, err)
				}
			})
		}
	}
}

// The search directory is fixed, but file names keep the spelling of the base
// directory. This already held before and must stay.
func TestModuleFileNamesStayRelative(t *testing.T) {
	writeFiles(t, map[string]string{"s/e.les": "N = scriptName\ndef F():\n    1 / 0\n"})
	name := filepath.FromSlash("s/e.les")
	out, err := runFiles(t, "import \"s/e\" as e\nprint e::N\n", "", false)
	if err != nil || out != name {
		t.Fatalf("scriptName = %q, error %v; want %q", out, err, name)
	}
	_, err = runFiles(t, "import \"s/e\" as e\ne::F()\n", "", false)
	if err == nil || !strings.Contains(err.Error(), name+":3:") {
		t.Fatalf("error %v; want a position in %s", err, name)
	}
}

// A loader made from Go also keeps its directory.
func TestLoaderKeepsDirectoryAfterChdir(t *testing.T) {
	writeFiles(t, map[string]string{"g.les": "V = 1\n", "d/g.les": "V = 2\n"})
	fml := NewFileModuleLoader(".")
	fml.SetParentEnv(NewEnvironment(nil))
	t.Chdir("d")
	mod, err := fml.Load("g")
	if err != nil {
		t.Fatal(err)
	}
	if got := Force(mod.Exports["V"]).String(); got != "1" {
		t.Fatalf("V = %s, want 1", got)
	}
}
