package eval

import (
	"fmt"

	"les/pkg/ast"
	"les/pkg/imports"
)

// fileImports holds what one file has imported.
type fileImports struct {
	table  *imports.Table
	names  map[string]*ModuleValue // module names introduced by import
	loaded map[string]*ModuleValue // modules loaded so far, by import path
}

func (env *Environment) fileImports() *fileImports {
	if env.imports == nil {
		env.imports = &fileImports{
			names:  make(map[string]*ModuleValue),
			loaded: make(map[string]*ModuleValue),
		}
		env.imports.table = imports.NewTable(func(name string) bool {
			_, ok := env.registeredModule(name)
			return ok
		})
	}
	return env.imports
}

// registeredModule returns a built-in module or one registered from Go. Names
// introduced by import do not hide it.
func (env *Environment) registeredModule(name string) (*ModuleValue, bool) {
	for cur := env; cur != nil; cur = cur.parent {
		if m, ok := cur.modules[name]; ok {
			return m, true
		}
	}
	return nil, false
}

func moduleTarget(mod *ModuleValue) imports.Target {
	return imports.Target{ID: mod.id, Name: mod.Name, Known: true}
}

// importTarget says what is known about path without loading it.
func (env *Environment) importTarget(path string) imports.Target {
	if _, ok := env.registeredModule(path); ok {
		return imports.Builtin(path)
	}
	if mod, ok := env.fileImports().loaded[path]; ok {
		return moduleTarget(mod)
	}
	if env.describe != nil {
		return env.describe(path)
	}
	return imports.Target{}
}

// checkImports checks the import rules for prog, the next input of the file
// whose top level env is. It runs nothing and leaves the names unchanged.
func (env *Environment) checkImports(prog *ast.Program) error {
	table := env.fileImports().table
	table.Begin(prog.Filename)
	if errs := imports.CheckPlacement(prog); len(errs) > 0 {
		return errs[0]
	}
	return table.Clone().Check(prog, env.importTarget)
}

// evalTopLevel evaluates one top-level statement and records the module names
// it uses. A failed statement leaves only the built-in names it used.
func (env *Environment) evalTopLevel(stmt ast.Stmt) (Value, error) {
	if _, ok := stmt.(*ast.ImportStmt); ok {
		return env.evalStmt(stmt)
	}
	table := env.fileImports().table
	table.UseBuiltins(stmt)
	val, err := env.evalStmt(stmt)
	if err == nil {
		table.Use(stmt)
	}
	return val, err
}

func (env *Environment) evalImport(s *ast.ImportStmt) error {
	file := env.fileImports()
	mod, ok := env.registeredModule(s.Path)
	target := imports.Builtin(s.Path)
	if !ok {
		if mod, ok = file.loaded[s.Path]; !ok {
			if env.Loader == nil {
				return fmt.Errorf("module loader not configured")
			}
			var err error
			if mod, err = env.Loader(s.Path); err != nil {
				return fmt.Errorf("failed to import module '%s': %w", s.Path, err)
			}
			file.loaded[s.Path] = mod
		}
		target = moduleTarget(mod)
	}
	// The name of the module may be known only now.
	names, err := file.table.Bind(s, target)
	if err != nil {
		return err
	}
	for _, name := range names {
		file.names[name] = mod
	}
	return nil
}
