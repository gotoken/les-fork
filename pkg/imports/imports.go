// Package imports implements the static rules for import statements. The type
// checker and the evaluator share it, so both accept the same programs and
// report the same diagnostics.
//
//   - An import is written only at the top level of a file.
//   - Within one file a name stands for one module.
//   - A module name is not used before the import that introduces it.
//
// The package reads the AST only. It never loads or runs a module: callers say
// what they know about an import path with a Target.
package imports

import (
	"fmt"
	"maps"
	"path"

	"les/pkg/ast"
)

// Target describes the module an import path stands for.
type Target struct {
	ID    string // identity of the module; "" when it is not known
	Name  string // name the module has when it is imported without 'as'
	Known bool   // Name is known (false before a custom loader has run)
}

// Builtin is the target of a built-in module or one registered from Go.
func Builtin(name string) Target {
	return Target{ID: "builtin:" + name, Name: name, Known: true}
}

// place is a source position. Sessions give several inputs to one table.
type place struct {
	file  string
	line  int
	input int
}

type binding struct {
	id, path string
	at       place
}

// Table holds the module names of one file. A session of several inputs is one
// file: the same table is used for all of them.
type Table struct {
	builtin func(name string) bool // names visible without an import
	names   map[string]binding
	used    map[string]place // names used while no import had introduced them
	file    string
	input   int
	partial bool // an earlier import of this pass may have introduced more names
}

func NewTable(builtin func(name string) bool) *Table {
	return &Table{builtin: builtin, names: map[string]binding{}, used: map[string]place{}}
}

// Clone returns an independent copy.
func (t *Table) Clone() *Table {
	c := *t
	c.names, c.used, c.partial = maps.Clone(t.names), maps.Clone(t.used), false
	return &c
}

// Begin starts the next input. Later positions belong to it.
func (t *Table) Begin(filename string) {
	t.file = filename
	t.input++
}

// CheckPlacement reports the imports of prog that are not at its top level.
func CheckPlacement(prog *ast.Program) []error {
	var errs []error
	for _, stmt := range prog.Body {
		if _, ok := stmt.(*ast.ImportStmt); ok {
			continue
		}
		_, nested := refs(stmt)
		for _, imp := range nested {
			errs = append(errs, posErr(prog.Filename, imp.Position, "import must be at the top level of a file"))
		}
	}
	return errs
}

// Check applies the statements of prog to t in order, before any of them runs,
// and returns the first violation. resolve must not load or run a module.
func (t *Table) Check(prog *ast.Program, resolve func(path string) Target) error {
	for _, stmt := range prog.Body {
		if imp, ok := stmt.(*ast.ImportStmt); ok {
			if _, err := t.Bind(imp, resolve(imp.Path)); err != nil {
				return err
			}
			continue
		}
		t.Use(stmt)
	}
	return nil
}

// Use records the module names stmt uses before an import introduced them.
func (t *Table) Use(stmt ast.Stmt) {
	used, _ := refs(stmt)
	for _, r := range used {
		t.use(r)
	}
}

func (t *Table) use(r ref) {
	if _, ok := t.names[r.Name]; ok || t.partial {
		return
	}
	if _, ok := t.used[r.Name]; !ok {
		t.used[r.Name] = place{t.file, r.Pos.Line, t.input}
	}
}

// UseBuiltins records only the built-in module names of stmt. It is for a
// statement that failed: what it already created may still refer to them, but
// a name that was not found must stay free for a later import.
func (t *Table) UseBuiltins(stmt ast.Stmt) {
	used, _ := refs(stmt)
	for _, r := range used {
		if t.builtin(r.Name) {
			t.use(r)
		}
	}
}

// Names returns the names imp introduces when the module is called name.
func Names(imp *ast.ImportStmt, name string) []string {
	if imp.HasAlias() {
		return []string{imp.Alias}
	}
	if name == "" || name == imp.Path {
		return []string{imp.Path}
	}
	return []string{imp.Path, name}
}

// Bind introduces the names of imp and returns them. On a violation t is
// unchanged. An unknown target is compared by its path.
func (t *Table) Bind(imp *ast.ImportStmt, target Target) ([]string, error) {
	b := binding{id: target.ID, path: imp.Path, at: place{t.file, imp.Position.Line, t.input}}
	if b.id == "" {
		b.id = "path:" + imp.Path
	}
	names := Names(imp, target.Name)
	for _, name := range names {
		if err := t.conflict(imp, name, b, target); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		if _, ok := t.names[name]; !ok {
			t.names[name] = b
		}
	}
	if !target.Known && !imp.HasAlias() {
		t.partial = true
	}
	return names, nil
}

func (t *Table) conflict(imp *ast.ImportStmt, name string, b binding, target Target) error {
	fix := fmt.Sprintf("use 'as' to give %q another name", imp.Path)
	if !imp.HasAlias() && name != imp.Path && target.Name != path.Base(imp.Path) {
		fix = fmt.Sprintf("%q declares module %s, %s", imp.Path, name, "use 'as' to give it another name")
	}
	if old, ok := t.names[name]; ok {
		if old.id == b.id || old.path == b.path {
			return nil
		}
		return posErr(t.file, imp.Position, "'%s' already names module %q imported at %s; %s", name, old.path, t.where(old.at), fix)
	}
	if at, ok := t.used[name]; ok {
		if !t.builtin(name) {
			return posErr(t.file, imp.Position, "module '%s' is used at %s, before its import", name, t.where(at))
		}
		if b.id != Builtin(name).ID {
			return posErr(t.file, imp.Position, "'%s' was already used for the built-in module at %s; %s", name, t.where(at), fix)
		}
	}
	return nil
}

func (t *Table) where(p place) string {
	s := fmt.Sprintf("line %d", p.line)
	if p.file != "" {
		s = fmt.Sprintf("%s:%d", p.file, p.line)
	}
	if p.input != t.input {
		s += fmt.Sprintf(" (input %d)", p.input)
	}
	return s
}

func posErr(file string, pos ast.Position, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if file != "" {
		return fmt.Errorf("%s:%d: %s at col %d", file, pos.Line, msg, pos.Col)
	}
	return fmt.Errorf("%d: %s at col %d", pos.Line, msg, pos.Col)
}
