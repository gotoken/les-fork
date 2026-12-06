package elab

import (
	"crypto/sha256"
	"path/filepath"
	"sync/atomic"

	"les/pkg/ast"
	"les/pkg/typerep"
	"les/pkg/types"
)

var units atomic.Uint64

type sourceKey struct {
	path   string
	digest [32]byte
}

// Catalog is scoped to one execution session, used by its independent static
// and dynamic module loaders. It retains inference origins until the session
// ends; only projected IDs, not type objects, escape into Info and values.
// Like the existing loaders, it is not safe for concurrent mutation.
type Catalog struct {
	sources map[sourceKey]uint64
	structs map[*types.StructType]typerep.ID
	params  map[*types.TypeParamType]typerep.ID
}

func NewCatalog() *Catalog {
	return &Catalog{sources: make(map[sourceKey]uint64), structs: make(map[*types.StructType]typerep.ID), params: make(map[*types.TypeParamType]typerep.ID)}
}

// RegisterModule is the static loader's observer. The caller supplies the
// exact parsed source, after successful inference. It changes no type rules.
func (c *Catalog) RegisterModule(filename string, source []byte, inf *types.Inferencer) {
	c.register(filename, source, inf)
}

func (c *Catalog) sourceUnit(filename string, source []byte) uint64 {
	if filename == "" {
		return units.Add(1)
	}
	// Canonicalize the resolved file, never an import name or alias. The digest
	// prevents changed source at the same path from silently reusing identity.
	path, err := filepath.Abs(filename)
	if err != nil {
		path = filepath.Clean(filename)
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	key := sourceKey{path: path, digest: sha256.Sum256(source)}
	if u, ok := c.sources[key]; ok {
		return u
	}
	u := units.Add(1)
	c.sources[key] = u
	return u
}

func (c *Catalog) register(filename string, source []byte, inf *types.Inferencer) uint64 {
	unit := c.sourceUnit(filename, source)
	if inf == nil {
		return unit
	}
	id := func(pos ast.Position) typerep.ID { return typerep.ID{Unit: unit, Line: pos.Line, Col: pos.Col} }
	for s, t := range inf.StmtTypes {
		if d, ok := s.(*ast.StructDef); ok {
			if st, ok := t.(*types.StructType); ok {
				c.structs[st] = id(d.Pos())
			}
		}
	}
	for t, p := range inf.ParamOrigins {
		c.params[t] = id(p.Pos())
	}
	return unit
}
