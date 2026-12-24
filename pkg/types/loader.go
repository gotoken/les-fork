package types

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typeid"
)

// FileModuleLoader loads other .les files and infers their exported types.
type FileModuleLoader struct {
	baseDir          string
	legacyEvaluation bool
	cache            map[string]*ModuleType
	loading          map[string]bool // circular import detection
	pinned           map[string]*CheckedModule
	observe          func(path string) // used by tests: a module is checked
}

func NewFileModuleLoader(baseDir string) *FileModuleLoader {
	return &FileModuleLoader{
		baseDir: baseDir,
		cache:   make(map[string]*ModuleType),
		loading: make(map[string]bool),
	}
}

// UseLegacyEvaluation preserves the original static loader's module/name types.
func (fml *FileModuleLoader) UseLegacyEvaluation() { fml.legacyEvaluation = true }

// Load resolves, parses, and type-checks a module, returning its ModuleType with exported symbols.
func (fml *FileModuleLoader) Load(modPath string) (*ModuleType, error) {
	if mod, ok := fml.cache[modPath]; ok {
		return mod, nil
	}
	if v := fml.pinned[modPath]; v != nil && v.module != nil {
		fml.cache[modPath] = v.module
		return v.module, nil
	}

	if fml.loading[modPath] {
		return nil, fmt.Errorf("circular import detected for module '%s'", modPath)
	}
	fml.loading[modPath] = true
	defer func() {
		delete(fml.loading, modPath)
	}()

	targetFile, contentBytes, err := readModule(fml.baseDir, modPath)
	if err != nil {
		return nil, err
	}

	// Lex & Parse
	l := lexer.NewLexer(string(contentBytes))
	p := parser.NewParser(l)
	p.SetFilename(targetFile)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("syntax error in module '%s': %s", modPath, strings.Join(p.Errors(), "; "))
	}

	// Module name: explicit declaration or path basename
	modName := prog.ModuleName
	if modName == "" {
		modName = filepath.Base(modPath)
	}

	if fml.observe != nil {
		fml.observe(modPath)
	}

	// Type inference in dedicated module inferencer
	modInf := NewInferencer()
	if fml.legacyEvaluation {
		modInf.UseLegacyEvaluation()
	}
	modInf.SetDeclarationSource(targetFile, modName, contentBytes)
	modInf.SetModuleLoader(fml.Load)
	if err := modInf.InferProgram(prog); err != nil {
		return nil, fmt.Errorf("type error in module '%s': %w", modName, err)
	}

	// Collect exported members: uppercase identifiers [A-Z]
	exports := make(map[string]Type)
	typesMap := make(map[string]Type)
	for name, typ := range modInf.scope.bindings {
		if len(name) > 0 && name[0] >= 'A' && name[0] <= 'Z' {
			exports[name] = typ
			if modInf.scope.typeNames[name] {
				switch typ.(type) {
				case *StructType, *InterfaceType:
					typesMap[name] = typ
				}
			}
		}
	}

	modVal := &ModuleType{
		Name:    modName,
		Exports: exports,
		Types:   typesMap,
		checked: &CheckedModule{Path: modPath, File: targetFile, Content: contentBytes, Sum: sha256.Sum256(contentBytes), Imports: modInf.imports},
	}
	modVal.checked.module = modVal
	modVal.checked.seal()

	fml.cache[modPath] = modVal
	return modVal, nil
}

// canonicalModulePath returns the identity of a module file: its absolute
// path with symlinks resolved when possible. It does not depend on the import
// path or alias used to reach the module.
func canonicalModulePath(file string) string {
	abs, err := filepath.Abs(file)
	if err != nil {
		return filepath.Clean(file)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// SetDeclarationSource sets the exact immutable module input for the next
// inference. Independent loaders use the same canonical path and content.
func (inf *Inferencer) SetDeclarationSource(file, moduleName string, content []byte) {
	inf.declModule = canonicalModulePath(file)
	inf.declModuleName = moduleName
	inf.unit = typeid.FileUnit(inf.declModule, content)
	inf.declFilePending = true
}

// readModule finds and reads the file of the module at modPath.
func readModule(baseDir, modPath string) (string, []byte, error) {
	// Resolve file path
	targetFile := filepath.Join(baseDir, modPath+".les")
	if _, err := os.Stat(targetFile); os.IsNotExist(err) {
		// Try directory module: modPath/module.les or modPath/main.les
		targetFile = filepath.Join(baseDir, modPath, "module.les")
		if _, err2 := os.Stat(targetFile); os.IsNotExist(err2) {
			targetFile = filepath.Join(baseDir, modPath, "main.les")
			if _, err3 := os.Stat(targetFile); os.IsNotExist(err3) {
				return "", nil, fmt.Errorf("module file not found: '%s.les' or '%s/module.les'", modPath, modPath)
			}
		}
	}

	contentBytes, err := os.ReadFile(targetFile)
	if err != nil {
		return "", nil, fmt.Errorf("failed to read module file %s: %w", targetFile, err)
	}

	return targetFile, contentBytes, nil
}
