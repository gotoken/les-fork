package eval

import (
	"fmt"
	"path"
	"strings"

	"les/pkg/elab"
	"les/pkg/imports"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
	"les/stdlib"
)

// FileModuleLoader loads and executes other .les files as modules.
// A loader with an empty baseDir resolves only bundled standard library modules.
type FileModuleLoader struct {
	baseDir     string
	searchDir   string // absolute baseDir, fixed when the loader is made
	catalog     *elab.Catalog
	parentEnv   *Environment
	cache       map[string]*ModuleValue
	byCanonical map[string]*ModuleValue
	loading     map[string]bool // circular import detection keyed by canonical path
}

func NewFileModuleLoader(baseDir string) *FileModuleLoader {
	return &FileModuleLoader{
		baseDir:     baseDir,
		searchDir:   types.AbsSearchDir(baseDir),
		cache:       make(map[string]*ModuleValue),
		byCanonical: make(map[string]*ModuleValue),
		loading:     make(map[string]bool),
	}
}

// NewStdlibModuleLoader returns a loader restricted to bundled std/ modules.
func NewStdlibModuleLoader() *FileModuleLoader {
	return NewFileModuleLoader("")
}

func (fml *FileModuleLoader) stdlibOnlyLoader() *FileModuleLoader {
	return &FileModuleLoader{
		baseDir:     "",
		catalog:     fml.catalog,
		parentEnv:   fml.parentEnv,
		cache:       make(map[string]*ModuleValue),
		byCanonical: fml.byCanonical,
		loading:     fml.loading,
	}
}

func (fml *FileModuleLoader) SetParentEnv(env *Environment) {
	fml.parentEnv = env
}

// setTypeCatalog opts into module elaboration. Use the same catalog with the
// caller's static loader and install it before loading any modules.
func (fml *FileModuleLoader) setTypeCatalog(c *elab.Catalog) { fml.catalog = c }

// describe says which module Load would return for modPath, without running it.
func (fml *FileModuleLoader) describe(modPath string) imports.Target {
	if mod, ok := fml.cache[modPath]; ok {
		return moduleTarget(mod)
	}
	return types.DescribeModule(fml.baseDir, fml.searchDir, modPath)
}

// Load loads the module from path (e.g. "std/yaml" or "math" -> baseDir/math.les).
func (fml *FileModuleLoader) Load(modPath string) (*ModuleValue, error) {
	if fml.cache != nil {
		if mod, ok := fml.cache[modPath]; ok {
			return mod, nil
		}
	}

	if fml.byCanonical == nil {
		fml.byCanonical = make(map[string]*ModuleValue)
	}
	if fml.loading == nil {
		fml.loading = make(map[string]bool)
	}

	var (
		targetFile   string
		canonicalKey string
		contentBytes []byte
		isStdlib     bool
		cached       bool
		err          error
	)

	if stdlib.IsStdlibPath(modPath) {
		isStdlib = true
		var entry string
		targetFile, entry, err = stdlib.ResolvePath(modPath)
		if err != nil {
			return nil, err
		}
		canonicalKey = targetFile
		if mod, ok := fml.byCanonical[canonicalKey]; ok {
			if fml.cache != nil {
				fml.cache[modPath] = mod
			}
			return mod, nil
		}
		if fml.loading[canonicalKey] {
			return nil, fmt.Errorf("circular import detected for module '%s'", modPath)
		}
		contentBytes, err = stdlib.Read(entry)
		if err != nil {
			return nil, err
		}
	} else {
		isCached := func(key string) bool {
			_, ok := fml.byCanonical[key]
			return ok || fml.loading[key]
		}
		targetFile, canonicalKey, contentBytes, cached, err = types.ReadLocalModuleFileAt(fml.baseDir, fml.searchDir, modPath, isCached)
		if err != nil {
			return nil, err
		}
		if cached {
			if mod, ok := fml.byCanonical[canonicalKey]; ok {
				if fml.cache != nil {
					fml.cache[modPath] = mod
				}
				return mod, nil
			}
			if fml.loading[canonicalKey] {
				return nil, fmt.Errorf("circular import detected for module '%s'", modPath)
			}
		}
	}

	fml.loading[canonicalKey] = true
	defer func() {
		delete(fml.loading, canonicalKey)
	}()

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
		modName = path.Base(modPath)
	}

	// Execute module in dedicated isolated environment chained to parentEnv.
	// Bundled std/ modules receive a stdlib-only sub-loader so they cannot load
	// files from the caller's baseDir.
	var (
		subEvalLoader   *FileModuleLoader
		subStaticLoader *types.FileModuleLoader
	)
	if isStdlib {
		subEvalLoader = fml.stdlibOnlyLoader()
		subStaticLoader = types.NewStdlibModuleLoader()
	} else {
		subEvalLoader = fml
		subStaticLoader = types.NewFileModuleLoaderAt(fml.baseDir, fml.searchDir)
	}

	modEnv := NewEnvironment(fml.parentEnv)
	modEnv.Loader = subEvalLoader.Load
	modEnv.describe = subEvalLoader.describe
	modEnv.Filename = targetFile
	modEnv.Set("scriptName", StringValue(targetFile))
	if err := modEnv.checkImports(prog); err != nil {
		return nil, fmt.Errorf("import error in module '%s': %w", modName, err)
	}

	modInf := types.NewInferencer()
	modInf.SetModuleLoader(subStaticLoader.Load)
	// A module has its own AST and no caller type-parameter bindings.
	modEnv.setTypeInfo(nil)
	if fml.catalog != nil {
		if isStdlib {
			modInf.SetVirtualDeclarationSource(targetFile, modName, contentBytes)
		} else {
			modInf.SetDeclarationSource(canonicalKey, modName, contentBytes)
		}
		modInf.EnableTypeEvidence()
		if err := modInf.InferProgram(prog); err != nil {
			return nil, fmt.Errorf("type error in checked module '%s': %w", modName, err)
		}
		modEnv.setTypeInfo(fml.catalog.Elaborate(modInf))
	} else {
		// Keep the unchecked evaluator's original inference behavior, even
		// when inference fails. No nominal evidence is constructed.
		modInf.UseLegacyEvaluation()
		subStaticLoader.UseLegacyEvaluation()
		_ = modInf.InferProgram(prog)
	}
	modEnv.Inferencer = modInf

	for _, stmt := range prog.Body {
		if _, err := modEnv.evalTopLevel(stmt); err != nil {
			return nil, fmt.Errorf("runtime error in module '%s': %w", modName, FormatRuntimeError(modEnv.Filename, stmt.Pos(), err))
		}
	}

	// Collect exported members: uppercase identifiers only
	exports := make(map[string]Value)
	for name, val := range modEnv.store {
		if len(name) > 0 && name[0] >= 'A' && name[0] <= 'Z' {
			exports[name] = val
		}
	}

	modVal := &ModuleValue{
		Name:    modName,
		Exports: exports,
		id:      canonicalKey,
	}

	fml.byCanonical[canonicalKey] = modVal
	if fml.cache != nil {
		fml.cache[modPath] = modVal
	}
	return modVal, nil
}
