package elab

import "les/pkg/typerep"

// Catalog owns a runtime type registry shared by the evaluator and its modules.
// Declaration identities are carried by static type objects; no pointer-origin
// table or static-loader callback is needed.
type Catalog struct{ registry *typerep.Registry }

func NewCatalog() *Catalog { return &Catalog{registry: typerep.NewRegistry()} }
