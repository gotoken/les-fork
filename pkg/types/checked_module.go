package types

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
)

// This file records which version of each imported module was checked, so that
// a session can evaluate the same one.

// CheckedModule is the version of a module that was checked.
type CheckedModule struct {
	Path, File string
	Content    []byte
	Sum        [32]byte                  // SHA-256 of Content
	Imports    map[string]*CheckedModule // by import path

	version [32]byte    // of Sum and the versions of Imports
	module  *ModuleType // what checking this version gave
}

// Same reports whether m and o have the same content and were checked with the
// same versions of the modules that they import.
func (m *CheckedModule) Same(o *CheckedModule) bool {
	return m == o || m.version == o.version
}

// seal computes version from the content and the versions of the imports, so
// that Same does not walk the imports again.
func (m *CheckedModule) seal() {
	h := sha256.New()
	h.Write(m.Sum[:])
	for _, path := range slices.Sorted(maps.Keys(m.Imports)) {
		fmt.Fprintf(h, "%q", path)
		h.Write(m.Imports[path].version[:])
	}
	h.Sum(m.version[:0])
}

// CheckedImport returns the version of the module that was checked for the
// import of path, or nil for built-in modules.
func (inf *Inferencer) CheckedImport(path string) *CheckedModule { return inf.imports[path] }

// recordImport notes the version of mod as the one checked for path.
func (inf *Inferencer) recordImport(path string, mod *ModuleType) {
	if mod == nil || mod.checked == nil {
		return
	}
	if inf.journal != nil {
		old, ok := inf.imports[path]
		inf.journal.undo = append(inf.journal.undo, func(n *Inferencer) {
			if ok {
				n.imports[path] = old
			} else {
				delete(n.imports, path)
			}
		})
	}
	if inf.imports == nil {
		inf.imports = make(map[string]*CheckedModule)
	}
	inf.imports[path] = mod.checked
}

// Pin makes fml give the modules in versions as they were checked, without
// reading or checking them again. A module that fml holds in another version is
// forgotten.
func (fml *FileModuleLoader) Pin(versions map[string]*CheckedModule) {
	fml.pinned = versions
	maps.DeleteFunc(fml.cache, func(path string, mod *ModuleType) bool {
		v := versions[path]
		return v != nil && (mod.checked == nil || !mod.checked.Same(v))
	})
}
