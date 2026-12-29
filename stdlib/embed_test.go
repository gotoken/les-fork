package stdlib

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestValidateModulePath(t *testing.T) {
	valid := []string{
		"yaml",
		"my_mod",
		"utils/math",
		"a/b/c",
	}
	for _, p := range valid {
		if err := ValidateModulePath(p); err != nil {
			t.Errorf("ValidateModulePath(%q) unexpected error: %v", p, err)
		}
	}

	invalid := []string{
		"",
		"/",
		"/yaml",
		"yaml/",
		"a//b",
		".",
		"..",
		"./yaml",
		"../yaml",
		"a/../b",
		"a/./b",
		"yaml\\sub",
		"..\\yaml",
		"C:/yaml",
		"C:yaml",
		"yaml:stream",
		"ya\x00ml",
	}
	for _, p := range invalid {
		if err := ValidateModulePath(p); err == nil {
			t.Errorf("ValidateModulePath(%q) expected error, got nil", p)
		}
	}
}

func TestResolve(t *testing.T) {
	vpath, data, err := Resolve("std/yaml")
	if err != nil {
		t.Fatalf("Resolve(std/yaml) failed: %v", err)
	}
	if vpath != "stdlib:yaml.les" {
		t.Fatalf("unexpected virtual path: got %q, want %q", vpath, "stdlib:yaml.les")
	}
	if len(data) == 0 || !strings.Contains(string(data), "module yaml") {
		t.Fatalf("unexpected yaml module content length=%d", len(data))
	}

	bad := []string{
		"yaml",
		"std/",
		"std/../yaml",
		"std/..\\yaml",
		"std//yaml",
		"std/C:/yaml",
		"std/nonexistent",
	}
	for _, p := range bad {
		if _, _, err := Resolve(p); err == nil {
			t.Errorf("Resolve(%q) expected error, got nil", p)
		}
	}
}

func TestList(t *testing.T) {
	names, err := List()
	if err != nil {
		t.Fatalf("List() failed: %v", err)
	}
	if !slices.Contains(names, "yaml") {
		t.Fatalf("expected 'yaml' in List(), got %v", names)
	}
}

func TestListModulesExcludesPackageHelpers(t *testing.T) {
	fsys := fstest.MapFS{
		"yaml.les":              &fstest.MapFile{Data: []byte("module yaml\n")},
		"foo/module.les":        &fstest.MapFile{Data: []byte("module foo\n")},
		"foo/helper.les":        &fstest.MapFile{Data: []byte("module helper\n")},
		"foo/internal/sub.les":  &fstest.MapFile{Data: []byte("module sub\n")},
		"bar/main.les":          &fstest.MapFile{Data: []byte("module bar\n")},
		"bar/detail.les":        &fstest.MapFile{Data: []byte("module detail\n")},
		"nested/standalone.les": &fstest.MapFile{Data: []byte("module standalone\n")},
		"README.txt":            &fstest.MapFile{Data: []byte("ignore")},
	}
	names, err := listModules(fsys)
	if err != nil {
		t.Fatalf("listModules failed: %v", err)
	}
	want := []string{"bar", "foo", "nested/standalone", "yaml"}
	if !slices.Equal(names, want) {
		t.Fatalf("listModules mismatch: got %v, want %v", names, want)
	}
}
