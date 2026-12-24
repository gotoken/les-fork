package types

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// diamonds writes modules a<i> and b<i> for the given number of levels, each of
// which imports both modules of the next level.
func diamonds(t *testing.T, dir string, levels int) {
	t.Helper()
	for i := range levels {
		src := "def V(): Int:\n    return 1\n"
		if i+1 < levels {
			src = fmt.Sprintf("import a%d\nimport b%d\n", i+1, i+1) + src
		}
		for _, name := range []string{"a", "b"} {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s%d.les", name, i)), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Each module is checked once, however many paths lead to it, and a pinned
// version is not checked again.
func TestSharedImportsAreCheckedOnce(t *testing.T) {
	const levels = 20
	dir := t.TempDir()
	diamonds(t, dir, levels)
	checks := 0
	loader := func() *FileModuleLoader {
		fml := NewFileModuleLoader(dir)
		fml.observe = func(string) { checks++ }
		return fml
	}
	versions := map[string]*CheckedModule{}
	first := loader()
	for _, path := range []string{"a0", "b0"} {
		mod, err := first.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		versions[path] = mod.checked
	}
	var walk func(m *CheckedModule)
	walk = func(m *CheckedModule) {
		for path, imported := range m.Imports {
			if old, ok := versions[path]; !ok {
				versions[path] = imported
				walk(imported)
			} else if old != imported {
				t.Fatalf("two versions of %s", path)
			}
		}
	}
	walk(versions["a0"])
	walk(versions["b0"])
	if checks != 2*levels || len(versions) != 2*levels {
		t.Errorf("%d checks, %d versions, want %d", checks, len(versions), 2*levels)
	}

	// As a session does for each module that it runs.
	checks = 0
	for path, v := range versions {
		fml := loader()
		fml.Pin(v.Imports)
		for imported, want := range v.Imports {
			mod, err := fml.Load(imported)
			if err != nil || mod.checked != want || !mod.checked.Same(want) {
				t.Fatalf("%s imports %s: %v", path, imported, err)
			}
		}
	}
	if checks != 0 {
		t.Errorf("%d checks of pinned versions", checks)
	}
}

// Versions that differ only far down differ.
func TestVersionCoversTheWholeImportTree(t *testing.T) {
	dir := t.TempDir()
	diamonds(t, dir, 5)
	load := func() *CheckedModule {
		mod, err := NewFileModuleLoader(dir).Load("a0")
		if err != nil {
			t.Fatal(err)
		}
		return mod.checked
	}
	before, again := load(), load()
	if !before.Same(again) {
		t.Error("the same files give another version")
	}
	if err := os.WriteFile(filepath.Join(dir, "b4.les"), []byte("def V(): Int:\n    return 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if after := load(); before.Sum != after.Sum || before.Same(after) {
		t.Error("a change far down is not seen")
	}
}
