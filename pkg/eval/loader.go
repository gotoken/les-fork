package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"les/pkg/elab"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

// FileModuleLoader loads and executes other .les files as modules.
type FileModuleLoader struct {
	baseDir   string
	catalog   *elab.Catalog
	parentEnv *Environment
	cache     map[string]*ModuleValue // by import path
	files     map[string]*ModuleValue // by file; Name is only the declared one
	loading   map[string]bool         // circular import detection
}

func NewFileModuleLoader(baseDir string) *FileModuleLoader {
	return &FileModuleLoader{
		baseDir: baseDir,
		cache:   make(map[string]*ModuleValue),
		files:   make(map[string]*ModuleValue),
		loading: make(map[string]bool),
	}
}

func (fml *FileModuleLoader) SetParentEnv(env *Environment) {
	fml.parentEnv = env
}

// setTypeCatalog opts into module elaboration. Use the same catalog with the
// caller's static loader and install it before loading any modules.
func (fml *FileModuleLoader) setTypeCatalog(c *elab.Catalog) { fml.catalog = c }

// Load loads the module from path (e.g. "math" -> baseDir/math.les or baseDir/math/module.les).
func (fml *FileModuleLoader) Load(modPath string) (*ModuleValue, error) {
	if mod, ok := fml.cache[modPath]; ok {
		return mod, nil
	}

	if fml.loading[modPath] {
		return nil, fmt.Errorf("circular import detected for module '%s'", modPath)
	}
	fml.loading[modPath] = true
	defer func() {
		delete(fml.loading, modPath)
	}()

	// Resolve file path
	targetFile := filepath.Join(fml.baseDir, modPath+".les")
	if _, err := os.Stat(targetFile); os.IsNotExist(err) {
		// Try directory module: modPath/main.les or modPath/module.les
		targetFile = filepath.Join(fml.baseDir, modPath, "module.les")
		if _, err2 := os.Stat(targetFile); os.IsNotExist(err2) {
			targetFile = filepath.Join(fml.baseDir, modPath, "main.les")
			if _, err3 := os.Stat(targetFile); os.IsNotExist(err3) {
				return nil, fmt.Errorf("module file not found: '%s.les' or '%s/module.les'", modPath, modPath)
			}
		}
	}

	// Import paths that lead to the same file share one initialized module.
	fileID := moduleFileID(targetFile)
	if file, ok := fml.files[fileID]; ok {
		return fml.addModule(modPath, file), nil
	}

	contentBytes, err := os.ReadFile(targetFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read module file %s: %w", targetFile, err)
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

	// Execute module in dedicated isolated environment chained to parentEnv
	modEnv := NewEnvironment(fml.parentEnv)
	modEnv.Loader = fml.Load
	modEnv.Filename = targetFile
	modEnv.Set("scriptName", StringValue(targetFile))

	modInf := types.NewInferencer()
	staticLoader := types.NewFileModuleLoader(fml.baseDir)
	modInf.SetModuleLoader(staticLoader.Load)
	// A module has its own AST and no caller type-parameter bindings.
	modEnv.setTypeInfo(nil)
	if fml.catalog != nil {
		modInf.SetDeclarationSource(targetFile, modName, contentBytes)
		modInf.EnableTypeEvidence()
		if err := modInf.InferProgram(prog); err != nil {
			return nil, fmt.Errorf("type error in checked module '%s': %w", modName, err)
		}
		modEnv.setTypeInfo(fml.catalog.Elaborate(modInf))
	} else {
		// Keep the unchecked evaluator's original inference behavior, even
		// when inference fails. No nominal evidence is constructed.
		modInf.UseLegacyEvaluation()
		staticLoader.UseLegacyEvaluation()
		_ = modInf.InferProgram(prog)
	}
	modEnv.Inferencer = modInf

	for _, stmt := range prog.Body {
		if _, err := modEnv.evalStmt(stmt); err != nil {
			return nil, fmt.Errorf("runtime error in module '%s': %w", modName, FormatRuntimeError(modEnv.Filename, stmt.Pos(), err))
		}
	}

	// Collect exported members: uppercase identifiers only
	exports := make(map[string]Value)
	for name, val := range modEnv.store {
		if len(name) > 0 && name[0] >= 'A' && name[0] <= 'Z' {
			if idv, ok := val.(*InterfaceDefValue); ok && idv.ModuleName == "" {
				idv.ModuleName = modPath
			}
			exports[name] = val
		}
	}

	file := &ModuleValue{Name: prog.ModuleName, Exports: exports}
	fml.files[fileID] = file
	return fml.addModule(modPath, file), nil
}

// addModule records file as the module that modPath leads to.
func (fml *FileModuleLoader) addModule(modPath string, file *ModuleValue) *ModuleValue {
	mod := &ModuleValue{Name: file.Name, Exports: file.Exports}
	if mod.Name == "" {
		mod.Name = filepath.Base(modPath)
	}
	fml.cache[modPath] = mod
	return mod
}

// moduleFileID identifies a module file as the type checker does for struct
// types: by absolute path, with symlinks resolved when possible.
func moduleFileID(file string) string {
	if abs, err := filepath.Abs(file); err == nil {
		file = abs
	}
	if real, err := filepath.EvalSymlinks(file); err == nil {
		return real
	}
	return file
}
