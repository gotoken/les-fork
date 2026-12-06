// Package elab projects existing inference results into runtime type expressions.
// The prototype never solves constraints, reparses annotations, or mutates types.
package elab

import (
	"strings"

	"les/pkg/ast"
	"les/pkg/typerep"
	"les/pkg/types"
)

// Info is immutable after construction. Its AST keys are valid only for the
// exact parsed program and inference results used to build it.
// Function/interface identity and Self remain unavailable. Imported declarations
// are resolved via a session catalog during elaboration.
type Info struct {
	unit         uint64
	decls        map[*ast.StructDef]typerep.ID
	exprs        map[ast.Expr]typerep.Expr
	calls        map[ast.Expr][]typerep.Expr
	constructors map[ast.Expr][]typerep.Expr
	applications map[ast.Expr][]typerep.Expr
	patterns     map[ast.Expr]map[int]map[string]Pattern
}

func (p *Info) id(pos ast.Position) typerep.ID {
	return typerep.ID{Unit: p.unit, Line: pos.Line, Col: pos.Col}
}

// Decl returns the identity of a locally declared struct, if known.
func (p *Info) Decl(d *ast.StructDef) typerep.ID {
	if p == nil {
		return typerep.ID{}
	}
	return p.decls[d]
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
func (p *Info) Expr(e ast.Expr, b typerep.Bindings) typerep.Rep {
	if p == nil {
		return typerep.Rep{}
	}
	return typerep.Resolve(p.exprs[e], b)
}
func (p *Info) Call(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return typerep.ResolveArgs(p.calls[e], b)
}
func (p *Info) Constructor(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return typerep.ResolveArgs(p.constructors[e], b)
}
func (p *Info) Application(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return typerep.ResolveArgs(p.applications[e], b)
}

// Elaborate reads a single inference snapshot. The caller is responsible for
// determining whether type checking succeeded. Evidence is not a proof that an
// unchecked value matches its type. Use a new info after changing the AST.
func Elaborate(inf *types.Inferencer) *Info {
	return NewCatalog().Elaborate("", nil, inf)
}

// Elaborate registers this snapshot and projects only its own AST. Imported
// type objects must have been registered by the static loader before this call.
func (c *Catalog) Elaborate(filename string, source []byte, inf *types.Inferencer) *Info {
	p := &Info{unit: c.register(filename, source, inf), decls: make(map[*ast.StructDef]typerep.ID), exprs: make(map[ast.Expr]typerep.Expr), calls: make(map[ast.Expr][]typerep.Expr), constructors: make(map[ast.Expr][]typerep.Expr), applications: make(map[ast.Expr][]typerep.Expr), patterns: make(map[ast.Expr]map[int]map[string]Pattern)}
	if inf == nil {
		return p
	}
	for s, t := range inf.StmtTypes {
		if d, ok := s.(*ast.StructDef); ok {
			if st, ok := t.(*types.StructType); ok {
				p.decls[d] = c.structs[st]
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
			return typerep.Param(c.params[x])
		case *types.StructType:
			origin := x
			if x.GenericOrigin != nil {
				origin = x.GenericOrigin
			}
			id := c.structs[origin]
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
	convert := func(ts []types.Type) []typerep.Expr { return args(ts, map[types.Type]bool{}) }
	for e, t := range inf.ExprTypes {
		p.exprs[e] = project(t, map[types.Type]bool{})
		switch x := t.(type) {
		case *types.StructType:
			ts := x.TypeArgs
			if selected, ok := inf.StructTypeArgs[e]; ok {
				ts = selected
				origin := x
				if x.GenericOrigin != nil {
					origin = x.GenericOrigin
				}
				if len(ts) == len(origin.TypeParams) {
					p.exprs[e] = typerep.Named(c.structs[origin], convert(ts)...)
				} else {
					p.exprs[e] = typerep.Expr{}
				}
			}
			p.constructors[e] = convert(ts)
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
			for text, resolution := range resolutions {
				t := resolution.Type
				if st, ok := t.(*types.StructType); ok {
					origin := st
					if st.GenericOrigin != nil {
						origin = st.GenericOrigin
					}
					id := c.structs[origin]
					ts := st.TypeArgs
					if resolution.SelectedArgs != nil {
						ts = resolution.SelectedArgs
					}
					if id.Valid() {
						entries[text] = Pattern{Decl: id, Bare: len(ts) == 0, Expr: typerep.Named(id, convert(ts)...)}
					}
				} else if _, ok := t.(*types.TypeParamType); ok {
					entries[text] = Pattern{Expr: project(t, map[types.Type]bool{})}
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
type Pattern struct {
	Decl typerep.ID
	Bare bool
	Expr typerep.Expr
}

func (p *Info) Pattern(e ast.Expr, index int, text string) Pattern {
	if p == nil {
		return Pattern{}
	}
	return p.patterns[e][index][strings.TrimSpace(text)]
}
