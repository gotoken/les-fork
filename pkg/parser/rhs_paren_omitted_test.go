package parser

import (
	"testing"

	"les/pkg/ast"
	"les/pkg/lexer"
)

func parseNoErr(t *testing.T, input string) *ast.Program {
	t.Helper()
	p := NewParser(lexer.NewLexer(input))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parser errors for %q: %v", input, p.Errors())
	}
	return prog
}

func assertParenOmittedCall(t *testing.T, expr ast.Expr, wantArgs int, wantBlock bool) *ast.CallExpr {
	t.Helper()
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		t.Fatalf("expected *ast.CallExpr, got %T (%#v)", expr, expr)
	}
	if !call.ParenOmitted {
		t.Fatalf("expected ParenOmitted=true, got false: %#v", call)
	}
	if len(call.Args) != wantArgs {
		t.Fatalf("expected %d args, got %d: %#v", wantArgs, len(call.Args), call.Args)
	}
	if (call.Block != nil) != wantBlock {
		t.Fatalf("expected block=%v, got %v", wantBlock, call.Block != nil)
	}
	return call
}

func TestRhsParenOmittedCalls(t *testing.T) {
	t.Run("var decl", func(t *testing.T) {
		prog := parseNoErr(t, "y = f 42")
		vd := prog.Body[0].(*ast.VarDecl)
		assertParenOmittedCall(t, vd.Value, 1, false)
	})

	t.Run("annotated var decl", func(t *testing.T) {
		prog := parseNoErr(t, "y: Int = f 42")
		vd := prog.Body[0].(*ast.VarDecl)
		assertParenOmittedCall(t, vd.Value, 1, false)
	})

	t.Run("member assign", func(t *testing.T) {
		prog := parseNoErr(t, "obj.x = f 42")
		ma := prog.Body[0].(*ast.MemberAssignStmt)
		assertParenOmittedCall(t, ma.Value, 1, false)
	})

	t.Run("at member assign", func(t *testing.T) {
		prog := parseNoErr(t, "@x = f 42")
		ma := prog.Body[0].(*ast.MemberAssignStmt)
		assertParenOmittedCall(t, ma.Value, 1, false)
	})

	t.Run("unpack with paren", func(t *testing.T) {
		prog := parseNoErr(t, "(a, b) = f 42")
		ud := prog.Body[0].(*ast.UnpackDecl)
		assertParenOmittedCall(t, ud.Value, 1, false)
	})

	t.Run("unpack without paren", func(t *testing.T) {
		prog := parseNoErr(t, "a, b = f 42")
		ud := prog.Body[0].(*ast.UnpackDecl)
		assertParenOmittedCall(t, ud.Value, 1, false)
	})

	t.Run("return and break", func(t *testing.T) {
		prog := parseNoErr(t, "def g():\n    for:\n        break f 42\n    return f 42\n")
		fn := prog.Body[0].(*ast.FuncDef)
		fs := fn.Body[0].(*ast.ForStmt)
		bs := fs.Body[0].(*ast.BreakStmt)
		assertParenOmittedCall(t, bs.Value, 1, false)
		rs := fn.Body[1].(*ast.ReturnStmt)
		assertParenOmittedCall(t, rs.Value, 1, false)
	})

	t.Run("inline func body", func(t *testing.T) {
		prog := parseNoErr(t, "def g(): y = f 42\n")
		fn := prog.Body[0].(*ast.FuncDef)
		vd := fn.Body[0].(*ast.VarDecl)
		assertParenOmittedCall(t, vd.Value, 1, false)
	})

	t.Run("struct typed and untyped defaults", func(t *testing.T) {
		prog := parseNoErr(t, "struct S:\n    x: Int = f 42\n    y = g 1, 2\n")
		sd := prog.Body[0].(*ast.StructDef)
		assertParenOmittedCall(t, sd.Fields[0].DefaultValue, 1, false)
		assertParenOmittedCall(t, sd.Fields[1].DefaultValue, 2, false)
	})

	t.Run("inline else return and break", func(t *testing.T) {
		prog := parseNoErr(t, "def g():\n    x = a else return f 42\n    for:\n        y = b else break f 7\n")
		fn := prog.Body[0].(*ast.FuncDef)
		ee1 := fn.Body[0].(*ast.VarDecl).Value.(*ast.ElseExpr)
		assertParenOmittedCall(t, ee1.Body[0].(*ast.ReturnStmt).Value, 1, false)
		fs := fn.Body[1].(*ast.ForStmt)
		ee2 := fs.Body[0].(*ast.VarDecl).Value.(*ast.ElseExpr)
		assertParenOmittedCall(t, ee2.Body[0].(*ast.BreakStmt).Value, 1, false)
	})

	t.Run("module, member, parenthesized receiver, and safe member callees", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			code string
			safe bool
		}{
			{"module access", "y = mod::f 42", false},
			{"member access", "y = obj.m 42", false},
			{"parenthesized receiver member", "y = (obj).m 42", false},
			{"safe member access", "y = obj?.m 42", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				prog := parseNoErr(t, tc.code)
				vd := prog.Body[0].(*ast.VarDecl)
				if tc.safe {
					chain := vd.Value.(*ast.OptionalChainExpr)
					_, steps := ast.UnwindOptionalChain(chain)
					assertParenOmittedCall(t, steps[len(steps)-1], 1, false)
				} else {
					assertParenOmittedCall(t, vd.Value, 1, false)
				}
			})
		}
	})

	t.Run("multi-arg and unpack", func(t *testing.T) {
		prog := parseNoErr(t, "y = f 1, 2\na, b = f 1, 2\n")
		assertParenOmittedCall(t, prog.Body[0].(*ast.VarDecl).Value, 2, false)
		assertParenOmittedCall(t, prog.Body[1].(*ast.UnpackDecl).Value, 2, false)
	})

	t.Run("block arg and trailing do block on rhs", func(t *testing.T) {
		prog := parseNoErr(t, "y = f match v:\n    case Int: 1\nz = 2\n")
		if len(prog.Body) != 2 {
			t.Fatalf("expected 2 stmts, got %d", len(prog.Body))
		}
		assertParenOmittedCall(t, prog.Body[0].(*ast.VarDecl).Value, 1, false)

		prog2 := parseNoErr(t, "y = f a do:\n    print a\nz = 2\n")
		if len(prog2.Body) != 2 {
			t.Fatalf("expected 2 stmts, got %d", len(prog2.Body))
		}
		assertParenOmittedCall(t, prog2.Body[0].(*ast.VarDecl).Value, 1, true)
	})
}

func TestRhsParenOmittedDelimiterProtectionAndEdgeCases(t *testing.T) {
	t.Run("delimited else does not swallow outer comma", func(t *testing.T) {
		prog1 := parseNoErr(t, "foo(a else exit 1, 2)")
		outer1 := prog1.Body[0].(*ast.ExprStmt).Value.(*ast.CallExpr)
		if len(outer1.Args) != 2 {
			t.Fatalf("expected 2 outer args for foo(a else exit 1, 2), got %d", len(outer1.Args))
		}
		ee1 := outer1.Args[0].(*ast.ElseExpr)
		assertParenOmittedCall(t, ee1.Body[0].(*ast.ExprStmt).Value, 1, false)

		prog2 := parseNoErr(t, "foo(a else return f 1, 2)")
		outer2 := prog2.Body[0].(*ast.ExprStmt).Value.(*ast.CallExpr)
		if len(outer2.Args) != 2 {
			t.Fatalf("expected 2 outer args for foo(a else return f 1, 2), got %d", len(outer2.Args))
		}
		ee2 := outer2.Args[0].(*ast.ElseExpr)
		assertParenOmittedCall(t, ee2.Body[0].(*ast.ReturnStmt).Value, 1, false)

		prog3 := parseNoErr(t, "(a else exit 1, 2)")
		tup := prog3.Body[0].(*ast.ExprStmt).Value.(*ast.TupleLit)
		if len(tup.Elements) != 2 {
			t.Fatalf("expected 2 tuple elements, got %d", len(tup.Elements))
		}

		prog4 := parseNoErr(t, "arr[a else exit 1]")
		idx := prog4.Body[0].(*ast.ExprStmt).Value.(*ast.IndexExpr)
		assertParenOmittedCall(t, idx.Index.(*ast.ElseExpr).Body[0].(*ast.ExprStmt).Value, 1, false)

		prog5 := parseNoErr(t, "foo(a else: +; f 1, 2 ;;)")
		outer5 := prog5.Body[0].(*ast.ExprStmt).Value.(*ast.CallExpr)
		ee5 := outer5.Args[0].(*ast.ElseExpr)
		assertParenOmittedCall(t, ee5.Body[0].(*ast.ExprStmt).Value, 2, false)
	})

	t.Run("precedence and whitespace interactions", func(t *testing.T) {
		// y = f x + 1 -> f(x + 1)
		p1 := parseNoErr(t, "y = f x + 1")
		c1 := assertParenOmittedCall(t, p1.Body[0].(*ast.VarDecl).Value, 1, false)
		if bin, ok := c1.Args[0].(*ast.BinaryExpr); !ok || bin.Op != "+" {
			t.Fatalf("expected BinaryExpr inside f(...), got %T", c1.Args[0])
		}

		// y = f x |> g -> f(g(x))
		p2 := parseNoErr(t, "y = f x |> g")
		c2 := assertParenOmittedCall(t, p2.Body[0].(*ast.VarDecl).Value, 1, false)
		if _, ok := c2.Args[0].(*ast.CallExpr); !ok {
			t.Fatalf("expected piped CallExpr inside f(...), got %T", c2.Args[0])
		}

		// y = load path else fallback -> load(path else fallback)
		p3 := parseNoErr(t, "y = load path else fallback")
		c3 := assertParenOmittedCall(t, p3.Body[0].(*ast.VarDecl).Value, 1, false)
		if _, ok := c3.Args[0].(*ast.ElseExpr); !ok {
			t.Fatalf("expected ElseExpr inside load(...), got %T", c3.Args[0])
		}

		// y = load(path) else fallback -> (load(path)) else fallback
		p4 := parseNoErr(t, "y = load(path) else fallback")
		if _, ok := p4.Body[0].(*ast.VarDecl).Value.(*ast.ElseExpr); !ok {
			t.Fatalf("expected outer ElseExpr, got %T", p4.Body[0].(*ast.VarDecl).Value)
		}

		// y = x -1 -> x(-1), whereas y = x - 1 -> x - 1
		p5 := parseNoErr(t, "y = x -1\nz = x - 1\n")
		c5 := assertParenOmittedCall(t, p5.Body[0].(*ast.VarDecl).Value, 1, false)
		if u, ok := c5.Args[0].(*ast.UnaryExpr); !ok || u.Op != "-" {
			t.Fatalf("expected UnaryExpr '-' in x -1, got %T", c5.Args[0])
		}
		if b5, ok := p5.Body[1].(*ast.VarDecl).Value.(*ast.BinaryExpr); !ok || b5.Op != "-" {
			t.Fatalf("expected BinaryExpr '-' in x - 1, got %T", p5.Body[1].(*ast.VarDecl).Value)
		}

		// y = arr [0] -> arr([0]), whereas y = arr[0] -> IndexExpr
		p6 := parseNoErr(t, "y = arr [0]\nz = arr[0]\n")
		c6 := assertParenOmittedCall(t, p6.Body[0].(*ast.VarDecl).Value, 1, false)
		if _, ok := c6.Args[0].(*ast.TupleLit); !ok {
			t.Fatalf("expected TupleLit arg in arr [0], got %T", c6.Args[0])
		}
		if _, ok := p6.Body[1].(*ast.VarDecl).Value.(*ast.IndexExpr); !ok {
			t.Fatalf("expected IndexExpr in arr[0], got %T", p6.Body[1].(*ast.VarDecl).Value)
		}

		// y = f (x).Type() -> f((x).Type()), whereas y = f(x).Type() -> (f(x)).Type()
		p7 := parseNoErr(t, "y = f (x).Type()\nz = f(x).Type()\n")
		c7 := assertParenOmittedCall(t, p7.Body[0].(*ast.VarDecl).Value, 1, false)
		if _, ok := c7.Args[0].(*ast.CallExpr); !ok {
			t.Fatalf("expected CallExpr arg in f (x).Type(), got %T", c7.Args[0])
		}
		if _, ok := p7.Body[1].(*ast.VarDecl).Value.(*ast.CallExpr); !ok {
			t.Fatalf("expected outer CallExpr in f(x).Type(), got %T", p7.Body[1].(*ast.VarDecl).Value)
		}

		// y = x! -> ForceExpr, y = f -> Identifier
		p8 := parseNoErr(t, "y = x!\nz = f\n")
		if _, ok := p8.Body[0].(*ast.VarDecl).Value.(*ast.ForceExpr); !ok {
			t.Fatalf("expected ForceExpr for x!, got %T", p8.Body[0].(*ast.VarDecl).Value)
		}
		if id, ok := p8.Body[1].(*ast.VarDecl).Value.(*ast.Identifier); !ok || id.Name != "f" {
			t.Fatalf("expected Identifier f, got %T", p8.Body[1].(*ast.VarDecl).Value)
		}
	})

	t.Run("excluded positions remain syntax errors", func(t *testing.T) {
		badCases := []struct {
			name string
			code string
		}{
			{"spaced postfix force on rhs", "y = x !\n"},
			{"parenthesized rhs call", "y = (f 42)\n"},
			{"binary nested call", "y = 1 + f 42\n"},
			{"bracketed list call", "y = [f 42]\n"},
			{"dict value call", "y = {\"k\": f 42}\n"},
			{"nested call arg", "y = g(f 42)\n"},
			{"param default call", "def g(x = f 1, y = 2):\n    x\n"},
			{"inline lambda in call", "map(xs, |x|: f x, 2)\n"},
			{"if header condition", "if f 42:\n    1\n"},
		}
		for _, bc := range badCases {
			t.Run(bc.name, func(t *testing.T) {
				p := NewParser(lexer.NewLexer(bc.code))
				_ = p.ParseProgram()
				if len(p.Errors()) == 0 {
					t.Fatalf("expected syntax error for %q, got none", bc.code)
				}
			})
		}
	})
}
