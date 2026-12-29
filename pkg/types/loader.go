package types

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typeid"
	"les/stdlib"
)

// FileModuleLoader loads other .les files and infers their exported types.
// A loader with an empty baseDir resolves only bundled standard library modules.
type FileModuleLoader struct {
	baseDir          string
	legacyEvaluation bool
	cache            map[string]*ModuleType
	byCanonical      map[string]*ModuleType
	loading          map[string]bool // circular import detection keyed by canonical path
}

func NewFileModuleLoader(baseDir string) *FileModuleLoader {
	return &FileModuleLoader{
		baseDir:     baseDir,
		cache:       make(map[string]*ModuleType),
		byCanonical: make(map[string]*ModuleType),
		loading:     make(map[string]bool),
	}
}

// NewStdlibModuleLoader returns a loader restricted to bundled std/ modules.
func NewStdlibModuleLoader() *FileModuleLoader {
	return NewFileModuleLoader("")
}

func (fml *FileModuleLoader) stdlibOnlyLoader() *FileModuleLoader {
	return &FileModuleLoader{
		baseDir:          "",
		legacyEvaluation: fml.legacyEvaluation,
		cache:            make(map[string]*ModuleType),
		byCanonical:      fml.byCanonical,
		loading:          fml.loading,
	}
}

// UseLegacyEvaluation preserves the original static loader's module/name types.
func (fml *FileModuleLoader) UseLegacyEvaluation() { fml.legacyEvaluation = true }

// isWithinBase reports whether realTarget resides strictly inside realBase.
func isWithinBase(realBase, realTarget string) bool {
	rel, err := filepath.Rel(realBase, realTarget)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ResolveLocalModuleFile validates modPath and locates a module file inside baseDir,
// rejecting path traversal attempts and symlink escapes outside baseDir.
func ResolveLocalModuleFile(baseDir, modPath string) (targetFile, canonicalKey string, err error) {
	if baseDir == "" {
		return "", "", fmt.Errorf("module not found: '%s' (no base directory configured)", modPath)
	}
	if err := stdlib.ValidateModulePath(modPath); err != nil {
		return "", "", err
	}

	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", "", fmt.Errorf("failed to resolve base directory %q: %w", baseDir, err)
	}
	realBase := absBase
	if resolved, err := filepath.EvalSymlinks(absBase); err == nil {
		realBase = resolved
	}

	nativeRel := filepath.FromSlash(modPath)
	candidates := []string{
		filepath.Join(absBase, nativeRel+".les"),
		filepath.Join(absBase, nativeRel, "module.les"),
		filepath.Join(absBase, nativeRel, "main.les"),
	}

	for _, cand := range candidates {
		info, statErr := os.Stat(cand)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			return "", "", fmt.Errorf("failed to stat module file '%s': %w", modPath, statErr)
		}
		if info.IsDir() {
			continue
		}
		realTarget := canonicalModulePath(cand)
		if !isWithinBase(realBase, realTarget) {
			return "", "", fmt.Errorf("invalid module path '%s': escapes base directory", modPath)
		}
		return realTarget, realTarget, nil
	}

	return "", "", fmt.Errorf("module file not found: '%s.les' or '%s/module.les'", modPath, modPath)
}

// Load resolves, parses, and type-checks a module, returning its ModuleType with exported symbols.
func (fml *FileModuleLoader) Load(modPath string) (*ModuleType, error) {
	if fml.cache != nil {
		if mod, ok := fml.cache[modPath]; ok {
			return mod, nil
		}
	}

	var (
		targetFile   string
		canonicalKey string
		contentBytes []byte
		isStdlib     bool
		err          error
	)

	if stdlib.IsStdlibPath(modPath) {
		isStdlib = true
		targetFile, contentBytes, err = stdlib.Resolve(modPath)
		if err != nil {
			return nil, err
		}
		canonicalKey = targetFile
	} else {
		targetFile, canonicalKey, err = ResolveLocalModuleFile(fml.baseDir, modPath)
		if err != nil {
			return nil, err
		}
	}

	if fml.byCanonical == nil {
		fml.byCanonical = make(map[string]*ModuleType)
	}
	if mod, ok := fml.byCanonical[canonicalKey]; ok {
		if fml.cache != nil {
			fml.cache[modPath] = mod
		}
		return mod, nil
	}

	if fml.loading == nil {
		fml.loading = make(map[string]bool)
	}
	if fml.loading[canonicalKey] {
		return nil, fmt.Errorf("circular import detected for module '%s'", modPath)
	}
	fml.loading[canonicalKey] = true
	defer func() {
		delete(fml.loading, canonicalKey)
	}()

	if !isStdlib {
		contentBytes, err = os.ReadFile(targetFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read module file %s: %w", targetFile, err)
		}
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

	// Type inference in dedicated module inferencer
	modInf := NewInferencer()
	if fml.legacyEvaluation {
		modInf.UseLegacyEvaluation()
	}
	if isStdlib {
		modInf.SetVirtualDeclarationSource(targetFile, modName, contentBytes)
		modInf.SetModuleLoader(fml.stdlibOnlyLoader().Load)
	} else {
		modInf.SetDeclarationSource(targetFile, modName, contentBytes)
		modInf.SetModuleLoader(fml.Load)
	}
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
	}

	fml.byCanonical[canonicalKey] = modVal
	if fml.cache != nil {
		fml.cache[modPath] = modVal
	}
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

// SetVirtualDeclarationSource sets a virtual canonical module identity (such as
// "stdlib:yaml.les") without passing it through OS filesystem path resolution.
func (inf *Inferencer) SetVirtualDeclarationSource(canonicalID, moduleName string, content []byte) {
	inf.declModule = canonicalID
	inf.declModuleName = moduleName
	inf.unit = typeid.FileUnit(canonicalID, content)
	inf.declFilePending = true
}
