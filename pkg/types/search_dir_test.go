package types

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileModuleLoaderKeepsDirectoryAfterChdir(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("d", 0o755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{"g.les": "V = 1\n", "d/g.les": "V = \"zz\"\n"} {
		if err := os.WriteFile(filepath.FromSlash(name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fml := NewFileModuleLoader(".")
	t.Chdir("d")
	mod, err := fml.Load("g")
	if err != nil {
		t.Fatal(err)
	}
	if got := mod.Exports["V"].String(); got != "Int" {
		t.Fatalf("V has type %s, want Int", got)
	}
}
