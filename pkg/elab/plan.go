// Package elab projects existing inference results into runtime type expressions.
// The prototype never solves constraints, reparses annotations, or mutates types.
package elab

import (
	"sync/atomic"

	"les/pkg/ast"
	"les/pkg/typerep"
	"les/pkg/types"
)

var units atomic.Uint64

// Plan is immutable after construction. Its AST keys are valid only for the
// exact parsed program and inference results used to build it.
// Imported declarations, function/interface identity and Self are intentionally
// unavailable in this first local-program prototype.
type Plan struct {
	unit         uint64
	exprs        map[ast.Expr]typerep.Expr
	calls        map[ast.Expr][]typerep.Expr
	constructors map[ast.Expr][]typerep.Expr
	applications map[ast.Expr][]typerep.Expr
}

func (p *Plan) id(pos ast.Position) typerep.ID {
	return typerep.ID{Unit: p.unit, Line: pos.Line, Col: pos.Col}
}
func (p *Plan) Params(ps []ast.TypeParam) []typerep.ID {
	if p == nil || len(ps) == 0 {
		return nil
	}
	ids := make([]typerep.ID, len(ps))
	for i, param := range ps {
		ids[i] = p.id(param.Pos())
	}
	return ids
}
func (p *Plan) Expr(e ast.Expr, b typerep.Bindings) typerep.Rep {
	if p == nil {
		return typerep.Rep{}
	}
	return typerep.Resolve(p.exprs[e], b)
}
func (p *Plan) Call(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return typerep.ResolveArgs(p.calls[e], b)
}
func (p *Plan) Constructor(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return typerep.ResolveArgs(p.constructors[e], b)
}
func (p *Plan) Application(e ast.Expr, b typerep.Bindings) []typerep.Rep {
	if p == nil {
		return nil
	}
	return typerep.ResolveArgs(p.applications[e], b)
}

// Elaborate reads a single inference snapshot. The caller is responsible for
// determining whether type checking succeeded. Evidence is not a proof that an
// unchecked value matches its type. Use a new plan after changing the AST.
func Elaborate(inf *types.Inferencer) *Plan {
	p := &Plan{unit: units.Add(1), exprs: make(map[ast.Expr]typerep.Expr), calls: make(map[ast.Expr][]typerep.Expr), constructors: make(map[ast.Expr][]typerep.Expr), applications: make(map[ast.Expr][]typerep.Expr)}
	if inf == nil {
		return p
	}
	decls := map[*types.StructType]typerep.ID{}
	for s, t := range inf.StmtTypes {
		if d, ok := s.(*ast.StructDef); ok {
			if st, ok := t.(*types.StructType); ok {
				decls[st] = p.id(d.Pos())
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
			if a, ok := inf.ParamOrigins[x]; ok {
				return typerep.Param(p.id(a.Pos()))
			}
		case *types.StructType:
			origin := x
			if x.GenericOrigin != nil {
				origin = x.GenericOrigin
			}
			id := decls[origin]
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
	return p
}
