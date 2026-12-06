// Package elab projects existing inference results into runtime type expressions.
// The prototype never solves constraints, reparses annotations, or mutates types.
package elab

import (
	"strings"

	"les/pkg/ast"
	"les/pkg/typeid"
	"les/pkg/typerep"
	"les/pkg/types"
)

// Info is immutable after construction. Its AST keys are valid only for the
// exact parsed program and inference results used to build it.
// Function/interface identity and Self remain unavailable. Imported declarations
// carry the same declaration IDs as local declarations.
type Info struct {
	source       typeid.ID
	funcParams   map[*ast.FuncDef]*FuncInfo
	registry     *typerep.Registry
	decls        map[*ast.StructDef]typerep.ID
	identities   map[*ast.StructDef]typerep.Key
	exprs        map[ast.Expr]typerep.Expr
	calls        map[ast.Expr][]typerep.Expr
	constructors map[ast.Expr][]typerep.Expr
	applications map[ast.Expr][]typerep.Expr
	patterns     map[ast.Expr]map[int]map[string]Pattern
}

func (p *Info) id(pos ast.Position) typerep.ID {
	return typerep.ID{Source: p.source.Source, Line: pos.Line, Col: pos.Col}
}

// Decl returns the identity of a locally declared struct, if known.
func (p *Info) Decl(d *ast.StructDef) typerep.ID {
	if p == nil {
		return typerep.ID{}
	}
	return p.decls[d]
}
func (p *Info) Identity(d *ast.StructDef) typerep.Key {
	if p == nil {
		return typerep.Key{}
	}
	return p.identities[d]
}

// FuncParams returns definition-shared immutable parameter IDs.
type FuncInfo struct{ params []typerep.ID }

func (f *FuncInfo) ParamIDs() []typerep.ID {
	if f == nil {
		return nil
	}
	return f.params
}
func (p *Info) FuncParams(d *ast.FuncDef) *FuncInfo {
	if p == nil {
		return nil
	}
	return p.funcParams[d]
}
func (p *Info) Params(ps []ast.TypeParam) []typerep.ID {
	if p == nil || len(ps) == 0 {
		return nil
	}
	ids := make([]typerep.ID, len(ps))
	for i, param := range ps {
		ids[i] = p.id(param.Pos())
	}
	return ids
}

// Registry returns the registry shared by this execution's modules.
func (p *Info) Registry() *typerep.Registry {
	if p == nil {
		return nil
	}
	return p.registry
}

// Static captures the type expression without resolving it in the call frame.
func (p *Info) Static(e ast.Expr, b typerep.Bindings) typerep.Deferred {
	if p == nil {
		return typerep.Deferred{}
	}
	return p.registry.Defer(p.exprs[e], b)
}
func (p *Info) Expr(e ast.Expr, b typerep.Bindings) typerep.Rep {
	if p == nil {
		return typerep.Rep{}
	}
	return p.registry.Resolve(p.exprs[e], b)
}
func (p *Info) Call(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return p.registry.ResolveArgs(p.calls[e], b)
}
func (p *Info) Constructor(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return p.registry.ResolveArgs(p.constructors[e], b)
}
func (p *Info) Application(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return p.registry.ResolveArgs(p.applications[e], b)
}

// Elaborate reads a single inference snapshot. The caller is responsible for
// determining whether type checking succeeded. Evidence is not a proof that an
// unchecked value matches its type. Use a new info after changing the AST.
func Elaborate(inf *types.Inferencer) *Info {
	return NewCatalog().Elaborate(inf)
}

// Elaborate projects this snapshot using the session registry.
func (c *Catalog) Elaborate(inf *types.Inferencer) *Info {
	p := &Info{registry: c.registry, decls: make(map[*ast.StructDef]typerep.ID), identities: make(map[*ast.StructDef]typerep.Key), exprs: make(map[ast.Expr]typerep.Expr), calls: make(map[ast.Expr][]typerep.Expr), constructors: make(map[ast.Expr][]typerep.Expr), applications: make(map[ast.Expr][]typerep.Expr), patterns: make(map[ast.Expr]map[int]map[string]Pattern)}
	if inf == nil {
		return p
	}
	p.source = inf.DeclarationID(ast.Position{})
	p.funcParams = make(map[*ast.FuncDef]*FuncInfo)
	recordFunc := func(f *ast.FuncDef) {
		if len(f.TypeParams) > 0 {
			p.funcParams[f] = &FuncInfo{params: p.Params(f.TypeParams)}
		}
	}
	for s, t := range inf.StmtTypes {
		if f, ok := s.(*ast.FuncDef); ok {
			recordFunc(f)
		}
		if d, ok := s.(*ast.StructDef); ok {
			for _, m := range d.Methods {
				recordFunc(m)
			}
			if st, ok := t.(*types.StructType); ok {
				p.decls[d] = st.DeclID
				p.identities[d] = st.IdentityKey()
			}
		}
	}
	var project func(types.Type, map[types.Type]bool) typerep.Expr
	var args func([]types.Type, map[types.Type]bool) []typerep.Expr
	args = func(ts []types.Type, active map[types.Type]bool) []typerep.Expr {
		out := make([]typerep.Expr, len(ts))
		for i, t := range ts {
			out[i] = project(t, active)
		}
		return out
	}
	project = func(t types.Type, active map[types.Type]bool) typerep.Expr {
		if t == nil || active[t] {
			return typerep.Expr{}
		}
		active[t] = true
		defer delete(active, t)
		switch x := t.(type) {
		case types.PrimType:
			return typerep.Primitive(string(x))
		case *types.TypeParamType:
			return typerep.Param(x.ParamID)
		case *types.StructType:
			origin := x
			if x.GenericOrigin != nil {
				origin = x.GenericOrigin
			}
			id := origin.IdentityKey()
			if !id.Valid() || len(origin.TypeParams) != len(x.TypeArgs) {
				return typerep.Expr{}
			}
			return typerep.Named(id, args(x.TypeArgs, active)...)
		case *types.TupleType:
			return typerep.Tuple(x.IsVariadic, args(x.Elems, active)...)
		case *types.DictType:
			return typerep.Dict(project(x.Key, active), project(x.Value, active))
		case *types.UnionType:
			return typerep.Union(args(x.Members, active)...)
		}
		return typerep.Expr{}
	}
	convert := func(ts []types.Type) []typerep.Expr {
		es := args(ts, map[types.Type]bool{})
		for i, e := range es {
			es[i] = p.registry.Prepare(e)
		}
		return es
	}
	for e, t := range inf.ExprTypes {
		p.exprs[e] = p.registry.Prepare(project(t, map[types.Type]bool{}))
		switch x := t.(type) {
		case *types.StructType:
			p.constructors[e] = convert(x.TypeArgs)
		case *types.FuncType:
			p.applications[e] = convert(x.TypeArgs)
		}
	}
	for e, ts := range inf.CallTypeArgs {
		p.calls[e] = convert(ts)
	}
	for e := range inf.ExprTypes {
		if c, ok := e.(*ast.CallExpr); ok && len(p.calls[e]) == 0 {
			p.calls[e] = p.applications[c.Callee]
		}
	}

	for e, cases := range inf.PatternTypes {
		m := make(map[int]map[string]Pattern)
		for i, resolutions := range cases {
			entries := make(map[string]Pattern)
			for text, t := range resolutions {
				if st, ok := t.(*types.StructType); ok {
					origin := st
					if st.GenericOrigin != nil {
						origin = st.GenericOrigin
					}
					id := origin.IdentityKey()
					ts := st.TypeArgs
					kind := PatternNamed
					if !id.Valid() && origin.DeclModule == "" {
						// Built-in/synthetic declarations do not carry source IDs.
						kind = PatternLegacy
					}
					entries[text] = Pattern{Kind: kind, Decl: id, Bare: len(ts) == 0, Expr: p.registry.Prepare(typerep.Named(id, convert(ts)...))}
				} else if _, ok := t.(*types.TypeParamType); ok {
					entries[text] = Pattern{Kind: PatternParameter, Expr: project(t, map[types.Type]bool{})}
				} else {
					entries[text] = Pattern{Kind: PatternLegacy}
				}
			}
			m[i] = entries
		}
		p.patterns[e] = m
	}
	return p
}

// Pattern holds a resolved nominal pattern; other pattern kinds keep legacy evaluation.
// Bare generic declarations match every specialization of that declaration.
type PatternKind uint8

const (
	PatternAbsent PatternKind = iota
	PatternLegacy
	PatternNamed
	PatternParameter
)

type Pattern struct {
	Kind PatternKind
	Decl typerep.Key
	Bare bool
	Expr typerep.Expr
}

func (p *Info) Pattern(e ast.Expr, index int, text string) Pattern {
	if p == nil {
		return Pattern{}
	}
	return p.patterns[e][index][strings.TrimSpace(text)]
}
