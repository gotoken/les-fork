package imports

import (
	"unicode"

	"les/pkg/ast"
)

// ref is one use of a module name as a qualifier (name::Member). Type
// annotations are kept as text in the AST, so a name inside one has the
// position of the construct that holds the annotation.
type ref struct {
	Name string
	Pos  ast.Position
}

// refs lists the module names used in stmt and the import statements nested
// inside it. A name before "::" always names a module: variables and types are
// never looked up there.
func refs(stmt ast.Stmt) (used []ref, nested []*ast.ImportStmt) {
	c := &collector{}
	c.stmt(stmt)
	return c.used, c.nested
}

type collector struct {
	used   []ref
	nested []*ast.ImportStmt
}

func (c *collector) annot(annot string, pos ast.Position) {
	runes := []rune(annot)
	for i := 0; i < len(runes); {
		if runes[i] == '/' {
			if next := ast.SkipRegexInTypeAnnot(runes, i); next > i {
				i = next
				continue
			}
		}
		if !unicode.IsLetter(runes[i]) && runes[i] != '_' {
			i++
			continue
		}
		start := i
		for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
			i++
		}
		if i+1 < len(runes) && runes[i] == ':' && runes[i+1] == ':' {
			c.used = append(c.used, ref{Name: string(runes[start:i]), Pos: pos})
			i += 2
			for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
				i++
			}
		}
	}
}

func (c *collector) typeParams(tps []ast.TypeParam) {
	for _, tp := range tps {
		c.annot(tp.Constraint, tp.Position)
		c.annot(tp.Default, tp.Position)
	}
}

func (c *collector) params(params []ast.FuncParam) {
	for i := range params {
		c.param(&params[i])
	}
}

func (c *collector) param(p *ast.FuncParam) {
	if p == nil {
		return
	}
	c.annot(p.TypeAnnot, p.Position)
	c.expr(p.DefaultValue)
}

func (c *collector) funcDef(f *ast.FuncDef) {
	c.typeParams(f.TypeParams)
	c.params(f.Params)
	c.param(f.BlockParam)
	c.annot(f.ReturnType, f.Position)
	c.stmts(f.Body)
}

func (c *collector) stmts(body []ast.Stmt) {
	for _, s := range body {
		c.stmt(s)
	}
}

func (c *collector) stmt(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case *ast.ImportStmt:
		c.nested = append(c.nested, s)
	case *ast.VarDecl:
		c.annot(s.TypeAnnot, s.Position)
		c.expr(s.Value)
	case *ast.UnpackDecl:
		c.expr(s.Value)
	case *ast.MemberAssignStmt:
		c.expr(s.Target)
		c.expr(s.Value)
	case *ast.ExprStmt:
		c.expr(s.Value)
	case *ast.ReturnStmt:
		c.expr(s.Value)
	case *ast.BreakStmt:
		c.expr(s.Value)
	case *ast.ForStmt:
		c.expr(s.Cond)
		c.stmts(s.Body)
	case *ast.IfStmt:
		c.expr(s.Cond)
		c.stmts(s.ThenBody)
		c.stmts(s.ElseBody)
	case *ast.FuncDef:
		c.funcDef(s)
	case *ast.StructDef:
		c.typeParams(s.TypeParams)
		for _, f := range s.Fields {
			c.annot(f.TypeAnnot, f.Position)
			c.expr(f.DefaultValue)
		}
		for _, m := range s.Methods {
			c.funcDef(m)
		}
	case *ast.InterfaceDef:
		c.typeParams(s.TypeParams)
		for _, name := range s.Embedded {
			c.annot(name, s.Position)
		}
		for _, m := range s.Methods {
			c.typeParams(m.TypeParams)
			c.params(m.Params)
			c.param(m.BlockParam)
			c.annot(m.ReturnType, m.Position)
		}
	}
}

func (c *collector) exprs(list []ast.Expr) {
	for _, e := range list {
		c.expr(e)
	}
}

func (c *collector) block(b *ast.BlockLiteral) {
	if b != nil {
		c.params(b.Params)
		c.stmts(b.Body)
	}
}

func (c *collector) expr(expr ast.Expr) {
	switch e := expr.(type) {
	case *ast.ModuleAccessExpr:
		c.used = append(c.used, ref{Name: e.Module, Pos: e.Position})
	case *ast.MemberAccessExpr:
		c.expr(e.Target)
	case *ast.SafeMemberAccessExpr:
		c.expr(e.Target)
	case *ast.NamedArgExpr:
		c.expr(e.Value)
	case *ast.TupleLit:
		c.exprs(e.Elements)
	case *ast.SpreadExpr:
		c.expr(e.Expr)
	case *ast.DictLit:
		for _, entry := range e.Entries {
			c.expr(entry.Key)
			c.expr(entry.Value)
		}
	case *ast.IndexExpr:
		c.expr(e.Target)
		c.expr(e.Index)
		c.annot(e.TypeArg, e.Position)
	case *ast.SafeIndexExpr:
		c.expr(e.Target)
		c.expr(e.Index)
	case *ast.TypeInstExpr:
		c.expr(e.Target)
		for _, arg := range e.TypeArgs {
			c.annot(arg, e.Position)
		}
	case *ast.BinaryExpr:
		c.expr(e.Left)
		c.expr(e.Right)
	case *ast.CoalesceExpr:
		c.expr(e.Left)
		c.expr(e.Right)
	case *ast.UnaryExpr:
		c.expr(e.Expr)
	case *ast.ForceExpr:
		c.expr(e.Expr)
	case *ast.TernaryExpr:
		c.expr(e.Cond)
		c.expr(e.Then)
		c.expr(e.Else)
	case *ast.IsExpr:
		c.expr(e.Expr)
		c.annot(e.TypeAnnot, e.Position)
	case *ast.MatchExpr:
		c.expr(e.Target)
		for _, mc := range e.Cases {
			if mc.RegexPattern == nil {
				c.annot(mc.Pattern, mc.Position)
			}
			c.stmts(mc.Body)
		}
	case *ast.ElseExpr:
		c.expr(e.Left)
		c.stmts(e.Body)
	case *ast.CallExpr:
		c.expr(e.Callee)
		c.exprs(e.Args)
		c.block(e.Block)
	case *ast.SafeCallExpr:
		c.expr(e.Callee)
		c.exprs(e.Args)
		c.block(e.Block)
	case *ast.OptionalChainExpr:
		c.expr(e.Expr)
	case *ast.BlockLiteral:
		c.block(e)
	case *ast.LambdaExpr:
		c.params(e.Params)
		// A one-line lambda holds its expression in Body as well: walking both
		// would take time exponential in the nesting depth.
		if e.Expr != nil {
			c.expr(e.Expr)
		} else {
			c.stmts(e.Body)
		}
	}
}
