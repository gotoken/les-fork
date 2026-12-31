package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

// les -c reports every import that is not at the top level. It does not read
// modules, so it cannot report names that stand for two of them.
func TestSyntaxCheckReportsImportPlacement(t *testing.T) {
	stderr := func(src string) (string, error) {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		saved := os.Stderr
		os.Stderr = w
		defer func() { os.Stderr = saved }()
		runErr := runPipeline([]byte(src), "main.les", t.TempDir(), nil, true, false)
		w.Close()
		out, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(out), runErr
	}
	out, err := stderr("def f():\n    import a\n    1\nif false:\n    import b\n")
	if err == nil || strings.Count(out, "Syntax Error: main.les:") != 2 {
		t.Errorf("error %v, stderr %q; want two placement errors", err, out)
	}
	out, err = stderr("import \"p/x\" as m\nimport \"q/x\" as m\n")
	if err != nil || out != "" {
		t.Errorf("error %v, stderr %q; want none", err, out)
	}
}
