package eval

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"les/pkg/ast"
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
	cache     map[string]*ModuleValue
	loading   map[string]bool // circular import detection
	ranges    bool            // a session keeps source ranges to describe thunks
	reread    bool            // ImportRereads
}

func NewFileModuleLoader(baseDir string) *FileModuleLoader {
	return &FileModuleLoader{
		baseDir: baseDir,
		cache:   make(map[string]*ModuleValue),
		loading: make(map[string]bool),
	}
}

func (fml *FileModuleLoader) SetParentEnv(env *Environment) {
	fml.parentEnv = env
}

// setTypeCatalog opts into module elaboration. Use the same catalog with the
// caller's static loader and install it before loading any modules.
func (fml *FileModuleLoader) setTypeCatalog(c *elab.Catalog) { fml.catalog = c }

// ImportCheck says how a session makes a module match the version that the
// importing code was checked with.
type ImportCheck uint8

const (
	ImportUnchecked ImportCheck = iota // run whatever the file holds, as before
	ImportKeeps                        // run the content that was checked
	ImportRereads                      // read the file again and refuse a change
)

// SetImportCheck selects what EvalNext does about module versions. It must be
// called before the first input.
func (ev *Evaluator) SetImportCheck(c ImportCheck) { ev.importCheck = c }

type moduleVersionError struct {
	module   string
	importer string // name of the input or module that has the import
	inModule bool
}

func (e *moduleVersionError) Error() string {
	// Code of an input can be entered again. A module is checked again only by
	// an import of it, and not once it is initialized.
	remedy := "enter the code that imports it again"
	if e.inModule {
		remedy = "import that module again, or start a new session if it is already initialized"
	}
	return fmt.Sprintf("module '%s' is not the version that %s was checked with; %s", e.module, e.importer, remedy)
}

// checkVersion refuses a module that was run in another version than want.
func (m *ModuleValue) checkVersion(want *types.CheckedModule, importer string, inModule bool) error {
	if want == nil || m.checked == nil || m.checked.Path != want.Path || m.checked.Same(want) {
		return nil
	}
	return &moduleVersionError{want.Path, importer, inModule}
}

// named returns m under another name. The cached value is not changed.
func (m *ModuleValue) named(name string) *ModuleValue {
	n := *m
	n.Name = name
	return &n
}

// Load loads the module from path (e.g. "math" -> baseDir/math.les or baseDir/math/module.les).
func (fml *FileModuleLoader) Load(modPath string) (*ModuleValue, error) {
	return fml.load(modPath, nil, "", false)
}

// load is Load for a given version; want is nil if any version will do.
func (fml *FileModuleLoader) load(modPath string, want *types.CheckedModule, importer string, inModule bool) (*ModuleValue, error) {
	if mod, ok := fml.cache[modPath]; ok {
		if err := mod.checkVersion(want, importer, inModule); err != nil {
			return nil, err
		}
		return mod, nil
	}

	if fml.loading[modPath] {
		return nil, fmt.Errorf("circular import detected for module '%s'", modPath)
	}
	fml.loading[modPath] = true
	defer func() {
		delete(fml.loading, modPath)
	}()

	var targetFile string
	var contentBytes []byte
	if want != nil && !fml.reread {
		targetFile, contentBytes = want.File, want.Content
	} else {
		var err error
		if targetFile, contentBytes, err = readModule(fml.baseDir, modPath); err != nil {
			return nil, err
		}
		if want != nil && sha256.Sum256(contentBytes) != want.Sum {
			return nil, &moduleVersionError{modPath, importer, inModule}
		}
	}

	// Lex & Parse
	var file *parser.File // with ranges, for a session
	var prog *ast.Program
	if fml.ranges && fml.catalog != nil {
		if f := parser.ParseFileRanges(targetFile, string(contentBytes)); len(f.Diagnostics) == 0 {
			file, prog = f, f.Program
		}
	}
	if prog == nil {
		p := parser.NewParser(lexer.NewLexer(string(contentBytes)))
		p.SetFilename(targetFile)
		prog = p.ParseProgram()
		if len(p.Errors()) > 0 {
			return nil, fmt.Errorf("syntax error in module '%s': %s", modPath, strings.Join(p.Errors(), "; "))
		}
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
	if want != nil {
		staticLoader.Pin(want.Imports)
	}
	// A module has its own AST and no caller type-parameter bindings.
	modEnv.setTypeInfo(nil)
	if fml.catalog != nil {
		modInf.SetDeclarationSource(targetFile, modName, contentBytes)
		modInf.EnableTypeEvidence()
		if err := modInf.InferProgram(prog); err != nil {
			return nil, fmt.Errorf("type error in checked module '%s': %w", modName, err)
		}
		modEnv.setTypeInfo(fml.catalog.Elaborate(modInf))
		if file != nil {
			modEnv.evidence.source = newSourceText(file)
		}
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

	modVal := &ModuleValue{
		Name:    modName,
		Exports: exports,
		checked: want,
	}

	fml.cache[modPath] = modVal
	return modVal, nil
}

// readModule finds and reads the file of the module at modPath.
func readModule(baseDir, modPath string) (string, []byte, error) {
	// Resolve file path
	targetFile := filepath.Join(baseDir, modPath+".les")
	if _, err := os.Stat(targetFile); os.IsNotExist(err) {
		// Try directory module: modPath/main.les or modPath/module.les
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
