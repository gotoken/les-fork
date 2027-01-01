// Package typerep implements immutable runtime type evidence.
// It neither performs type inference nor evaluates values.
package typerep

import (
	"les/pkg/typeid"
	"sort"
)

type ID = typeid.ID
type Key = typeid.Key

// Rep is comparable, immutable, and has no reference to the inferencer.
// Equality is pointer identity within a session registry. Foreign handles are
// not interchangeable; the registry and its nodes die with the session.
// The zero value denotes unavailable evidence, not a wildcard type.
type Rep struct{ n *repNode }

func (r Rep) Known() bool { return r.n != nil }

// Identical compares known representations only. Unavailable is not a type.
func Identical(a, b Rep) bool { return a.Known() && a == b }

// Expr is an immutable type expression, potentially containing bound parameters.
// Zero denotes unavailable evidence. Constructors copy their argument slices.
type Expr struct{ n *node }

// Available reports whether the expression was representable at elaboration.
// It may still contain unbound type parameters.
func (e Expr) Available() bool { return e.n != nil }

type node struct {
	kind, prim string
	id         ID
	key        Key
	variadic   bool
	args       []Expr
	concrete   Rep
	registry   *Registry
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
func Named(key Key, args ...Expr) Expr {
	if !key.Valid() {
		return Expr{}
	}
	return composite("named", key, false, args)
}
func Tuple(variadic bool, args ...Expr) Expr { return composite("tuple", Key{}, variadic, args) }
func Dict(key, value Expr) Expr              { return composite("dict", Key{}, false, []Expr{key, value}) }
func Union(args ...Expr) Expr {
	if len(args) == 0 {
		return Expr{}
	}
	return composite("union", Key{}, false, args)
}
func composite(kind string, key Key, variadic bool, args []Expr) Expr {
	for _, a := range args {
		if a.n == nil {
			return Expr{}
		}
	}
	return Expr{&node{kind: kind, key: key, variadic: variadic, args: append([]Expr(nil), args...)}}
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

// Registry interns immutable runtime types for one execution. A short hash
// selects a bucket; exact child identities resolve collisions. No source type
// syntax or serialized descriptor is used. Like the evaluator, it is intended
// for single-threaded use.
type Registry struct {
	nodes map[repKey][]*repNode
	next  uint64
}

type repKey struct {
	kind, primitive string
	key             Key
	variadic        bool
	arity           int
	hash            uint64
}

type repNode struct {
	repKey
	owner  *Registry
	serial uint64
	args   []Rep
}

func NewRegistry() *Registry { return &Registry{nodes: make(map[repKey][]*repNode)} }

func (r *Registry) owns(rep Rep) bool { return r != nil && rep.n != nil && rep.n.owner == r }

func (r *Registry) intern(kind, primitive string, identity Key, variadic bool, args []Rep) Rep {
	if r == nil {
		return Rep{}
	}
	hash := uint64(14695981039346656037)
	for _, a := range args {
		if !r.owns(a) {
			return Rep{}
		}
		hash = (hash ^ a.n.serial) * 1099511628211
	}
	key := repKey{kind, primitive, identity, variadic, len(args), hash}
	for _, n := range r.nodes[key] {
		same := true
		for i, a := range args {
			if a != n.args[i] {
				same = false
				break
			}
		}
		if same {
			return Rep{n}
		}
	}
	r.next++
	n := &repNode{repKey: key, owner: r, serial: r.next, args: append([]Rep(nil), args...)}
	r.nodes[key] = append(r.nodes[key], n)
	return Rep{n}
}

// NamedRep constructs an instance descriptor from already-resolved arguments.
// No temporary symbolic expressions are needed.
func (r *Registry) NamedRep(key Key, args []Rep) Rep {
	if !key.Valid() {
		return Rep{}
	}
	return r.intern("named", "", key, false, args)
}

// Resolve substitutes already-resolved implicit arguments; it does not infer or
// force anything. All concrete descriptors belong to this registry.
func (r *Registry) Resolve(e Expr, b Bindings) Rep {
	if r == nil || e.n == nil {
		return Rep{}
	}
	var done map[*node]Rep
	return r.resolve(e.n, b, &done)
}

// resolve records nested expressions in done: an expression can share its parts
// and be exponentially larger than its representation.
func (r *Registry) resolve(n *node, b Bindings, done *map[*node]Rep) Rep {
	if n.kind == "concrete" {
		if r.owns(n.concrete) {
			return n.concrete
		}
		return Rep{}
	}
	if n.kind == "param" {
		rep := b.lookup(n.id)
		if r.owns(rep) {
			return rep
		}
		return Rep{}
	}
	if rep, ok := (*done)[n]; ok {
		return rep
	}
	var args []Rep
	nested := false
	if len(n.args) > 0 {
		args = make([]Rep, len(n.args))
		for i, a := range n.args {
			nested = nested || len(a.n.args) > 0
			args[i] = r.resolve(a.n, b, done)
			if !args[i].Known() {
				return Rep{}
			}
		}
	}
	// Union member order has no semantic significance. Registry-local serials
	// provide a total ordering, with no string serialization or type inference.
	if n.kind == "union" {
		sort.Slice(args, func(i, j int) bool { return args[i].n.serial < args[j].n.serial })
		out := args[:0]
		for _, a := range args {
			if len(out) == 0 || out[len(out)-1] != a {
				out = append(out, a)
			}
		}
		args = out
	}
	var rep Rep
	if n.kind == "union" && len(args) == 1 {
		rep = args[0]
	} else {
		rep = r.intern(n.kind, n.prim, n.key, n.variadic, args)
	}
	if nested {
		if *done == nil {
			*done = make(map[*node]Rep)
		}
		(*done)[n] = rep
	}
	return rep
}

// ResolveArgs is all-or-nothing: partial information is not treated as a
// concrete instantiation. A missing vector is represented by nil.
func (r *Registry) ResolveArgs(es []Expr, b Bindings) []Rep {
	if len(es) == 0 {
		return nil
	}
	rs := make([]Rep, len(es))
	for i, e := range es {
		rs[i] = r.Resolve(e, b)
		if !rs[i].Known() {
			return nil
		}
	}
	return rs
}
