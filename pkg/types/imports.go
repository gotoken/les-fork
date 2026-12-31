package types

import (
	"les/pkg/ast"
	"les/pkg/imports"
	"les/stdlib"
)

// loadedImport is the result of loading the module of one import statement.
type loadedImport struct {
	mod    *ModuleType
	target imports.Target
	err    error
}

func (inf *Inferencer) isBuiltinModule(name string) bool {
	return inf.registeredModules[name] != nil || builtinModuleFactories[name] != nil
}

// loadImport finds the module of s: registered from Go, built in, or loaded.
// It returns no module and no error when no loader is configured.
func (inf *Inferencer) loadImport(s *ast.ImportStmt) loadedImport {
	if mod := inf.registeredModules[s.Path]; mod != nil {
		return loadedImport{mod: mod, target: imports.Builtin(s.Path)}
	}
	if factory, ok := builtinModuleFactories[s.Path]; ok {
		return loadedImport{mod: factory(s.Path), target: imports.Builtin(s.Path)}
	}
	loader := inf.moduleLoader
	if loader == nil && stdlib.IsStdlibPath(s.Path) {
		if inf.stdlibLoader == nil {
			inf.stdlibLoader = NewStdlibModuleLoader()
			if inf.legacyEvaluation {
				inf.stdlibLoader.UseLegacyEvaluation()
			}
		}
		loader = inf.stdlibLoader.Load
	}
	if loader == nil {
		return loadedImport{}
	}
	mod, err := loader(s.Path)
	if err != nil || mod == nil {
		return loadedImport{err: err}
	}
	return loadedImport{mod: mod, target: imports.Target{ID: mod.id, Name: mod.Name, Known: true}}
}

// checkImports checks the import rules for prog and returns the names of the
// file after it. Modules are loaded first, because a module can declare a name
// that differs from its path; a failure to load is reported at the import.
func (inf *Inferencer) checkImports(prog *ast.Program) (*imports.Table, error) {
	// Rejected inputs are counted too, as in the evaluator.
	inf.importTable.Begin(prog.Filename)
	if errs := imports.CheckPlacement(prog); len(errs) > 0 {
		return nil, errs[0]
	}
	inf.loadedImports = make(map[*ast.ImportStmt]loadedImport)
	targets := make(map[string]imports.Target)
	for _, stmt := range prog.Body {
		s, ok := stmt.(*ast.ImportStmt)
		if !ok {
			continue
		}
		loaded := inf.loadImport(s)
		inf.loadedImports[s] = loaded
		targets[s.Path] = loaded.target
	}
	table := inf.importTable.Clone()
	return table, table.Check(prog, func(path string) imports.Target { return targets[path] })
}
