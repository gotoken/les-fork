package types

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"les/pkg/imports"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/typeid"
	"les/stdlib"
)

// FileModuleLoader loads other .les files and infers their exported types.
// A loader with an empty baseDir resolves only bundled standard library modules.
type FileModuleLoader struct {
	baseDir          string
	searchDir        string // absolute baseDir, fixed when the loader is made
	legacyEvaluation bool
	cache            map[string]*ModuleType
	byCanonical      map[string]*ModuleType
	loading          map[string]bool // circular import detection keyed by canonical path
}

func NewFileModuleLoader(baseDir string) *FileModuleLoader {
	return NewFileModuleLoaderAt(baseDir, AbsSearchDir(baseDir))
}

// NewFileModuleLoaderAt returns a loader that searches searchDir and reports
// file names under baseDir. The evaluator uses it to share its search directory.
func NewFileModuleLoaderAt(baseDir, searchDir string) *FileModuleLoader {
	return &FileModuleLoader{
		baseDir:     baseDir,
		searchDir:   searchDir,
		cache:       make(map[string]*ModuleType),
		byCanonical: make(map[string]*ModuleType),
		loading:     make(map[string]bool),
	}
}

// AbsSearchDir returns the absolute path of baseDir, so that a later change of
// the working directory does not move the modules found from it.
func AbsSearchDir(baseDir string) string {
	if baseDir == "" {
		return ""
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return baseDir // reported when a module is read
	}
	return abs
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

// resolveCandidatePath resolves cand inside root and realBase without reading
// file contents. It returns ok=false when cand does not exist or is a directory.
func resolveCandidatePath(root *os.Root, realBase, modPath, cand string) (realTarget string, ok bool, err error) {
	info, statErr := root.Stat(cand)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return "", false, nil
		}
		if !strings.Contains(statErr.Error(), "escapes from parent") {
			return "", false, fmt.Errorf("failed to stat module file '%s': %w", modPath, statErr)
		}
		// os.Root rejects absolute symlinks even when they point inside realBase.
		// Resolve fail-closed; only accept targets strictly inside realBase.
		resolved, symErr := filepath.EvalSymlinks(filepath.Join(realBase, cand))
		if symErr != nil {
			return "", false, fmt.Errorf("failed to resolve module path '%s': %w", modPath, symErr)
		}
		if !isWithinBase(realBase, resolved) {
			return "", false, fmt.Errorf("invalid module path '%s': escapes base directory", modPath)
		}
		return resolved, true, nil
	}
	if info.IsDir() {
		return "", false, nil
	}
	resolved, symErr := filepath.EvalSymlinks(filepath.Join(realBase, cand))
	if symErr != nil {
		return "", false, fmt.Errorf("failed to resolve module path '%s': %w", modPath, symErr)
	}
	if !isWithinBase(realBase, resolved) {
		return "", false, fmt.Errorf("invalid module path '%s': escapes base directory", modPath)
	}
	return resolved, true, nil
}

// ReadLocalModuleFileIfUncached validates modPath and resolves it strictly
// inside baseDir. If isCached returns true for the resolved canonical key, the
// file body is not read. Otherwise, it opens and reads the resolved relative
// path through os.OpenRoot to prevent symlink escapes and TOCTOU races.
func ReadLocalModuleFileIfUncached(baseDir, modPath string, isCached func(canonicalKey string) bool) (targetFile, canonicalKey string, content []byte, cached bool, err error) {
	return ReadLocalModuleFileAt(baseDir, baseDir, modPath, isCached)
}

// ReadLocalModuleFileAt is ReadLocalModuleFileIfUncached with the module
// searched in searchDir. targetFile keeps the spelling of baseDir.
func ReadLocalModuleFileAt(baseDir, searchDir, modPath string, isCached func(canonicalKey string) bool) (targetFile, canonicalKey string, content []byte, cached bool, err error) {
	if baseDir == "" {
		return "", "", nil, false, fmt.Errorf("module not found: '%s' (no base directory configured)", modPath)
	}
	if err := stdlib.ValidateModulePath(modPath); err != nil {
		return "", "", nil, false, err
	}

	absBase, err := filepath.Abs(searchDir)
	if err != nil {
		return "", "", nil, false, fmt.Errorf("failed to resolve base directory %q: %w", baseDir, err)
	}
	realBase, err := filepath.EvalSymlinks(absBase)
	if err != nil {
		return "", "", nil, false, fmt.Errorf("failed to resolve base directory %q: %w", baseDir, err)
	}

	root, err := os.OpenRoot(realBase)
	if err != nil {
		return "", "", nil, false, fmt.Errorf("failed to open base directory %q: %w", baseDir, err)
	}
	defer root.Close()

	nativeRel := filepath.FromSlash(modPath)
	candidates := []string{
		nativeRel + ".les",
		filepath.Join(nativeRel, "module.les"),
		filepath.Join(nativeRel, "main.les"),
	}

	for _, cand := range candidates {
		realTarget, ok, resErr := resolveCandidatePath(root, realBase, modPath, cand)
		if resErr != nil {
			return "", "", nil, false, resErr
		}
		if !ok {
			continue
		}

		relTarget, relErr := filepath.Rel(realBase, realTarget)
		if relErr != nil {
			return "", "", nil, false, fmt.Errorf("invalid module path '%s': escapes base directory", modPath)
		}

		displayFile := filepath.Join(baseDir, cand)

		if isCached != nil && isCached(realTarget) {
			return displayFile, realTarget, nil, true, nil
		}

		f, openErr := root.Open(relTarget)
		if openErr != nil {
			if errors.Is(openErr, os.ErrNotExist) {
				continue
			}
			if strings.Contains(openErr.Error(), "escapes from parent") {
				return "", "", nil, false, fmt.Errorf("invalid module path '%s': escapes base directory", modPath)
			}
			return "", "", nil, false, fmt.Errorf("failed to open module file '%s': %w", modPath, openErr)
		}
		info, statErr := f.Stat()
		if statErr != nil {
			_ = f.Close()
			return "", "", nil, false, fmt.Errorf("failed to stat module file '%s': %w", modPath, statErr)
		}
		if info.IsDir() {
			_ = f.Close()
			continue
		}
		data, readErr := io.ReadAll(f)
		_ = f.Close()
		if readErr != nil {
			return "", "", nil, false, fmt.Errorf("failed to read module file '%s': %w", modPath, readErr)
		}
		return displayFile, realTarget, data, false, nil
	}

	return "", "", nil, false, fmt.Errorf("module file not found: '%s.les' or '%s/module.les'", modPath, modPath)
}

// ReadLocalModuleFile validates modPath and reads a module file strictly inside
// baseDir using os.OpenRoot and fail-closed symlink resolution, preventing path
// traversal, symlink escapes, and stat-to-read TOCTOU races.
func ReadLocalModuleFile(baseDir, modPath string) (targetFile, canonicalKey string, content []byte, err error) {
	targetFile, canonicalKey, content, _, err = ReadLocalModuleFileIfUncached(baseDir, modPath, nil)
	return targetFile, canonicalKey, content, err
}

// DescribeModule says which module the file loaders find for modPath and what
// it is called, without parsing or running it. The zero Target means that it
// was not found.
func DescribeModule(baseDir, searchDir, modPath string) imports.Target {
	var id string
	var content []byte
	var err error
	if stdlib.IsStdlibPath(modPath) {
		id, content, err = stdlib.Resolve(modPath)
	} else {
		_, id, content, _, err = ReadLocalModuleFileAt(baseDir, searchDir, modPath, nil)
	}
	if err != nil {
		return imports.Target{}
	}
	name := parser.DeclaredModuleName(string(content))
	if name == "" {
		name = path.Base(modPath)
	}
	return imports.Target{ID: id, Name: name, Known: true}
}

// Load resolves, parses, and type-checks a module, returning its ModuleType with exported symbols.
func (fml *FileModuleLoader) Load(modPath string) (*ModuleType, error) {
	if fml.cache != nil {
		if mod, ok := fml.cache[modPath]; ok {
			return mod, nil
		}
	}
	if fml.byCanonical == nil {
		fml.byCanonical = make(map[string]*ModuleType)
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
		targetFile, canonicalKey, contentBytes, cached, err = ReadLocalModuleFileAt(fml.baseDir, fml.searchDir, modPath, isCached)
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

	// Type inference in dedicated module inferencer
	modInf := NewInferencer()
	if fml.legacyEvaluation {
		modInf.UseLegacyEvaluation()
	}
	if isStdlib {
		modInf.SetVirtualDeclarationSource(targetFile, modName, contentBytes)
		modInf.SetModuleLoader(fml.stdlibOnlyLoader().Load)
	} else {
		modInf.SetDeclarationSource(canonicalKey, modName, contentBytes)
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
		id:      canonicalKey,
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
