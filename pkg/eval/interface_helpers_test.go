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
