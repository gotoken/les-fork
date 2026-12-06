// Package typeid distinguishes declaration provenance from semantic identity.
package typeid

import (
	"crypto/sha256"
	"fmt"
	"sync/atomic"
)

// ID identifies a declaration within an immutable analysis unit. Source is an
// opaque token, not a diagnostic path. Parameter IDs use the same namespace.
type ID struct {
	Source    string
	Line, Col int
}

func (id ID) Valid() bool { return id.Source != "" && id.Line > 0 && id.Col > 0 }

var units atomic.Uint64

// NewUnit identifies an independent input, including successive anonymous ones.
func NewUnit() string { return fmt.Sprintf("input:%d", units.Add(1)) }

// FileUnit identifies the exact source read by independent module loaders.
// The canonical path is supplied by the caller; the content digest separates
// revisions. No global map of loaded source text is needed.
func FileUnit(canonicalPath string, content []byte) string {
	return fmt.Sprintf("file:%q:%x", canonicalPath, sha256.Sum256(content))
}

// Key identifies a named type according to the language's identity rule.
// It is deliberately distinct from the declaration provenance used in caches.
type Key struct {
	Module, Name string
	Decl         ID
}

func (k Key) Valid() bool { return k.Decl.Valid() || k.Module != "" && k.Name != "" }

// LexicalIdentity is the proposed change of semantics, isolated from evidence
// transport. The review series starts with module/name compatibility.
const LexicalIdentity = false

func Identity(id ID, module, name string) Key {
	if !id.Valid() {
		return Key{}
	}
	if LexicalIdentity {
		return Key{Decl: id}
	}
	if module == "" || name == "" {
		return Key{}
	}
	return Key{Module: module, Name: name}
}
