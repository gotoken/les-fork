// Package typeid defines the shared identity of lexical type declarations.
package typeid

// ID identifies a declaration in a source unit. Source is the canonical path
// (or an opaque anonymous-root token). Reload/revision identity is not defined
// by this prototype; a source unit is assumed immutable during an execution.
// The same namespace identifies parameter declarations by their own positions.
type ID struct {
	Source    string
	Line, Col int
}

func (id ID) Valid() bool { return id.Source != "" && id.Line > 0 && id.Col > 0 }
