// Package typerep implements experimental, immutable runtime type evidence.
// It neither performs type inference nor evaluates values.
package typerep

import (
	"sort"
	"strconv"
	"strings"
)

// ID identifies a declaration or a type parameter within a source revision.
// Unit is allocated by the session catalog (or a standalone elaboration).
// Identities are not portable between independent catalogs.
type ID struct {
	Unit      uint64
	Line, Col int
}

func (id ID) Valid() bool { return id.Unit != 0 && id.Line > 0 && id.Col > 0 }

// Rep is comparable, immutable, and has no reference to the inferencer.
// Its private encoding is an identity key, not a human-facing type name.
// The zero value denotes unavailable evidence, not a wildcard type.
type Rep struct{ key string }

func (r Rep) Known() bool { return r.key != "" }

// Identical compares known representations only. Unavailable is not a type.
func Identical(a, b Rep) bool { return a.Known() && a == b }

// Expr is an immutable type expression, potentially containing bound parameters.
// Zero denotes unavailable evidence. Constructors copy their argument slices.
type Expr struct{ n *node }
type node struct {
	kind, prim string
	id         ID
	variadic   bool
	args       []Expr
	concrete   Rep
}

func Primitive(name string) Expr {
	switch name {
	case "Int", "Float", "String", "Bytes", "Bool", "Nil", "Regex", "Match":
		return Expr{&node{kind: "primitive", prim: name}}
	}
	return Expr{}
}

// Concrete lifts an already-constructed runtime representation into a type expression.
func Concrete(rep Rep) Expr {
	if !rep.Known() {
		return Expr{}
	}
	return Expr{&node{kind: "concrete", concrete: rep}}
}

func Param(id ID) Expr {
	if !id.Valid() {
		return Expr{}
	}
	return Expr{&node{kind: "param", id: id}}
}
func Named(id ID, args ...Expr) Expr {
	if !id.Valid() {
		return Expr{}
	}
	return composite("named", id, false, args)
}
func Tuple(variadic bool, args ...Expr) Expr { return composite("tuple", ID{}, variadic, args) }
func Dict(key, value Expr) Expr              { return composite("dict", ID{}, false, []Expr{key, value}) }
func Union(args ...Expr) Expr {
	if len(args) == 0 {
		return Expr{}
	}
	return composite("union", ID{}, false, args)
}
func composite(kind string, id ID, variadic bool, args []Expr) Expr {
	for _, a := range args {
		if a.n == nil {
			return Expr{}
		}
	}
	return Expr{&node{kind: kind, id: id, variadic: variadic, args: append([]Expr(nil), args...)}}
}

// Bindings are persistent, immutable call frames. Missing arguments mask prior
// bindings for the same declaration (notably recursive calls).
type Bindings struct{ frame *frame }
type frame struct {
	parent *frame
	values map[ID]Rep
}

func (b Bindings) Extend(ids []ID, args []Rep) Bindings {
	if len(ids) == 0 {
		return b
	}
	f := &frame{parent: b.frame, values: make(map[ID]Rep, len(ids))}
	for i, id := range ids {
		if id.Valid() {
			var r Rep
			if len(ids) == len(args) {
				r = args[i]
			}
			f.values[id] = r
		}
	}
	return Bindings{f}
}
func (b Bindings) lookup(id ID) Rep {
	for f := b.frame; f != nil; f = f.parent {
		if r, ok := f.values[id]; ok {
			return r
		}
	}
	return Rep{}
}

// Resolve substitutes already-resolved implicit arguments; it does not infer or
// force anything. The resulting key uses an unambiguous structured encoding.
func Resolve(e Expr, b Bindings) Rep {
	if e.n == nil {
		return Rep{}
	}
	n := e.n
	if n.kind == "concrete" {
		return n.concrete
	}
	if n.kind == "param" {
		return b.lookup(n.id)
	}
	keys := make([]string, 0, len(n.args))
	for _, a := range n.args {
		r := Resolve(a, b)
		if !r.Known() {
			return Rep{}
		}
		keys = append(keys, r.key)
	}
	// Canonicalize the ordering of union members, without inferring subtyping.
	// Nested union flattening is intentionally not implemented in this trial.
	if n.kind == "union" {
		sort.Strings(keys)
		out := keys[:0]
		for _, k := range keys {
			if len(out) == 0 || out[len(out)-1] != k {
				out = append(out, k)
			}
		}
		keys = out
		if len(keys) == 1 {
			return Rep{keys[0]}
		}
	}
	// Length-framing avoids ambiguity and recursively escaping child keys.
	// It is not the Les type syntax and is never used for name resolution.
	var key strings.Builder
	appendPart := func(part string) { key.WriteString(strconv.Itoa(len(part))); key.WriteByte(':'); key.WriteString(part) }
	for _, part := range []string{n.kind, n.prim, strconv.FormatUint(n.id.Unit, 10), strconv.Itoa(n.id.Line), strconv.Itoa(n.id.Col), strconv.FormatBool(n.variadic)} {
		appendPart(part)
	}
	for _, part := range keys {
		appendPart(part)
	}
	return Rep{key.String()}
}

// ResolveArgs is all-or-nothing: partial information is not treated as a
// concrete instantiation. A missing vector is represented by nil.
func ResolveArgs(es []Expr, b Bindings) []Rep {
	if len(es) == 0 {
		return nil
	}
	rs := make([]Rep, len(es))
	for i, e := range es {
		rs[i] = Resolve(e, b)
		if !rs[i].Known() {
			return nil
		}
	}
	return rs
}
