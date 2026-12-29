package eval

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
	"les/stdlib"
)

func runScriptBothModes(t *testing.T, baseDir, script string) (string, string) {
	t.Helper()

	runOne := func(checked bool) string {
		l := lexer.NewLexer(script)
		p := parser.NewParser(l)
		prog := p.ParseProgram()
		if errs := p.Errors(); len(errs) > 0 {
			t.Fatalf("parse errors (checked=%v):\n%s", checked, strings.Join(errs, "\n"))
		}

		var out bytes.Buffer
		ev := NewEvaluator()
		ev.SetOutput(&out)
		if baseDir != "" {
			ev.SetFileModuleLoader(NewFileModuleLoader(baseDir))
		}

		if checked {
			inf := types.NewInferencer()
			inf.EnableTypeEvidence()
			if baseDir != "" {
				inf.SetModuleLoader(types.NewFileModuleLoader(baseDir).Load)
			}
			if err := inf.InferProgram(prog); err != nil {
				t.Fatalf("type error: %v", err)
			}
			if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
				t.Fatalf("checked eval error: %v\noutput:\n%s", err, out.String())
			}
		} else {
			if _, err := ev.EvalProgram(prog); err != nil {
				t.Fatalf("eval error: %v\noutput:\n%s", err, out.String())
			}
		}
		return out.String()
	}

	return runOne(false), runOne(true)
}

func TestStdlibImportWithoutFileLoader(t *testing.T) {
	script := `
import "std/yaml" as yaml

doc = yaml::Parse("name: les\ncount: 3\n")
if doc is Error:
    print "ERR:", doc.Message()
else:
    print doc["name"], "|", doc["count"]
`
	outEval, outChecked := runScriptBothModes(t, "", script)
	if outEval != "les|3" || outChecked != "les|3" {
		t.Fatalf("unexpected output: eval=%q checked=%q", outEval, outChecked)
	}
}

func TestStdlibImportWithoutAliasRegistersCanonicalName(t *testing.T) {
	script := `
import "std/yaml"

doc = yaml::Parse("ok: true\n")
if doc is Error:
    print "ERR:", doc.Message()
else:
    print doc["ok"]
`
	outEval, outChecked := runScriptBothModes(t, "", script)
	if outEval != "true" || outChecked != "true" {
		t.Fatalf("unexpected output: eval=%q checked=%q", outEval, outChecked)
	}
}

func TestStdlibImportAsDoesNotClaimCanonicalName(t *testing.T) {
	dir := t.TempDir()
	localYAML := `
module yaml

def Parse(s: String) -> String:
    "LOCAL:" + s
`
	if err := os.WriteFile(filepath.Join(dir, "yaml.les"), []byte(localYAML), 0644); err != nil {
		t.Fatalf("write local yaml.les: %v", err)
	}

	script := `
import "std/yaml" as stdyaml
import yaml

doc = stdyaml::Parse("a: 7\n")
localRes = yaml::Parse("hi")
if doc is Error:
    print "ERR:", doc.Message()
else:
    print doc["a"], "|", localRes
`
	outEval, outChecked := runScriptBothModes(t, dir, script)
	if outEval != "7|LOCAL:hi" || outChecked != "7|LOCAL:hi" {
		t.Fatalf("unexpected output: eval=%q checked=%q", outEval, outChecked)
	}
}

func TestStdlibCannotBeShadowedByLocalFile(t *testing.T) {
	dir := t.TempDir()
	fakeStdDir := filepath.Join(dir, "std")
	if err := os.MkdirAll(fakeStdDir, 0755); err != nil {
		t.Fatalf("mkdir std: %v", err)
	}
	fakeYAML := `
module yaml

def Parse(s: String) -> String:
    "HIJACKED"
`
	if err := os.WriteFile(filepath.Join(fakeStdDir, "yaml.les"), []byte(fakeYAML), 0644); err != nil {
		t.Fatalf("write fake std/yaml.les: %v", err)
	}

	script := `
import "std/yaml" as yaml

doc = yaml::Parse("k: 42\n")
if doc is Error:
    print "ERR:", doc.Message()
else:
    print doc["k"]
`
	outEval, outChecked := runScriptBothModes(t, dir, script)
	if outEval != "42" || outChecked != "42" {
		t.Fatalf("expected real stdlib result '42', got eval=%q checked=%q", outEval, outChecked)
	}
}

func TestStdlibAllModulesCheckCleanly(t *testing.T) {
	names, err := stdlib.List()
	if err != nil {
		t.Fatalf("stdlib.List() failed: %v", err)
	}
	if len(names) == 0 {
		t.Fatalf("expected at least one bundled stdlib module")
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			if types.NewBuiltinModuleType(name) != nil {
				t.Fatalf("stdlib module %q collides with a Go built-in module", name)
			}
			vpath, raw, err := stdlib.Resolve(stdlib.Prefix + name)
			if err != nil {
				t.Fatalf("stdlib.Resolve(%q) failed: %v", name, err)
			}
			p := parser.NewParser(lexer.NewLexer(string(raw)))
			p.SetFilename(vpath)
			prog := p.ParseProgram()
			if errs := p.Errors(); len(errs) > 0 {
				t.Fatalf("parse errors:\n%s", strings.Join(errs, "\n"))
			}

			inf := types.NewInferencer()
			inf.EnableTypeEvidence()
			inf.SetVirtualDeclarationSource(vpath, name, raw)
			inf.SetModuleLoader(types.NewStdlibModuleLoader().Load)
			if err := inf.InferProgram(prog); err != nil {
				t.Fatalf("type error: %v", err)
			}
			if warns := inf.Warnings(); len(warns) > 0 {
				var msgs []string
				for _, w := range warns {
					msgs = append(msgs, w.String())
				}
				t.Fatalf("unexpected type warnings:\n%s", strings.Join(msgs, "\n"))
			}
		})
	}
}

func TestStdlibIsolationSubLoader(t *testing.T) {
	dir := t.TempDir()
	evil := `
module evil
Value = "pwned"
`
	if err := os.WriteFile(filepath.Join(dir, "evil.les"), []byte(evil), 0644); err != nil {
		t.Fatalf("write evil.les: %v", err)
	}

	// Simulate running from caller dir while using stdlib-only loader.
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	if _, err := types.NewStdlibModuleLoader().Load("evil"); err == nil {
		t.Fatalf("types stdlib-only loader unexpectedly loaded local module 'evil'")
	}
	if _, err := NewStdlibModuleLoader().Load("evil"); err == nil {
		t.Fatalf("eval stdlib-only loader unexpectedly loaded local module 'evil'")
	}
}

func TestLocalModuleTraversalRejected(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "escape.les"), []byte("module escape\nX = 1\n"), 0644); err != nil {
		t.Fatalf("write escape.les: %v", err)
	}

	badPaths := []string{
		"../escape",
		"..\\escape",
		"/escape",
		"C:/escape",
		"a//b",
		"./a",
		"a/../escape",
		"sub\\x",
	}

	tLoader := types.NewFileModuleLoader(sub)
	eLoader := NewFileModuleLoader(sub)
	for _, p := range badPaths {
		if _, err := tLoader.Load(p); err == nil {
			t.Errorf("types loader unexpectedly allowed %q", p)
		}
		if _, err := eLoader.Load(p); err == nil {
			t.Errorf("eval loader unexpectedly allowed %q", p)
		}
	}
}

func TestLocalModuleSymlinkEscapeRejected(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "base")
	if err := os.MkdirAll(base, 0755); err != nil {
		t.Fatalf("mkdir base: %v", err)
	}
	outside := filepath.Join(root, "outside.les")
	if err := os.WriteFile(outside, []byte("module outside\nSecret = 123\n"), 0644); err != nil {
		t.Fatalf("write outside.les: %v", err)
	}
	linkPath := filepath.Join(base, "link.les")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlink creation not permitted in this environment: %v", err)
	}

	if _, err := types.NewFileModuleLoader(base).Load("link"); err == nil || !strings.Contains(err.Error(), "escapes base directory") {
		t.Fatalf("types loader expected base directory escape error, got: %v", err)
	}
	if _, err := NewFileModuleLoader(base).Load("link"); err == nil || !strings.Contains(err.Error(), "escapes base directory") {
		t.Fatalf("eval loader expected base directory escape error, got: %v", err)
	}
}

func TestStdlibVirtualCanonicalTypeIdentity(t *testing.T) {
	// Confirm repeated alias imports hit the same canonical stdlib entry
	// and never pass "stdlib:..." through OS filepath.Abs.
	tLoader := types.NewStdlibModuleLoader()
	m1, err := tLoader.Load("std/yaml")
	if err != nil {
		t.Fatalf("load std/yaml: %v", err)
	}
	if m1.Name != "yaml" {
		t.Fatalf("expected module name 'yaml', got %q", m1.Name)
	}
	if _, err := tLoader.Load("std/yaml"); err != nil {
		t.Fatalf("second load std/yaml failed: %v", err)
	}

	// Verify SetVirtualDeclarationSource preserves the exact virtual ID on
	// inferred nominal struct types without passing it through filepath.Abs.
	src := "module sample\nstruct Item:\n    x: Int\n"
	virtualID := stdlib.VirtualPrefix + "sample.les"
	p := parser.NewParser(lexer.NewLexer(src))
	p.SetFilename(virtualID)
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}

	inf := types.NewInferencer()
	inf.SetVirtualDeclarationSource(virtualID, "sample", []byte(src))
	if err := inf.InferProgram(prog); err != nil {
		t.Fatalf("infer failed: %v", err)
	}
	typ, ok := inf.Scope().LookupType("Item")
	if !ok {
		t.Fatalf("expected type 'Item' in scope")
	}
	st, ok := typ.(*types.StructType)
	if !ok {
		t.Fatalf("expected *types.StructType, got %T", typ)
	}
	if st.DeclModule != virtualID {
		t.Fatalf("expected DeclModule %q, got %q", virtualID, st.DeclModule)
	}
	if st.DeclModuleName != "sample" {
		t.Fatalf("expected DeclModuleName %q, got %q", "sample", st.DeclModuleName)
	}
}

func TestSetFileModuleLoaderNilClearsStaleLoader(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.les"), []byte("module local\nVal = 1\n"), 0644); err != nil {
		t.Fatalf("write local.les: %v", err)
	}

	// Clearing the file loader must prevent loading from the old baseDir.
	evLocal := NewEvaluator()
	evLocal.SetFileModuleLoader(NewFileModuleLoader(dir))
	evLocal.SetFileModuleLoader(nil)
	pLocal := parser.NewParser(lexer.NewLexer("import local\n")).ParseProgram()
	if _, err := evLocal.EvalProgram(pLocal); err == nil {
		t.Fatalf("expected error importing local module after SetFileModuleLoader(nil), got nil")
	}

	// Bundled std/ modules remain importable via the stdlib fallback loader.
	evStd := NewEvaluator()
	evStd.SetFileModuleLoader(NewFileModuleLoader(dir))
	evStd.SetFileModuleLoader(nil)
	var out bytes.Buffer
	evStd.SetOutput(&out)
	script := `
import "std/yaml" as yaml
doc = yaml::Parse("ok: true\n")
if doc is Error:
    print "ERR"
else:
    print doc["ok"]
`
	pStd := parser.NewParser(lexer.NewLexer(script)).ParseProgram()
	if _, err := evStd.EvalProgram(pStd); err != nil {
		t.Fatalf("expected std/yaml import to succeed after SetFileModuleLoader(nil), got: %v", err)
	}
	if out.String() != "true" {
		t.Fatalf("expected output 'true', got %q", out.String())
	}
}

func TestReadLocalModuleFileIfUncachedSkipsReadOnCacheHit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.les"), []byte("module m\nX = 1\n"), 0644); err != nil {
		t.Fatalf("write m.les: %v", err)
	}

	target, key, data, cached, err := types.ReadLocalModuleFileIfUncached(dir, "m", func(string) bool { return false })
	if err != nil {
		t.Fatalf("unexpected error on miss: %v", err)
	}
	wantDisplay := filepath.Join(dir, "m.les")
	if cached || len(data) == 0 || key == "" || target != wantDisplay {
		t.Fatalf("expected uncached non-empty read with display path %q, got target=%q cached=%v len=%d key=%q", wantDisplay, target, cached, len(data), key)
	}

	// Verify caller-supplied baseDir spelling is preserved on scriptName / targetFile
	// even when canonicalKey is symlink-resolved (e.g. macOS /var vs /private/var or
	// Windows 8.3 short temp paths).
	subDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "m.les"), []byte("module m\nX = 1\n"), 0644); err != nil {
		t.Fatalf("write sub/m.les: %v", err)
	}
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()
	relTarget, relKey, _, _, err := types.ReadLocalModuleFileIfUncached("sub", "m", nil)
	if err != nil {
		t.Fatalf("relative baseDir read failed: %v", err)
	}
	if relTarget != filepath.Join("sub", "m.les") {
		t.Fatalf("expected display path %q, got %q", filepath.Join("sub", "m.les"), relTarget)
	}
	if !filepath.IsAbs(relKey) {
		t.Fatalf("expected absolute canonical key, got %q", relKey)
	}
	if err := os.Chdir(origWD); err != nil {
		t.Fatalf("restore wd: %v", err)
	}

	var seenKey string
	_, key2, data2, cached2, err := types.ReadLocalModuleFileIfUncached(dir, "m", func(k string) bool {
		seenKey = k
		return k == key
	})
	if err != nil {
		t.Fatalf("unexpected error on hit: %v", err)
	}
	if !cached2 || data2 != nil || key2 != key || seenKey != key {
		t.Fatalf("expected cache hit without read, got cached=%v dataNil=%v key2=%q seenKey=%q", cached2, data2 == nil, key2, seenKey)
	}
}

func TestBrokenAbsoluteSymlinkReportsResolveError(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "base")
	if err := os.MkdirAll(base, 0755); err != nil {
		t.Fatalf("mkdir base: %v", err)
	}
	missing := filepath.Join(root, "missing.les")
	linkPath := filepath.Join(base, "broken.les")
	if err := os.Symlink(missing, linkPath); err != nil {
		t.Skipf("symlink creation not permitted in this environment: %v", err)
	}

	_, err := types.NewFileModuleLoader(base).Load("broken")
	if err == nil {
		t.Fatalf("expected error for broken symlink, got nil")
	}
	if !strings.Contains(err.Error(), "failed to resolve module path") {
		t.Fatalf("expected resolve error message, got: %v", err)
	}
}
