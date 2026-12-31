package parser

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"les/pkg/ast"
	"les/pkg/lexer"
)

// Precedence levels for operator precedence parsing.
const (
	PREC_LOWEST       = iota
	PREC_ELSE         // else (error handler)
	PREC_PIPE         // |>
	PREC_CALL_NOPAREN // lowest binary expr: f a + b binds as f(a + b)
	PREC_TERNARY      // ? :
	PREC_LOGICAL_OR   // ||
	PREC_LOGICAL_AND  // &&
	PREC_EQUALITY     // == !=
	PREC_IS           // is
	PREC_COMPARISON   // < <= > >=
	PREC_COALESCE     // ??
	PREC_BIT_OR       // |
	PREC_BIT_XOR      // ^
	PREC_BIT_AND      // &
	PREC_SHIFT        // << >>
	PREC_SUM          // + -
	PREC_PRODUCT      // * / %
	PREC_UNARY        // - ! ~
	PREC_CALL         // f()
	PREC_INDEX        // []
	PREC_DOT          // .
	PREC_SCOPE        // ::
	PREC_POSTFIX      // ! (postfix force)
)

type Parser struct {
	l                   *lexer.Lexer
	curToken            lexer.Token
	peekToken           lexer.Token
	errors              []string
	filename            string
	inParenOmissionCall bool
	atStatementStart    bool
	inClosureDepth      int
	delimiterDepth      int
	// inSameLineBody is true while a statement that starts on a header line,
	// after the colon of an if, else, for or case, is being parsed, including
	// whatever that statement contains on the same line. An if parsed in that
	// state does not take an else from a following line: such an else belongs
	// to an if that starts its own line, as it does when the same body is
	// written on its own indented line. Blocks that start on a new line
	// (indented or introduced by `+;`) clear it.
	inSameLineBody bool
	wrappedExprs   map[ast.Expr]bool
	pipeBlockCalls map[*ast.CallExpr]bool
}

func NewParser(l *lexer.Lexer) *Parser {
	p := &Parser{l: l}
	p.nextToken()
	p.nextToken()
	return p
}

func (p *Parser) SetFilename(filename string) {
	p.filename = filename
}

func (p *Parser) curPos() ast.Position {
	return ast.Position{Line: p.curToken.Line, Col: p.curToken.Col}
}

func (p *Parser) peekPos() ast.Position {
	return ast.Position{Line: p.peekToken.Line, Col: p.peekToken.Col}
}

func (p *Parser) addError(line, col int, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fn := p.filename
	if fn == "" {
		p.errors = append(p.errors, fmt.Sprintf("%d: %s at col %d", line, msg, col))
	} else {
		p.errors = append(p.errors, fmt.Sprintf("%s:%d: %s at col %d", fn, line, msg, col))
	}
}

func (p *Parser) nextToken() {
	p.curToken = p.peekToken
	p.peekToken = p.l.NextToken()
}

func (p *Parser) curTokenIs(t lexer.TokenType) bool {
	return p.curToken.Type == t
}

func (p *Parser) peekTokenIs(t lexer.TokenType) bool {
	return p.peekToken.Type == t
}

func (p *Parser) expectPeek(t lexer.TokenType) bool {
	if p.peekTokenIs(t) {
		p.nextToken()
		return true
	}
	p.addError(p.peekToken.Line, p.peekToken.Col, "expected %s, got %s", t.String(), lexer.FormatToken(p.peekToken))
	return false
}

func (p *Parser) skipNewlines() {
	for p.curTokenIs(lexer.TokenNewline) || p.curTokenIs(lexer.TokenSemicolon) {
		p.nextToken()
	}
}

func (p *Parser) ParseProgram() *ast.Program {
	prog := &ast.Program{
		Position: p.curPos(),
		Filename: p.filename,
		Body:     make([]ast.Stmt, 0),
	}
	p.skipNewlines()

	// Check optional file-level module declaration
	if p.curTokenIs(lexer.TokenModule) {
		modStmt := p.parseModuleDecl()
		if modStmt != nil {
			prog.ModuleName = modStmt.Name
			prog.Body = append(prog.Body, modStmt)
		}
		p.skipNewlines()
	}

	for !p.curTokenIs(lexer.TokenEOF) {
		prevTok := p.curToken
		stmt := p.parseStmt()
		if stmt != nil {
			prog.Body = append(prog.Body, stmt)
		}
		p.skipNewlines()
		if p.curToken == prevTok {
			p.nextToken()
		}
	}

	return prog
}

func (p *Parser) parseStmt() ast.Stmt {
	p.skipNewlines()
	if p.curTokenIs(lexer.TokenEOF) {
		return nil
	}
	var res ast.Stmt
	switch p.curToken.Type {
	case lexer.TokenModule:
		if s := p.parseModuleDecl(); s != nil {
			res = s
		}
	case lexer.TokenImport:
		if s := p.parseImportStmt(); s != nil {
			res = s
		}
	case lexer.TokenDef:
		if s := p.parseFuncDef(); s != nil {
			res = s
		}
	case lexer.TokenStruct:
		if s := p.parseStructDef(); s != nil {
			res = s
		}
	case lexer.TokenInterface:
		if s := p.parseInterfaceDef(); s != nil {
			res = s
		}
	case lexer.TokenIf:
		if s := p.parseIfStmt(); s != nil {
			res = s
		}
	case lexer.TokenFor:
		if s := p.parseForStmt(); s != nil {
			res = s
		}
	case lexer.TokenReturn:
		if s := p.parseReturnStmt(); s != nil {
			res = s
		}
	case lexer.TokenBreak:
		if p.inClosureDepth <= 0 {
			p.addError(p.curToken.Line, p.curToken.Col, "break outside of closure or loop")
		}
		if s := p.parseBreakStmt(); s != nil {
			res = s
		}
	case lexer.TokenContinue:
		if p.inClosureDepth <= 0 {
			p.addError(p.curToken.Line, p.curToken.Col, "continue outside of loop")
		}
		if s := p.parseContinueStmt(); s != nil {
			res = s
		}
	case lexer.TokenLParen:
		if p.isUnpackParenDeclStart() {
			if s := p.parseUnpackDeclWithParen(); s != nil {
				res = s
			}
		} else {
			res = p.parseExprStmt()
		}
	case lexer.TokenAt:
		if p.isAtMemberAssignOnCurrentLine() {
			res = p.parseAtMemberAssignStmt()
		} else {
			res = p.parseExprStmt()
		}
	case lexer.TokenIdent:
		// Check for unpacked assignment without paren: h, ...t = expr
		if p.peekTokenIs(lexer.TokenComma) && p.hasAssignOnCurrentLine() {
			res = p.parseUnpackDeclWithoutParen()
		} else if p.peekTokenIs(lexer.TokenDot) && p.isMemberAssignOnCurrentLine() {
			// Check for member assignment: `target.member = val`
			res = p.parseMemberAssignStmt()
		} else if p.peekTokenIs(lexer.TokenAssign) {
			// Check for assignment: `x = val` or `x: Int = val`
			res = p.parseVarDecl("")
		} else if p.peekTokenIs(lexer.TokenColon) {
			// type annotated assignment: x: Type = val
			res = p.parseAnnotatedVarDecl()
		} else {
			res = p.parseExprStmt()
		}
	default:
		res = p.parseExprStmt()
	}
	return res
}

func (p *Parser) parseImportStmt() *ast.ImportStmt {
	pos := p.curPos()
	p.nextToken() // consume 'import'
	var path string
	if p.curTokenIs(lexer.TokenIdent) || p.curTokenIs(lexer.TokenString) {
		path = p.curToken.Literal
	} else {
		p.addError(p.curToken.Line, p.curToken.Col, "expected identifier or string after import, got %s", lexer.FormatToken(p.curToken))
		return nil
	}
	alias := path
	if p.peekTokenIs(lexer.TokenIdent) && p.peekToken.Literal == "as" {
		p.nextToken() // advance to 'as'
		if !p.expectPeek(lexer.TokenIdent) {
			p.addError(p.peekToken.Line, p.peekToken.Col, "expected identifier after 'as'")
			return nil
		}
		alias = p.curToken.Literal
	}

	p.consumeStmtEnd(false)
	return &ast.ImportStmt{
		Position: pos,
		Path:     path,
		Alias:    alias,
	}
}

func (p *Parser) parseModuleDecl() *ast.ModuleDecl {
	pos := p.curPos()
	p.nextToken() // consume 'module'
	if !p.curTokenIs(lexer.TokenIdent) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected identifier after module, got %s", lexer.FormatToken(p.curToken))
		return nil
	}
	name := p.curToken.Literal
	p.consumeStmtEnd(false)
	return &ast.ModuleDecl{Position: pos, Name: name}
}

func (p *Parser) parseStructDef() *ast.StructDef {
	pos := p.curPos()
	p.nextToken() // consume 'struct'
	if !p.curTokenIs(lexer.TokenIdent) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected struct name after struct")
		return nil
	}
	name := p.curToken.Literal

	var typeParams []ast.TypeParam
	if p.peekTokenIs(lexer.TokenLBracket) {
		typeParams = p.parseTypeParams()
	}

	if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken() // advance to ':'
	} else {
		p.addError(p.peekToken.Line, p.peekToken.Col, "expected ':' after struct name")
		return nil
	}

	p.nextToken() // consume ':'
	p.skipNewlines()

	if !p.curTokenIs(lexer.TokenIndent) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected indent after struct declaration")
		return nil
	}
	p.nextToken() // consume TokenIndent

	var fields []ast.StructField
	var methods []*ast.FuncDef

	p.skipNewlines()
	for !p.curTokenIs(lexer.TokenDedent) && !p.curTokenIs(lexer.TokenEOF) {
		if p.curTokenIs(lexer.TokenDef) {
			m := p.parseFuncDef()
			if m != nil {
				methods = append(methods, m)
			}
		} else if p.curTokenIs(lexer.TokenIdent) {
			fPos := p.curPos()
			ident := p.curToken.Literal
			if p.peekTokenIs(lexer.TokenColon) {
				// field with type: x: Int [= expr]
				p.nextToken() // advance to ':'
				p.nextToken() // consume ':', advance to type start
				prevErrors := len(p.errors)
				typeAnnot := p.parseTypeAnnotString()
				var defaultVal ast.Expr
				if p.curTokenIs(lexer.TokenAssign) {
					p.nextToken() // consume '='
					prevErrors = len(p.errors)
					defaultVal = p.parseExprAtStart(PREC_LOWEST)
				} else if p.peekTokenIs(lexer.TokenAssign) {
					p.nextToken() // advance to '='
					p.nextToken() // consume '='
					prevErrors = len(p.errors)
					defaultVal = p.parseExprAtStart(PREC_LOWEST)
				}
				fields = append(fields, ast.StructField{
					Position:     fPos,
					Name:         ident,
					TypeAnnot:    typeAnnot,
					DefaultValue: defaultVal,
					IsEmbedded:   false,
				})
				p.finishExprStmt(prevErrors, defaultVal)
			} else if p.peekTokenIs(lexer.TokenAssign) {
				// untyped field with default value: x = expr
				p.nextToken() // advance to '='
				p.nextToken() // consume '='
				prevErrors := len(p.errors)
				defaultVal := p.parseExprAtStart(PREC_LOWEST)
				fields = append(fields, ast.StructField{
					Position:     fPos,
					Name:         ident,
					TypeAnnot:    "",
					DefaultValue: defaultVal,
					IsEmbedded:   false,
				})
				p.finishExprStmt(prevErrors, defaultVal)
			} else {
				// Embedded struct type: e.g. Person, Base[T], or mod::Base[T]
				var typeAnnot string
				fieldName := ident
				prevErrors := len(p.errors)
				if p.peekTokenIs(lexer.TokenLBracket) || p.peekTokenIs(lexer.TokenColonColon) {
					typeAnnot = strings.TrimSpace(p.parseTypeAnnotString())
					if strings.Contains(typeAnnot, "::") {
						parts := strings.Split(typeAnnot, "::")
						lastPart := parts[len(parts)-1]
						if bracketIdx := strings.Index(lastPart, "["); bracketIdx != -1 {
							fieldName = lastPart[:bracketIdx]
						} else {
							fieldName = lastPart
						}
					}
				} else {
					typeAnnot = ident
				}
				fields = append(fields, ast.StructField{
					Position:   fPos,
					Name:       fieldName,
					TypeAnnot:  typeAnnot,
					IsEmbedded: true,
				})
				p.consumeStmtEnd(len(p.errors) > prevErrors)
			}
		} else if isOperatorMethodToken(p.curToken.Type) && p.peekTokenIs(lexer.TokenLParen) {
			// Operator method without 'def': e.g. +(other: Vec2): Vec2
			opPos := p.curPos()
			opName := p.parseOperatorMethodName()
			if opName != "" && p.expectPeek(lexer.TokenLParen) {
				params, blockParam := p.parseFuncParams()
				returnType, body := p.parseFuncReturnTypeAndBody()
				methods = append(methods, &ast.FuncDef{
					Position:   opPos,
					Name:       opName,
					Params:     params,
					BlockParam: blockParam,
					ReturnType: strings.TrimSpace(returnType),
					Body:       body,
				})
			}
		} else {
			p.nextToken()
		}
		p.skipNewlines()
	}

	if p.curTokenIs(lexer.TokenDedent) {
		p.nextToken()
	}

	return &ast.StructDef{
		Position:   pos,
		Name:       name,
		TypeParams: typeParams,
		Fields:     fields,
		Methods:    methods,
	}
}

func (p *Parser) parseInterfaceDef() *ast.InterfaceDef {
	pos := p.curPos()
	p.nextToken() // consume 'interface'
	if !p.curTokenIs(lexer.TokenIdent) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected interface name after interface")
		return nil
	}
	name := p.curToken.Literal

	var typeParams []ast.TypeParam
	if p.peekTokenIs(lexer.TokenLBracket) {
		typeParams = p.parseTypeParams()
	}

	if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken() // advance to ':'
	} else {
		p.addError(p.peekToken.Line, p.peekToken.Col, "expected ':' after interface name")
		return nil
	}

	p.nextToken() // consume ':'
	p.skipNewlines()

	if !p.curTokenIs(lexer.TokenIndent) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected indent after interface declaration")
		return nil
	}
	p.nextToken() // consume TokenIndent

	var embedded []string
	var methods []ast.MethodSig

	p.skipNewlines()
	for !p.curTokenIs(lexer.TokenDedent) && !p.curTokenIs(lexer.TokenEOF) {
		if p.curTokenIs(lexer.TokenIdent) {
			mPos := p.curPos()
			ident := p.curToken.Literal
			var mTypeParams []ast.TypeParam
			if p.peekTokenIs(lexer.TokenLBracket) && isGenericMethodLookahead(p.peekToken.Literal+p.l.PeekRestOfLine()) {
				mTypeParams = p.parseTypeParams()
			}
			if p.peekTokenIs(lexer.TokenLParen) {
				// Method signature: ident(params...): ReturnType
				p.nextToken() // advance to '('
				params, blockParam := p.parseFuncParams()
				prevErrors := len(p.errors)
				retType := "()"
				if p.curTokenIs(lexer.TokenColon) {
					p.nextToken() // consume ':'
					retType = p.parseTypeAnnotString()
				} else if p.peekTokenIs(lexer.TokenColon) {
					p.nextToken() // advance to ':'
					p.nextToken() // consume ':'
					retType = p.parseTypeAnnotString()
				}
				methods = append(methods, ast.MethodSig{
					Position:   mPos,
					Name:       ident,
					TypeParams: mTypeParams,
					Params:     params,
					BlockParam: blockParam,
					ReturnType: strings.TrimSpace(retType),
				})
				p.consumeStmtEnd(len(p.errors) > prevErrors)
			} else {
				// Embedded interface: e.g. Reader, Reader[T], or mod::Reader[T]
				var embName string
				prevErrors := len(p.errors)
				if p.peekTokenIs(lexer.TokenLBracket) || p.peekTokenIs(lexer.TokenColonColon) {
					embName = strings.TrimSpace(p.parseTypeAnnotString())
				} else {
					embName = ident
				}
				embedded = append(embedded, embName)
				p.consumeStmtEnd(len(p.errors) > prevErrors)
			}
		} else if isOperatorMethodToken(p.curToken.Type) {
			opPos := p.curPos()
			opName := p.parseOperatorMethodName()
			if opName == "" {
				p.addError(p.peekToken.Line, p.peekToken.Col, "expected %s in interface operator method name, got %s", lexer.TokenRBracket.String(), lexer.FormatToken(p.peekToken))
			}
			if opName != "" && p.expectPeek(lexer.TokenLParen) {
				params, blockParam := p.parseFuncParams()
				prevErrors := len(p.errors)
				retType := "()"
				if p.curTokenIs(lexer.TokenColon) {
					p.nextToken() // consume ':'
					retType = p.parseTypeAnnotString()
				} else if p.peekTokenIs(lexer.TokenColon) {
					p.nextToken() // advance to ':'
					p.nextToken() // consume ':'
					retType = p.parseTypeAnnotString()
				}
				methods = append(methods, ast.MethodSig{
					Position:   opPos,
					Name:       opName,
					Params:     params,
					BlockParam: blockParam,
					ReturnType: strings.TrimSpace(retType),
				})
				p.consumeStmtEnd(len(p.errors) > prevErrors)
			} else {
				// Recover at the same boundary as other interface members.
				// The name or the signature check has already reported an error.
				p.consumeStmtEnd(true)
			}
		} else {
			p.nextToken()
		}
		p.skipNewlines()
	}

	if p.curTokenIs(lexer.TokenDedent) {
		p.nextToken()
	}

	return &ast.InterfaceDef{
		Position:   pos,
		Name:       name,
		TypeParams: typeParams,
		Embedded:   embedded,
		Methods:    methods,
	}
}

func (p *Parser) parseFuncDef() *ast.FuncDef {
	// def name(params): body
	pos := p.curPos()
	p.nextToken() // consume 'def'
	var name string
	if p.curTokenIs(lexer.TokenIdent) {
		name = p.curToken.Literal
	} else if isOperatorMethodToken(p.curToken.Type) {
		name = p.parseOperatorMethodName()
	} else {
		p.addError(p.curToken.Line, p.curToken.Col, "expected function name after def")
		return nil
	}

	var typeParams []ast.TypeParam
	if p.peekTokenIs(lexer.TokenLBracket) {
		typeParams = p.parseTypeParams()
	}

	if !p.expectPeek(lexer.TokenLParen) {
		return nil
	}

	params, blockParam := p.parseFuncParams()

	returnType, body := p.parseFuncReturnTypeAndBody()

	return &ast.FuncDef{
		Position:   pos,
		Name:       name,
		TypeParams: typeParams,
		Params:     params,
		BlockParam: blockParam,
		ReturnType: strings.TrimSpace(returnType),
		Body:       body,
	}
}

// parseFuncReturnTypeAndBody parses what follows the parameter list of a
// function: an optional return type (`-> T` or `: T`) and the body. After the
// header colon, a newline starts an indented block. Otherwise the rest of the
// line is the return type if it is a type annotation followed by another ':'
// (see colonStartsReturnType), and else the inline body, a single statement.
func (p *Parser) parseFuncReturnTypeAndBody() (string, []ast.Stmt) {
	returnType := ""
	if p.peekTokenIs(lexer.TokenArrow) {
		p.nextToken() // advance to '->'
		p.nextToken() // consume '->', advance to return type
		returnType = p.parseTypeAnnotString()
		if p.peekTokenIs(lexer.TokenColon) {
			p.nextToken() // advance to ':'
		}
	} else if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken() // advance to ':'
		if p.colonStartsReturnType() {
			p.nextToken() // advance to return type
			returnType = p.parseTypeAnnotString()
			if p.peekTokenIs(lexer.TokenColon) {
				p.nextToken() // advance to ':'
			}
		}
	}

	if p.curTokenIs(lexer.TokenColon) && !p.peekEndsHeader() {
		p.nextToken() // consume ':', advance to the inline body
		return returnType, []ast.Stmt{p.parseStmt()}
	}
	return returnType, p.parseBlockBody()
}

// peekEndsHeader reports whether nothing follows the header colon on its line.
func (p *Parser) peekEndsHeader() bool {
	return p.peekTokenIs(lexer.TokenNewline) || p.peekTokenIs(lexer.TokenIndent) || p.peekTokenIs(lexer.TokenDedent) || p.peekTokenIs(lexer.TokenSemicolon) || p.peekTokenIs(lexer.TokenEOF)
}

// colonStartsReturnType is called with the header colon of a def as curToken.
// It reports whether the tokens that follow on the same line are a return type
// annotation terminated by another ':' (`def f(): Int: body`). It scans a copy
// of the lexer and consumes nothing. The tokens must be type-like (identifiers,
// '::', '|', '->', '...', commas, and balanced (), [] and {} where a ':' may
// appear inside braces), must start with an identifier, '(' or '{', and must
// not contain two adjacent identifiers, so a ternary, a call without
// parentheses, a lambda, a literal or an operator expression is never taken
// for a return type.
func (p *Parser) colonStartsReturnType() bool {
	if p.peekEndsHeader() {
		return false
	}
	l := p.l.Clone()
	tok := p.peekToken
	switch tok.Type {
	case lexer.TokenIdent, lexer.TokenNil, lexer.TokenLParen, lexer.TokenLBrace:
	default:
		return false
	}
	depth := 0
	prevIdent := false
	for ; ; tok = l.NextToken() {
		isIdent := tok.Type == lexer.TokenIdent
		switch tok.Type {
		case lexer.TokenIdent:
			if prevIdent {
				return false
			}
		case lexer.TokenNil, lexer.TokenColonColon, lexer.TokenComma, lexer.TokenPipe, lexer.TokenDot, lexer.TokenArrow:
		case lexer.TokenLParen, lexer.TokenLBracket, lexer.TokenLBrace:
			depth++
		case lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
			depth--
			if depth < 0 {
				return false
			}
		case lexer.TokenColon:
			if depth == 0 {
				return true
			}
		default:
			return false
		}
		prevIdent = isIdent
	}
}

func (p *Parser) parseFuncParams() ([]ast.FuncParam, *ast.FuncParam) {
	params := make([]ast.FuncParam, 0)
	var blockParam *ast.FuncParam

	if p.peekTokenIs(lexer.TokenRParen) {
		p.nextToken()
		return params, nil
	}

	p.nextToken()
	hasDefault := false

	for {
		// 1. Block param: &block [: Type] [= Expr]
		if p.curTokenIs(lexer.TokenAmpersand) {
			p.nextToken() // consume '&'
			if !p.curTokenIs(lexer.TokenIdent) {
				p.addError(p.curToken.Line, p.curToken.Col, "expected identifier after '&'")
				break
			}
			bp := &ast.FuncParam{
				Position: p.curPos(),
				Name:     p.curToken.Literal,
			}
			if p.peekTokenIs(lexer.TokenColon) {
				p.nextToken() // advance to ':'
				p.nextToken() // advance to type annot start
				bp.TypeAnnot = p.parseTypeAnnotString()
			}
			if p.peekTokenIs(lexer.TokenAssign) {
				p.nextToken() // advance to '='
				p.nextToken() // advance to expr start
				bp.DefaultValue = p.parseExpr(PREC_LOWEST)
			}
			blockParam = bp

			// &block must be the last parameter!
			if p.peekTokenIs(lexer.TokenComma) {
				p.nextToken() // consume ','
				if !p.peekTokenIs(lexer.TokenRParen) {
					p.addError(p.curToken.Line, p.curToken.Col, "block parameter &%s must be the last parameter", bp.Name)
				}
			}
			break
		}

		// 2. Normal / Variadic param
		paramPos := p.curPos()
		isVariadic := false
		if p.curTokenIs(lexer.TokenStar) {
			isVariadic = true
			p.nextToken() // consume '*'
		}
		if !p.curTokenIs(lexer.TokenIdent) {
			break
		}
		param := ast.FuncParam{
			Position:   paramPos,
			Name:       p.curToken.Literal,
			IsVariadic: isVariadic,
		}
		if p.peekTokenIs(lexer.TokenColon) {
			p.nextToken() // consume ':'
			p.nextToken() // advance to type annot start
			param.TypeAnnot = p.parseTypeAnnotString()
		}
		if p.peekTokenIs(lexer.TokenAssign) {
			if isVariadic {
				p.addError(p.curToken.Line, p.curToken.Col, "variadic parameter *%s cannot have a default value", param.Name)
			}
			p.nextToken() // advance to '='
			p.nextToken() // advance to expr start
			param.DefaultValue = p.parseExpr(PREC_LOWEST)
			hasDefault = true
		} else if !isVariadic {
			if hasDefault {
				p.addError(p.curToken.Line, p.curToken.Col, "required parameter '%s' cannot follow default parameter", param.Name)
			}
		}

		params = append(params, param)

		if p.peekTokenIs(lexer.TokenComma) {
			p.nextToken()
			if p.peekTokenIs(lexer.TokenRParen) {
				break
			}
			p.nextToken()
		} else {
			break
		}
	}

	p.expectPeek(lexer.TokenRParen)
	return params, blockParam
}

func (p *Parser) parseTypeAnnotString() string {
	tok := p.curToken
	prevErrors := len(p.errors)
	annot, _ := p.parseTypeAnnotStringWithLiteral()
	if annot == "" && len(p.errors) == prevErrors {
		p.addError(tok.Line, tok.Col, "expected type annotation, got %s", lexer.FormatToken(tok))
	}
	return annot
}

// parseTypeAnnotStringWithLiteral reads a type annotation like
// parseTypeAnnotString and additionally returns the first string or numeric
// literal token it consumed, or nil if there was none. The literal's quotes
// are not kept in the returned annotation, so callers that must tell a literal
// apart from an identifier (such as case patterns) check the token instead.
func (p *Parser) parseTypeAnnotStringWithLiteral() (string, *lexer.Token) {
	tok := p.curToken
	var literalTok *lexer.Token
	var parts []string
	var closers []lexer.TokenType
	for {
		if len(closers) == 0 && (isTypeAnnotationBoundary(p.curToken) || p.curTokenIs(lexer.TokenSemicolon)) {
			break
		}
		closers = updateDelimiterClosers(closers, p.curToken.Type)
		if literalTok == nil && (p.curTokenIs(lexer.TokenString) || p.curTokenIs(lexer.TokenInt) || p.curTokenIs(lexer.TokenFloat)) {
			t := p.curToken
			literalTok = &t
		}
		parts = append(parts, p.curToken.Literal)
		if len(closers) == 0 {
			if isTypeAnnotationBoundary(p.peekToken) {
				break
			}
			if p.peekTokenIs(lexer.TokenPipe) {
				rest := strings.TrimSpace(p.l.PeekRestOfLine())
				if rest == "" || strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, ",") || strings.HasPrefix(rest, "#") || strings.HasPrefix(rest, ";") {
					break
				}
			}
		} else if p.checkPeekDelimiterMismatch(closers, "type annotation or case pattern") {
			// Leave a mismatched token for the caller. It can close an enclosing
			// construct even when it cannot close this annotation.
			return normalizeTypeAnnot(parts), literalTok
		}
		p.nextToken()
	}
	annot := normalizeTypeAnnot(parts)
	p.validateTypeAnnotation(annot, tok.Line, tok.Col)
	return annot, literalTok
}

func updateDelimiterClosers(closers []lexer.TokenType, tokType lexer.TokenType) []lexer.TokenType {
	switch tokType {
	case lexer.TokenLParen:
		return append(closers, lexer.TokenRParen)
	case lexer.TokenLBracket:
		return append(closers, lexer.TokenRBracket)
	case lexer.TokenLBrace:
		return append(closers, lexer.TokenRBrace)
	case lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
		if len(closers) > 0 {
			return closers[:len(closers)-1]
		}
	}
	return closers
}

func (p *Parser) checkPeekDelimiterMismatch(closers []lexer.TokenType, context string) bool {
	if len(closers) == 0 {
		return false
	}
	expected := closers[len(closers)-1]
	switch p.peekToken.Type {
	case lexer.TokenEOF, lexer.TokenDedent, lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
		if !p.peekTokenIs(expected) {
			p.addError(p.peekToken.Line, p.peekToken.Col, "expected %s to close %s, got %s", expected, context, lexer.FormatToken(p.peekToken))
			return true
		}
	}
	return false
}

func isIsExprTypeToken(t lexer.TokenType) bool {
	switch t {
	case lexer.TokenIdent, lexer.TokenNil, lexer.TokenBool, lexer.TokenPipe,
		lexer.TokenLParen, lexer.TokenLBracket, lexer.TokenLBrace,
		lexer.TokenDot, lexer.TokenColonColon, lexer.TokenArrow, lexer.TokenRegex:
		return true
	default:
		return false
	}
}

func isIsExprContinuationToken(t lexer.TokenType) bool {
	switch t {
	case lexer.TokenPipe, lexer.TokenDot, lexer.TokenColonColon, lexer.TokenArrow:
		return true
	default:
		return false
	}
}

func isTypeAnnotationBoundary(tok lexer.Token) bool {
	switch tok.Type {
	case lexer.TokenComma, lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace,
		lexer.TokenNewline, lexer.TokenDedent, lexer.TokenEOF, lexer.TokenAssign, lexer.TokenColon:
		return true
	case lexer.TokenIdent:
		return tok.Literal == "as"
	default:
		return false
	}
}

// consumeBlockColon consumes the colon that ends a block header, whether it is
// the current token or the next one, and reports whether there was one.
func (p *Parser) consumeBlockColon() bool {
	if p.curTokenIs(lexer.TokenColon) {
		p.nextToken()
		return true
	}
	if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken()
		p.nextToken()
		return true
	}
	return false
}

// parseBlockBodyOrInline parses the body of an if, else, for or match case.
// After the header colon, a newline starts an indented block. Otherwise the
// single statement that starts on the header line is the body, the same body
// that the statement would have if it were written on the next line, indented.
// Anything after that statement belongs to the enclosing block: for example,
// in `if c: a; b` the statement b is not part of the body.
func (p *Parser) parseBlockBodyOrInline() []ast.Stmt {
	if p.consumeBlockColon() && p.curStartsInlineBody() {
		prev := p.inSameLineBody
		p.inSameLineBody = true
		stmt := p.parseStmt()
		p.inSameLineBody = prev
		if stmt != nil {
			return []ast.Stmt{stmt}
		}
		return []ast.Stmt{}
	}
	return p.parseIndentedBlock()
}

// curStartsInlineBody reports whether the token after a header colon begins a
// statement on the same line.
func (p *Parser) curStartsInlineBody() bool {
	switch p.curToken.Type {
	case lexer.TokenNewline, lexer.TokenIndent, lexer.TokenDedent, lexer.TokenSemicolon, lexer.TokenEOF:
		return false
	}
	return true
}

func (p *Parser) parseBlockBody() []ast.Stmt {
	p.consumeBlockColon()
	return p.parseIndentedBlock()
}

func (p *Parser) parseIndentedBlock() []ast.Stmt {
	p.skipNewlines()
	// The statements of a block start their own lines.
	defer func(prev bool) { p.inSameLineBody = prev }(p.inSameLineBody)
	p.inSameLineBody = false

	if !p.curTokenIs(lexer.TokenIndent) {
		return []ast.Stmt{}
	}
	p.nextToken() // consume TokenIndent

	prevDelimDepth := p.delimiterDepth
	p.delimiterDepth = 0
	defer func() { p.delimiterDepth = prevDelimDepth }()

	body := make([]ast.Stmt, 0)
	p.skipNewlines()

	for !p.curTokenIs(lexer.TokenDedent) && !p.curTokenIs(lexer.TokenEOF) {
		prevTok := p.curToken
		stmt := p.parseStmt()
		if stmt != nil {
			body = append(body, stmt)
		}
		p.skipNewlines()
		if p.curToken == prevTok {
			p.nextToken()
		}
	}

	if p.curTokenIs(lexer.TokenDedent) {
		p.nextToken()
	}
	return body
}

func (p *Parser) parseIfStmt() *ast.IfStmt {
	pos := p.curPos()
	takesLaterElse := !p.inSameLineBody
	p.nextToken() // consume 'if'
	cond := p.parseExpr(PREC_LOWEST)

	thenBody := p.parseBlockBodyOrInline()
	var elseBody []ast.Stmt

	if takesLaterElse {
		p.skipNewlines()
	}
	if takesLaterElse && p.curTokenIs(lexer.TokenElse) {
		p.nextToken() // consume 'else'
		elseBody = p.parseBlockBodyOrInline()
	}

	return &ast.IfStmt{
		Position: pos,
		Cond:     cond,
		ThenBody: thenBody,
		ElseBody: elseBody,
	}
}

func (p *Parser) parseForStmt() *ast.ForStmt {
	pos := p.curPos()
	p.nextToken() // consume 'for'
	var cond ast.Expr
	if !p.curTokenIs(lexer.TokenColon) && !p.peekTokenIs(lexer.TokenColon) {
		cond = p.parseExpr(PREC_LOWEST)
	}

	p.inClosureDepth++
	body := p.parseBlockBodyOrInline()
	p.inClosureDepth--

	return &ast.ForStmt{
		Position: pos,
		Cond:     cond,
		Body:     body,
	}
}

func (p *Parser) parseContinueStmt() *ast.ContinueStmt {
	pos := p.curPos()
	p.consumeStmtEnd(false)
	return &ast.ContinueStmt{Position: pos}
}

func (p *Parser) parseMatchExpr() *ast.MatchExpr {
	pos := p.curPos()
	p.nextToken() // consume 'match'
	target := p.parseExpr(PREC_LOWEST)

	if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken() // consume ':'
	}

	p.skipNewlines()
	for p.curTokenIs(lexer.TokenNewline) {
		p.nextToken()
	}
	if p.peekTokenIs(lexer.TokenNewline) {
		p.nextToken()
	}
	if !p.expectPeek(lexer.TokenIndent) {
		return nil
	}
	p.nextToken() // consume TokenIndent

	var cases []ast.MatchCase
	p.skipNewlines()

	for !p.curTokenIs(lexer.TokenDedent) && !p.curTokenIs(lexer.TokenEOF) {
		if p.curTokenIs(lexer.TokenCase) {
			cPos := p.curPos()
			p.nextToken() // consume 'case'

			// A clause that ends right after 'case' has no pattern. Report it
			// and drop the whole clause; otherwise its empty pattern would
			// match every value and shadow the clauses that follow.
			switch p.curToken.Type {
			case lexer.TokenNewline, lexer.TokenSemicolon, lexer.TokenDedent, lexer.TokenEOF:
				p.addError(p.curToken.Line, p.curToken.Col, "expected pattern after 'case', got %s", lexer.FormatToken(p.curToken))
				p.skipBadMatchLine()
				// A '-;' marker leaves a second newline behind.
				p.skipNewlines()
				continue
			}

			caseErrors := len(p.errors)
			var pattern string
			var tuplePat *ast.TuplePattern

			var regexPat *ast.RegexLit
			var asName string
			if p.curTokenIs(lexer.TokenRegex) && !p.peekTokenIs(lexer.TokenPipe) {
				pattern = p.curToken.Literal
				if rlit, ok := p.parsePrefix().(*ast.RegexLit); ok {
					regexPat = rlit
				}
			} else if p.curTokenIs(lexer.TokenLParen) && p.isTupleDestructuringPattern() {
				tuplePat, pattern = p.parseTuplePattern()
			} else {
				var literalTok *lexer.Token
				pattern, literalTok = p.parseTypeAnnotStringWithLiteral()
				if literalTok != nil {
					p.addLiteralPatternError(*literalTok)
				}
				patCheck := strings.TrimSpace(pattern)
				for ast.HasEnclosingDelims(patCheck, '(', ')') {
					inner := strings.TrimSpace(patCheck[1 : len(patCheck)-1])
					if ast.HasTopLevelComma(inner) {
						break
					}
					patCheck = inner
				}
				if strings.HasPrefix(patCheck, `/`) {
					innerRunes := []rune(patCheck)
					if ast.SkipRegexInTypeAnnot(innerRunes, 0) == len(innerRunes) {
						lastSlash := strings.LastIndex(patCheck, `/`)
						if lastSlash > 0 {
							rawPat := patCheck[1:lastSlash]
							flags := patCheck[lastSlash+1:]
							pattern = patCheck
							regexPat = &ast.RegexLit{
								Position: cPos,
								Pattern:  ast.UnescapeRegexPattern(rawPat),
								Flags:    flags,
							}
						}
					}
				}
			}

			// Pattern readers ordinarily leave the final pattern token in curToken.
			boundary := p.peekToken
			if pattern == "" {
				boundary = p.curToken
			}
			if p.curTokenIs(lexer.TokenIdent) && p.curToken.Literal == "as" {
				p.nextToken() // consume 'as'
				if p.curTokenIs(lexer.TokenIdent) {
					asName = p.curToken.Literal
					p.nextToken()
				} else {
					p.addError(p.curToken.Line, p.curToken.Col, "expected identifier after 'as', got %s", lexer.FormatToken(p.curToken))
				}
			} else if p.peekTokenIs(lexer.TokenIdent) && p.peekToken.Literal == "as" {
				p.nextToken() // advance to 'as'
				p.nextToken() // advance to identifier
				if p.curTokenIs(lexer.TokenIdent) {
					asName = p.curToken.Literal
					p.nextToken()
				} else {
					p.addError(p.curToken.Line, p.curToken.Col, "expected identifier after 'as', got %s", lexer.FormatToken(p.curToken))
				}
			}

			// With an 'as' binding, the parser has advanced past the name.
			if asName != "" {
				boundary = p.curToken
			}
			if len(p.errors) == caseErrors {
				switch boundary.Type {
				case lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
					p.addError(boundary.Line, boundary.Col, "unmatched %s in case pattern", lexer.FormatToken(boundary))
				}
			}

			if p.curTokenIs(lexer.TokenColon) {
				// curToken is ':'
			} else if p.peekTokenIs(lexer.TokenColon) {
				p.nextToken() // advance to ':'
			}

			// Parse case body statements
			body := p.parseBlockBodyOrInline()
			cases = append(cases, ast.MatchCase{
				Position:     cPos,
				Pattern:      pattern,
				RegexPattern: regexPat,
				AsName:       asName,
				TuplePattern: tuplePat,
				Body:         body,
			})
			p.skipNewlines()
		} else {
			// Only 'case' clauses may appear here. Report anything else, such
			// as a second statement after a same-line case body, and skip
			// the rest of its line so that the next clause is parsed normally.
			p.addError(p.curToken.Line, p.curToken.Col, "unexpected token %s in match body (expected 'case')", lexer.FormatToken(p.curToken))
			p.skipBadMatchLine()
		}
	}

	if p.curTokenIs(lexer.TokenDedent) {
		p.nextToken()
	}

	return &ast.MatchExpr{
		Position: pos,
		Target:   target,
		Cases:    cases,
	}
}

// skipBadMatchLine skips the rest of a line that is not a case clause, together
// with any more deeply indented lines that follow it. It stops at the start of
// the next line, at a 'case' that follows a ';' at the same depth, or before the
// Dedent or EOF that ends the match body.
func (p *Parser) skipBadMatchLine() {
	depth := 0
	for !p.curTokenIs(lexer.TokenEOF) {
		switch p.curToken.Type {
		case lexer.TokenIndent:
			depth++
		case lexer.TokenDedent:
			if depth == 0 {
				return
			}
			depth--
			if depth == 0 {
				p.nextToken()
				return
			}
		case lexer.TokenNewline:
			if depth == 0 && !p.peekTokenIs(lexer.TokenIndent) {
				p.nextToken()
				return
			}
		case lexer.TokenSemicolon:
			// A separator at this depth may be followed by the next clause
			// when the match is written on one line.
			if depth == 0 && p.peekTokenIs(lexer.TokenCase) {
				p.nextToken()
				return
			}
		}
		p.nextToken()
	}
}

// addLiteralPatternError reports a string or numeric literal used as a case
// pattern. Patterns are types, tuples, the singletons nil/true/false, regexes
// and _; without this check a literal such as "Int" or 42 would lose its quotes
// and be read as a type name.
func (p *Parser) addLiteralPatternError(tok lexer.Token) {
	if tok.Type == lexer.TokenString {
		p.addError(tok.Line, tok.Col, "string literal patterns are not supported in case; use a regex pattern such as %s", regexHintForString(tok.Literal))
		return
	}
	p.addError(tok.Line, tok.Col, "numeric literal patterns are not supported in case; compare with == instead")
}

// regexHintForString builds a regex literal that matches exactly s, for use in
// error messages.
func regexHintForString(s string) string {
	var sb strings.Builder
	sb.WriteString("/^")
	for _, r := range regexp.QuoteMeta(s) {
		switch {
		case r == '/':
			sb.WriteString(`\/`)
		case r == '\n':
			sb.WriteString(`\n`)
		case r == '\t':
			sb.WriteString(`\t`)
		case r == '\r':
			sb.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&sb, `\x{%x}`, r)
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteString("$/")
	return sb.String()
}

func (p *Parser) isTupleDestructuringPattern() bool {
	if !p.curTokenIs(lexer.TokenLParen) {
		return false
	}
	fullRest := p.peekToken.Literal + p.l.PeekRestOfLine()
	runes := []rune(fullRest)

	depth := 1
	closingIdx := -1
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '/' {
			nextIdx := ast.SkipRegexInTypeAnnot(runes, i)
			if nextIdx > i {
				i = nextIdx - 1
				continue
			}
		}
		if r == '(' {
			depth++
		} else if r == ')' {
			depth--
			if depth == 0 {
				closingIdx = i
				break
			}
		}
	}
	if closingIdx == -1 {
		return false
	}

	inside := strings.TrimSpace(string(runes[:closingIdx]))
	after := strings.TrimSpace(string(runes[closingIdx+1:]))

	if strings.HasPrefix(after, `|`) || strings.HasPrefix(after, `->`) {
		return false
	}

	if !strings.HasPrefix(after, `:`) {
		if strings.HasPrefix(after, `as`) {
			restAfter := after[2:]
			if len(restAfter) == 0 || restAfter[0] == ' ' || restAfter[0] == '\t' || restAfter[0] == ':' {
				// valid as
			} else {
				return false
			}
		} else {
			return false
		}
	}

	if inside == `` {
		return true
	}
	if strings.HasPrefix(inside, `...`) {
		restName := strings.TrimSpace(inside[3:])
		return restName == `` || restName == `_` || isDestructuringIdent(restName)
	}

	if !strings.ContainsRune(inside, ',') {
		return false
	}

	elemRunes := []rune(inside)
	var elems []string
	start := 0
	for i := 0; i < len(elemRunes); i++ {
		if elemRunes[i] == ',' {
			elems = append(elems, strings.TrimSpace(string(elemRunes[start:i])))
			start = i + 1
		}
	}
	elems = append(elems, strings.TrimSpace(string(elemRunes[start:])))

	for idx, el := range elems {
		if el == `` {
			if idx == len(elems)-1 && len(elems) >= 2 {
				continue
			}
			return false
		}
		if el == `...` || strings.HasPrefix(el, `...`) {
			isLast := (idx == len(elems)-1) || (idx == len(elems)-2 && elems[len(elems)-1] == ``)
			if !isLast {
				return false
			}
			if el == `...` {
				continue
			}
			restName := strings.TrimSpace(el[3:])
			if restName == `` || restName == `_` || isDestructuringIdent(restName) {
				continue
			}
			return false
		}
		if el == `_` {
			continue
		}
		if !isDestructuringIdent(el) {
			return false
		}
	}
	return true
}

func isDestructuringIdent(s string) bool {
	if s == `` {
		return false
	}
	switch s {
	case `true`, `false`, `nil`, `and`, `or`, `not`, `is`, `in`, `as`, `def`, `return`,
		`match`, `case`, `for`, `while`, `if`, `else`, `break`, `continue`, `let`, `var`,
		`type`, `struct`, `interface`, `module`, `import`, `export`:
		return false
	}
	runes := []rune(s)
	if runes[0] != '_' && !unicode.IsLower(runes[0]) {
		return false
	}
	for _, r := range runes[1:] {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func (p *Parser) parseTuplePattern() (*ast.TuplePattern, string) {
	pos := p.curPos()
	p.nextToken() // consume '('
	var rawParts []string
	rawParts = append(rawParts, "(")
	var elems []string
	var restName string

	for !p.curTokenIs(lexer.TokenRParen) && !p.curTokenIs(lexer.TokenEOF) {
		if p.curTokenIs(lexer.TokenDot) {
			// check for ...
			for p.curTokenIs(lexer.TokenDot) {
				p.nextToken()
			}
			rawParts = append(rawParts, "...")
			if p.curTokenIs(lexer.TokenIdent) {
				restName = p.curToken.Literal
				rawParts = append(rawParts, restName)
				p.nextToken()
			} else {
				restName = "_"
			}
			if p.curTokenIs(lexer.TokenComma) {
				p.nextToken()
			}
			break
		}

		if p.curTokenIs(lexer.TokenIdent) {
			name := p.curToken.Literal
			elems = append(elems, name)
			rawParts = append(rawParts, name)
			p.nextToken()
		} else {
			p.nextToken()
		}

		if p.curTokenIs(lexer.TokenComma) {
			rawParts = append(rawParts, ",")
			p.nextToken()
		} else {
			break
		}
	}

	if p.curTokenIs(lexer.TokenRParen) {
		rawParts = append(rawParts, ")")
		p.nextToken() // consume ')'
	}

	return &ast.TuplePattern{
		Position: pos,
		Elements: elems,
		RestName: restName,
	}, strings.Join(rawParts, "")
}

func (p *Parser) isMemberAssignOnCurrentLine() bool {
	rest := strings.TrimSpace(p.l.PeekRestOfLine())
	if len(rest) == 0 {
		return false
	}
	runes := []rune(rest)
	if !unicode.IsLetter(runes[0]) && runes[0] != '_' {
		return false
	}
	i := 1
	for i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
		i++
	}
	afterIdent := strings.TrimSpace(string(runes[i:]))
	return strings.HasPrefix(afterIdent, "=") && !strings.HasPrefix(afterIdent, "==") && !strings.HasPrefix(afterIdent, "=>") && !strings.HasPrefix(afterIdent, "=~")
}

func (p *Parser) isAtMemberAssignOnCurrentLine() bool {
	if p.peekToken.Line != p.curToken.Line || p.peekToken.Col != p.curToken.Col+1 {
		return false
	}
	if !p.peekTokenIs(lexer.TokenIdent) {
		return false
	}
	rest := strings.TrimSpace(p.l.PeekRestOfLine())
	return strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==") && !strings.HasPrefix(rest, "=>") && !strings.HasPrefix(rest, "=~")
}

func (p *Parser) parseAtMemberAssignStmt() *ast.MemberAssignStmt {
	pos := p.curPos()
	if !p.peekTokenIs(lexer.TokenIdent) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected identifier immediately after '@', got %s", lexer.FormatToken(p.peekToken))
		return nil
	}
	if p.peekToken.Line != p.curToken.Line || p.peekToken.Col != p.curToken.Col+1 {
		p.addError(p.curToken.Line, p.curToken.Col, "whitespace not allowed between '@' and identifier")
		return nil
	}
	p.nextToken() // advance to member ident
	member := p.curToken.Literal
	if !p.expectPeek(lexer.TokenAssign) {
		return nil
	}
	p.nextToken() // consume '='
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.MemberAssignStmt{
		Position: pos,
		Target:   &ast.Identifier{Position: pos, Name: "self"},
		Member:   member,
		Value:    val,
	}
}

func (p *Parser) parseMemberAssignStmt() *ast.MemberAssignStmt {
	pos := p.curPos()
	target := &ast.Identifier{Position: pos, Name: p.curToken.Literal}
	p.nextToken() // advance to '.'
	p.nextToken() // consume '.', advance to member ident
	if !p.curTokenIs(lexer.TokenIdent) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected member identifier after '.', got %s", lexer.FormatToken(p.curToken))
		return nil
	}
	member := p.curToken.Literal
	if !p.expectPeek(lexer.TokenAssign) {
		return nil
	}
	p.nextToken() // consume '='
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.MemberAssignStmt{
		Position: pos,
		Target:   target,
		Member:   member,
		Value:    val,
	}
}

func (p *Parser) hasAssignOnCurrentLine() bool {
	rest := p.l.PeekRestOfLine()
	return strings.Contains(rest, "=")
}

func (p *Parser) isUnpackParenDeclStart() bool {
	rest := p.l.PeekRestOfLine()
	depth := 1
	runes := []rune(rest)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '(' {
			depth++
		} else if runes[i] == ')' {
			depth--
			if depth == 0 {
				j := i + 1
				for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t') {
					j++
				}
				if j < len(runes) && runes[j] == '=' {
					if j+1 < len(runes) && (runes[j+1] == '=' || runes[j+1] == '>' || runes[j+1] == '~') {
						return false
					}
					return true
				}
				return false
			}
		}
	}
	return false
}

func (p *Parser) parseUnpackDeclWithParen() *ast.UnpackDecl {
	pos := p.curPos()
	tuplePat, _ := p.parseTuplePattern()
	if p.peekTokenIs(lexer.TokenAssign) {
		p.nextToken()
	}
	if p.curTokenIs(lexer.TokenAssign) {
		p.nextToken() // consume '='
	}
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.UnpackDecl{
		Position: pos,
		Pattern:  tuplePat,
		Value:    val,
	}
}

func (p *Parser) parseUnpackDeclWithoutParen() *ast.UnpackDecl {
	pos := p.curPos()
	var elems []string
	var restName string
	for {
		if p.curTokenIs(lexer.TokenDot) {
			for p.curTokenIs(lexer.TokenDot) {
				p.nextToken()
			}
			if p.curTokenIs(lexer.TokenIdent) {
				restName = p.curToken.Literal
				p.nextToken()
			} else {
				restName = "_"
			}
			if p.curTokenIs(lexer.TokenComma) {
				p.nextToken()
			}
			break
		}
		if p.curTokenIs(lexer.TokenIdent) {
			elems = append(elems, p.curToken.Literal)
			p.nextToken()
		} else {
			break
		}
		if p.curTokenIs(lexer.TokenComma) {
			p.nextToken()
		} else {
			break
		}
	}
	if p.curTokenIs(lexer.TokenAssign) {
		p.nextToken() // consume '='
	}
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.UnpackDecl{
		Position: pos,
		Pattern: &ast.TuplePattern{
			Position: pos,
			Elements: elems,
			RestName: restName,
		},
		Value: val,
	}
}

func (p *Parser) finishExprStmt(prevErrors int, expr ast.Expr) {
	if p.exprEndsWithBlock(expr) {
		p.skipNewlines()
		return
	}
	p.consumeStmtEnd(len(p.errors) > prevErrors)
}

func (p *Parser) consumeStmtEnd(suppressError bool) {
	if p.curTokenIs(lexer.TokenNewline) || p.curTokenIs(lexer.TokenSemicolon) {
		p.nextToken()
		return
	}
	if p.curTokenIs(lexer.TokenEOF) || p.curTokenIs(lexer.TokenDedent) {
		// Leave EOF/Dedent for enclosing ParseProgram / parseBlockBody loop.
		return
	}
	if p.peekTokenIs(lexer.TokenNewline) || p.peekTokenIs(lexer.TokenSemicolon) {
		p.nextToken()
		p.nextToken()
		return
	}
	if p.peekTokenIs(lexer.TokenEOF) || p.peekTokenIs(lexer.TokenDedent) {
		p.nextToken()
		return
	}
	if !suppressError {
		p.addError(
			p.peekToken.Line,
			p.peekToken.Col,
			"unexpected token %s at end of statement (expected newline or ';')",
			lexer.FormatToken(p.peekToken),
		)
	}
	for !p.curTokenIs(lexer.TokenNewline) && !p.curTokenIs(lexer.TokenSemicolon) &&
		!p.curTokenIs(lexer.TokenDedent) && !p.curTokenIs(lexer.TokenEOF) {
		p.nextToken()
	}
	if p.curTokenIs(lexer.TokenNewline) || p.curTokenIs(lexer.TokenSemicolon) {
		p.nextToken()
	}
}

func (p *Parser) parseExprAtStart(precedence int) ast.Expr {
	prevStmtStart := p.atStatementStart
	p.atStatementStart = true
	val := p.parseExpr(precedence)
	p.atStatementStart = prevStmtStart
	return val
}

func (p *Parser) parseVarDecl(typeAnnot string) *ast.VarDecl {
	pos := p.curPos()
	name := p.curToken.Literal
	p.nextToken() // consume ident
	p.nextToken() // consume '='
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.VarDecl{
		Position:  pos,
		Name:      name,
		TypeAnnot: typeAnnot,
		Value:     val,
	}
}

func (p *Parser) parseAnnotatedVarDecl() *ast.VarDecl {
	pos := p.curPos()
	name := p.curToken.Literal
	p.nextToken() // consume ident
	p.nextToken() // consume ':'

	typeAnnot := p.parseTypeAnnotString()

	if !p.expectPeek(lexer.TokenAssign) {
		return nil
	}
	p.nextToken() // consume '='
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.VarDecl{
		Position:  pos,
		Name:      name,
		TypeAnnot: typeAnnot,
		Value:     val,
	}
}

func (p *Parser) parseReturnStmt() *ast.ReturnStmt {
	pos := p.curPos()
	p.nextToken() // consume 'return'
	if p.curTokenIs(lexer.TokenNewline) || p.curTokenIs(lexer.TokenSemicolon) || p.curTokenIs(lexer.TokenEOF) || p.curTokenIs(lexer.TokenDedent) {
		if p.curTokenIs(lexer.TokenSemicolon) {
			p.nextToken()
		}
		return &ast.ReturnStmt{Position: pos, Value: nil}
	}
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.ReturnStmt{Position: pos, Value: val}
}

func (p *Parser) parseBreakStmt() *ast.BreakStmt {
	pos := p.curPos()
	p.nextToken() // consume 'break'
	if p.curTokenIs(lexer.TokenNewline) || p.curTokenIs(lexer.TokenSemicolon) || p.curTokenIs(lexer.TokenEOF) || p.curTokenIs(lexer.TokenDedent) {
		if p.curTokenIs(lexer.TokenSemicolon) {
			p.nextToken()
		}
		return &ast.BreakStmt{Position: pos, Value: nil}
	}
	prevErrors := len(p.errors)
	val := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, val)
	return &ast.BreakStmt{Position: pos, Value: val}
}

func (p *Parser) stmtEndsWithBlock(stmt ast.Stmt) bool {
	switch s := stmt.(type) {
	case *ast.ExprStmt:
		return p.exprEndsWithBlock(s.Value)
	case *ast.ReturnStmt:
		return p.exprEndsWithBlock(s.Value)
	case *ast.BreakStmt:
		return p.exprEndsWithBlock(s.Value)
	default:
		return false
	}
}

func (p *Parser) exprEndsWithBlock(expr ast.Expr) bool {
	if expr == nil || p.wrappedExprs[expr] {
		return false
	}
	switch e := expr.(type) {
	case *ast.MatchExpr:
		return e != nil && !e.WrappedInParens
	case *ast.CallExpr:
		if e == nil || e.WrappedInParens {
			return false
		}
		if e.Block != nil || p.pipeBlockCalls[e] {
			return true
		}
		return e.ParenOmitted && len(e.Args) > 0 && p.exprEndsWithBlock(e.Args[len(e.Args)-1])
	case *ast.SafeCallExpr:
		return e != nil && e.Block != nil
	case *ast.OptionalChainExpr:
		return e != nil && !e.WrappedInParens && p.exprEndsWithBlock(e.Expr)
	case *ast.CoalesceExpr:
		return e != nil && p.exprEndsWithBlock(e.Right)
	case *ast.BinaryExpr:
		return e != nil && p.exprEndsWithBlock(e.Right)
	case *ast.UnaryExpr:
		return e != nil && p.exprEndsWithBlock(e.Expr)
	case *ast.ForceExpr:
		return e != nil && p.exprEndsWithBlock(e.Expr)
	case *ast.TernaryExpr:
		return e != nil && p.exprEndsWithBlock(e.Else)
	case *ast.LambdaExpr:
		return e != nil && !e.WrappedInParens && (e.Expr == nil || p.exprEndsWithBlock(e.Expr))
	case *ast.ElseExpr:
		if e == nil || e.WrappedInParens {
			return false
		}
		if e.IsBlock {
			return true
		}
		return len(e.Body) > 0 && p.stmtEndsWithBlock(e.Body[len(e.Body)-1])
	case *ast.NamedArgExpr:
		return e != nil && p.exprEndsWithBlock(e.Value)
	default:
		return false
	}
}

func (p *Parser) parseExprStmt() *ast.ExprStmt {
	pos := p.curPos()
	prevErrors := len(p.errors)
	expr := p.parseExprAtStart(PREC_LOWEST)
	p.finishExprStmt(prevErrors, expr)
	return &ast.ExprStmt{Position: pos, Value: expr}
}

func (p *Parser) parseExpr(precedence int) ast.Expr {
	isStmtStart := p.atStatementStart
	p.atStatementStart = false // only top-level statement expression starts here

	prefix := p.parsePrefix()
	if prefix == nil {
		return nil
	}

	// Paren-omitted call: only at statement/RHS start, not on parenthesized targets or inside nested expressions
	if isStmtStart && precedence == PREC_LOWEST && !p.inParenOmissionCall && !p.wrappedExprs[prefix] && p.canStartArgument() {
		_, isIdent := prefix.(*ast.Identifier)
		_, isModAccess := prefix.(*ast.ModuleAccessExpr)
		_, isMemAccess := prefix.(*ast.MemberAccessExpr)
		if isIdent || isModAccess || isMemAccess {
			p.inParenOmissionCall = true
			args := p.parseCallArgumentsWithoutParens()
			p.inParenOmissionCall = false

			var block *ast.BlockLiteral
			if p.peekTokenIs(lexer.TokenDo) {
				p.nextToken()
				block = p.parseBlockLiteral()
			}
			prefix = &ast.CallExpr{
				Position:     prefix.Pos(),
				Callee:       prefix,
				Args:         args,
				Block:        block,
				ParenOmitted: true,
			}
		}
	}

	if p.exprEndsWithBlock(prefix) {
		return prefix
	}

	for !p.peekTokenIs(lexer.TokenNewline) && !p.peekTokenIs(lexer.TokenSemicolon) && !p.peekTokenIs(lexer.TokenEOF) && precedence < p.peekPrecedence() {
		p.nextToken()
		prefix = p.parseInfix(prefix)
		if p.exprEndsWithBlock(prefix) {
			return prefix
		}
	}

	if isStmtStart && precedence == PREC_LOWEST && !p.inParenOmissionCall && !p.wrappedExprs[prefix] && p.canStartArgument() {
		if _, isMemAccess := prefix.(*ast.MemberAccessExpr); isMemAccess {
			p.inParenOmissionCall = true
			args := p.parseCallArgumentsWithoutParens()
			p.inParenOmissionCall = false

			var block *ast.BlockLiteral
			if p.peekTokenIs(lexer.TokenDo) {
				p.nextToken()
				block = p.parseBlockLiteral()
			}
			prefix = &ast.CallExpr{
				Position:     prefix.Pos(),
				Callee:       prefix,
				Args:         args,
				Block:        block,
				ParenOmitted: true,
			}
		} else if oc, isChain := prefix.(*ast.OptionalChainExpr); isChain && !oc.WrappedInParens {
			_, isMem := oc.Expr.(*ast.MemberAccessExpr)
			_, isSafeMem := oc.Expr.(*ast.SafeMemberAccessExpr)
			if isMem || isSafeMem {
				p.inParenOmissionCall = true
				args := p.parseCallArgumentsWithoutParens()
				p.inParenOmissionCall = false

				var block *ast.BlockLiteral
				if p.peekTokenIs(lexer.TokenDo) {
					p.nextToken()
					block = p.parseBlockLiteral()
				}
				prefix = &ast.OptionalChainExpr{
					Position: oc.Position,
					Base:     oc.Base,
					Expr: &ast.CallExpr{
						Position:     oc.Expr.Pos(),
						Callee:       oc.Expr,
						Args:         args,
						Block:        block,
						ParenOmitted: true,
					},
				}
			}
		}
	}

	return prefix
}

func (p *Parser) isUnaryMinusOrPlusArg() bool {
	// Must have whitespace after curToken (callee)
	if p.peekToken.Col <= p.curToken.Col+len(p.curToken.Literal) {
		return false
	}
	// Must not have whitespace after peekToken ('-' or '+')
	rest := p.l.PeekRestOfLine()
	if len(rest) == 0 || rest[0] == ' ' || rest[0] == '\t' {
		return false
	}
	r := rune(rest[0])
	// Operand following '-' or '+' must be a valid expression starter
	if unicode.IsDigit(r) || unicode.IsLetter(r) || r == '_' || r == '(' || r == '[' || r == '{' || r == '!' || r == '~' {
		return true
	}
	return false
}

func (p *Parser) canStartArgument() bool {
	// If peek is on the same line and can start an argument expression
	if p.peekToken.Line != p.curToken.Line {
		return false
	}
	hasSpace := p.peekToken.Col > p.curToken.Col+len(p.curToken.Literal)

	t := p.peekToken.Type
	switch t {
	case lexer.TokenLBracket:
		// If there is no whitespace between identifier and '[', it's an indexing expression target[idx], not a call argument
		return hasSpace
	case lexer.TokenLParen:
		// If there is whitespace between identifier and '(', it's a call argument: print (42).Type(), not a standard f(...) call
		return hasSpace
	case lexer.TokenNot, lexer.TokenTilde:
		// Dedicated unary operators: if separated by whitespace, starts call argument
		return hasSpace
	case lexer.TokenMinus, lexer.TokenPlus:
		return p.isUnaryMinusOrPlusArg()
	case lexer.TokenIdent, lexer.TokenInt, lexer.TokenFloat, lexer.TokenString, lexer.TokenBool, lexer.TokenNil, lexer.TokenRegex,
		lexer.TokenLBrace, lexer.TokenMatch, lexer.TokenForce, lexer.TokenAt:
		return true
	default:
		return false
	}
}

func (p *Parser) parseCallArgumentsWithoutParens() []ast.Expr {
	args := make([]ast.Expr, 0)
	p.nextToken() // move to first token of argument
	firstArg := p.parseExpr(PREC_LOWEST)
	args = append(args, firstArg)

	if p.delimiterDepth == 0 {
		for p.peekTokenIs(lexer.TokenComma) {
			p.nextToken() // consume ','
			p.nextToken() // advance to next arg
			args = append(args, p.parseExpr(PREC_LOWEST))
		}
	}

	return args
}

func (p *Parser) parsePrefix() ast.Expr {
	pos := p.curPos()
	switch p.curToken.Type {
	case lexer.TokenAt:
		if !p.peekTokenIs(lexer.TokenIdent) {
			p.addError(p.curToken.Line, p.curToken.Col, "expected identifier immediately after '@', got %s", lexer.FormatToken(p.peekToken))
			return nil
		}
		if p.peekToken.Line != p.curToken.Line || p.peekToken.Col != p.curToken.Col+1 {
			p.addError(p.curToken.Line, p.curToken.Col, "whitespace not allowed between '@' and identifier")
			return nil
		}
		p.nextToken() // advance to member identifier
		memberName := p.curToken.Literal
		return &ast.MemberAccessExpr{
			Position: pos,
			Target:   &ast.Identifier{Position: pos, Name: "self"},
			Member:   memberName,
		}
	case lexer.TokenIdent:
		if p.peekTokenIs(lexer.TokenColonColon) {
			modName := p.curToken.Literal
			p.nextToken() // move to '::'
			p.nextToken() // move to member
			if !p.curTokenIs(lexer.TokenIdent) {
				p.addError(p.curToken.Line, p.curToken.Col, "expected member identifier after '::', got %s", lexer.FormatToken(p.curToken))
				return nil
			}
			memberName := p.curToken.Literal
			return &ast.ModuleAccessExpr{
				Position: pos,
				Module:   modName,
				Member:   memberName,
			}
		}
		if p.curToken.Literal == "scriptLine" {
			return &ast.IntLit{Position: pos, Value: int64(p.curToken.Line)}
		}
		return &ast.Identifier{Position: pos, Name: p.curToken.Literal}
	case lexer.TokenInt:
		lit := strings.ReplaceAll(p.curToken.Literal, "_", "")
		base := 10
		digits := lit
		if len(lit) >= 2 && lit[0] == '0' {
			switch lit[1] {
			case 'b', 'B':
				base = 2
				digits = lit[2:]
			case 'o', 'O':
				base = 8
				digits = lit[2:]
			case 'd', 'D':
				base = 10
				digits = lit[2:]
			case 'x', 'X':
				base = 16
				digits = lit[2:]
			}
		}
		if v, err := strconv.ParseInt(digits, base, 64); err == nil {
			return &ast.IntLit{Position: pos, Value: v}
		}
		if bi, ok := new(big.Int).SetString(digits, base); ok {
			if bi.IsInt64() {
				return &ast.IntLit{Position: pos, Value: bi.Int64()}
			}
			return &ast.IntLit{Position: pos, BigValue: bi}
		}
		p.addError(pos.Line, pos.Col, "invalid integer literal '%s'", p.curToken.Literal)
		return &ast.IntLit{Position: pos, Value: 0}
	case lexer.TokenFloat:
		lit := strings.ReplaceAll(p.curToken.Literal, "_", "")
		v, _ := strconv.ParseFloat(lit, 64)
		return &ast.FloatLit{Position: pos, Value: v}
	case lexer.TokenString:
		return &ast.StringLit{Position: pos, Value: p.curToken.Literal}
	case lexer.TokenBool:
		return &ast.BoolLit{Position: pos, Value: p.curToken.Literal == "true"}
	case lexer.TokenNil:
		return &ast.NilLit{Position: pos}
	case lexer.TokenRegex:
		lit := p.curToken.Literal
		// literal is /pattern/flags
		lastSlash := strings.LastIndex(lit, "/")
		if lastSlash <= 0 {
			p.addError(pos.Line, pos.Col, "unterminated regex literal")
			return nil
		}
		rawPat := lit[1:lastSlash]
		flags := lit[lastSlash+1:]
		pattern := ast.UnescapeRegexPattern(rawPat)
		return &ast.RegexLit{Position: pos, Pattern: pattern, Flags: flags}
	case lexer.TokenPlus, lexer.TokenMinus, lexer.TokenNot, lexer.TokenTilde:
		op := p.curToken.Literal
		p.nextToken()
		right := p.parseExpr(PREC_UNARY)
		return &ast.UnaryExpr{Position: pos, Op: op, Expr: right}
	case lexer.TokenForce:
		p.nextToken()
		right := p.parseExpr(PREC_UNARY)
		return &ast.ForceExpr{Position: pos, Expr: right}
	case lexer.TokenLParen:
		return p.parseGroupOrTuple()
	case lexer.TokenLBracket:
		// Could be list or index, but in Les: arrays are tuple or dict. Allow bracketed tuples/lists if needed
		return p.parseTuple(lexer.TokenRBracket)
	case lexer.TokenLBrace:
		return p.parseDict()
	case lexer.TokenMatch:
		// parseMatchExpr returns a nil *ast.MatchExpr after a syntax error.
		// Return an untyped nil so callers never see a non-nil interface that
		// wraps a nil pointer.
		if m := p.parseMatchExpr(); m != nil {
			return m
		}
		return nil
	case lexer.TokenPipe, lexer.TokenOr:
		return p.parseLambdaExpr()
	default:
		p.addError(p.curToken.Line, p.curToken.Col, "unexpected token %s", lexer.FormatToken(p.curToken))
		return nil
	}
}

func (p *Parser) parseLambdaExpr() *ast.LambdaExpr {
	pos := p.curPos()
	p.inClosureDepth++
	defer func() { p.inClosureDepth-- }()

	var params []ast.FuncParam

	if p.curTokenIs(lexer.TokenOr) {
		// 0-argument lambda: ||:
		p.nextToken() // consume '||'
	} else if p.curTokenIs(lexer.TokenPipe) {
		p.nextToken() // consume opening '|'
		if p.curTokenIs(lexer.TokenPipe) {
			// 0-argument lambda: | |:
			p.nextToken() // consume closing '|'
		} else {
			// parse parameter list
			for !p.curTokenIs(lexer.TokenPipe) && !p.curTokenIs(lexer.TokenEOF) {
				paramPos := p.curPos()
				isVariadic := false
				if p.curTokenIs(lexer.TokenStar) {
					isVariadic = true
					p.nextToken() // consume '*'
				}
				if !p.curTokenIs(lexer.TokenIdent) {
					break
				}
				paramName := p.curToken.Literal
				typeAnnot := ""
				if p.peekTokenIs(lexer.TokenColon) {
					p.nextToken() // consume ':'
					p.nextToken() // advance to type annot start
					typeAnnot = strings.TrimSpace(p.parseTypeAnnotString())
				}
				params = append(params, ast.FuncParam{
					Position:   paramPos,
					Name:       paramName,
					TypeAnnot:  typeAnnot,
					IsVariadic: isVariadic,
				})

				if p.peekTokenIs(lexer.TokenComma) {
					p.nextToken() // consume ','
					if p.peekTokenIs(lexer.TokenPipe) {
						break
					}
					p.nextToken() // advance to next param
				} else {
					break
				}
			}
			if p.curTokenIs(lexer.TokenPipe) {
				p.nextToken() // consume closing '|'
			} else if p.peekTokenIs(lexer.TokenPipe) {
				p.nextToken() // advance to closing '|'
				p.nextToken() // consume closing '|'
			}
		}
	}

	// Expect ':'
	if p.curTokenIs(lexer.TokenColon) {
		// curToken is ':'
	} else if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken() // advance to ':'
	}

	// Check if multi-line block (newline after colon) or single-line inline expression
	if p.peekTokenIs(lexer.TokenNewline) {
		body := p.parseBlockBody()
		return &ast.LambdaExpr{
			Position: pos,
			Params:   params,
			Body:     body,
		}
	}

	// Single-line inline expression
	if p.curTokenIs(lexer.TokenColon) {
		p.nextToken() // consume ':'
	}
	expr := p.parseExpr(PREC_LOWEST)
	return &ast.LambdaExpr{
		Position: pos,
		Params:   params,
		Body:     []ast.Stmt{&ast.ExprStmt{Position: pos, Value: expr}},
		Expr:     expr,
	}
}

func (p *Parser) parseTupleItem(closing lexer.TokenType) (ast.Expr, bool) {
	if p.curTokenIs(lexer.TokenDot) {
		pos := p.curPos()
		dotCount := 0
		for p.curTokenIs(lexer.TokenDot) {
			dotCount++
			p.nextToken()
		}
		if dotCount == 3 {
			if p.curTokenIs(closing) {
				return nil, true
			}
			if p.curTokenIs(lexer.TokenComma) {
				p.nextToken() // consume trailing ','
				if p.curTokenIs(closing) {
					return nil, true
				}
				p.addError(pos.Line, pos.Col, "unexpected element after '...' in tuple literal")
				for !p.curTokenIs(closing) && !p.curTokenIs(lexer.TokenEOF) {
					p.nextToken()
				}
				return nil, true
			}
		}
		if dotCount != 3 {
			p.addError(pos.Line, pos.Col, "expected '...' for tuple spread")
		}
		inner := p.parseExpr(PREC_LOWEST)
		return &ast.SpreadExpr{Position: pos, Expr: inner}, false
	}
	return p.parseExpr(PREC_LOWEST), false
}

func (p *Parser) parseTupleElement() ast.Expr {
	expr, _ := p.parseTupleItem(lexer.TokenRParen)
	return expr
}

func (p *Parser) hasNextComma(lastExpr ast.Expr) bool {
	if p.exprEndsWithBlock(lastExpr) {
		p.skipNewlines()
		return p.curTokenIs(lexer.TokenComma)
	}
	if p.peekTokenIs(lexer.TokenComma) {
		p.nextToken()
		return true
	}
	return false
}

func (p *Parser) expectDelimitedClose(lastExpr ast.Expr, closing lexer.TokenType, expectedLit string) bool {
	if p.exprEndsWithBlock(lastExpr) {
		p.skipNewlines()
		if p.curTokenIs(closing) {
			return true
		}
		p.addError(p.curToken.Line, p.curToken.Col, "expected '%s', got %s", expectedLit, lexer.FormatToken(p.curToken))
		return false
	}
	return p.expectPeek(closing)
}

func (p *Parser) markWrappedInParens(expr ast.Expr) {
	if expr == nil {
		return
	}
	if p.wrappedExprs == nil {
		p.wrappedExprs = make(map[ast.Expr]bool)
	}
	p.wrappedExprs[expr] = true
	switch e := expr.(type) {
	case *ast.LambdaExpr:
		e.WrappedInParens = true
	case *ast.MatchExpr:
		e.WrappedInParens = true
	case *ast.CallExpr:
		e.WrappedInParens = true
	case *ast.ElseExpr:
		e.WrappedInParens = true
	case *ast.OptionalChainExpr:
		e.WrappedInParens = true
	}
}

func (p *Parser) markPipeBlockCall(call *ast.CallExpr) {
	if call == nil {
		return
	}
	if p.pipeBlockCalls == nil {
		p.pipeBlockCalls = make(map[*ast.CallExpr]bool)
	}
	p.pipeBlockCalls[call] = true
}

func (p *Parser) parseGroupOrTuple() ast.Expr {
	p.delimiterDepth++
	defer func() { p.delimiterDepth-- }()
	pos := p.curPos()
	// ( ) -> empty tuple
	if p.peekTokenIs(lexer.TokenRParen) {
		p.nextToken() // consume ')'
		return &ast.TupleLit{Position: pos, Elements: []ast.Expr{}}
	}

	p.nextToken() // advance to first element
	first, isVariadic := p.parseTupleItem(lexer.TokenRParen)
	if isVariadic {
		// standalone ellipsis: (...) -> 0 or more infinite tuple
		return &ast.TupleLit{Position: pos, Elements: []ast.Expr{}, IsVariadic: true}
	}

	isSpread := false
	if _, ok := first.(*ast.SpreadExpr); ok {
		isSpread = true
	}

	elems := []ast.Expr{first}
	lastElem := first

	for p.hasNextComma(lastElem) {
		if p.peekTokenIs(lexer.TokenRParen) {
			p.nextToken() // consume trailing ')'
			return &ast.TupleLit{Position: pos, Elements: elems}
		}
		p.nextToken() // advance to next element or '...'
		nextItem, variadic := p.parseTupleItem(lexer.TokenRParen)
		if variadic {
			// trailing ellipsis: (1, ...) or (1, 2, ...)
			return &ast.TupleLit{Position: pos, Elements: elems, IsVariadic: true}
		}
		elems = append(elems, nextItem)
		lastElem = nextItem
	}

	if isSpread || len(elems) > 1 {
		p.expectDelimitedClose(lastElem, lexer.TokenRParen, ")")
		return &ast.TupleLit{Position: pos, Elements: elems}
	}

	// Single element without comma: (expr) -> grouped expression
	p.expectDelimitedClose(first, lexer.TokenRParen, ")")
	p.markWrappedInParens(first)
	return first
}

func (p *Parser) parseTuple(closing lexer.TokenType) ast.Expr {
	p.delimiterDepth++
	defer func() { p.delimiterDepth-- }()
	pos := p.curPos()
	elems := make([]ast.Expr, 0)
	if p.peekTokenIs(closing) {
		p.nextToken()
		return &ast.TupleLit{Position: pos, Elements: elems}
	}
	p.nextToken()
	first, isVariadic := p.parseTupleItem(closing)
	if isVariadic {
		return &ast.TupleLit{Position: pos, Elements: elems, IsVariadic: true}
	}
	elems = append(elems, first)
	lastElem := first
	for p.hasNextComma(lastElem) {
		if p.peekTokenIs(closing) {
			p.nextToken()
			return &ast.TupleLit{Position: pos, Elements: elems}
		}
		p.nextToken()
		nextItem, variadic := p.parseTupleItem(closing)
		if variadic {
			return &ast.TupleLit{Position: pos, Elements: elems, IsVariadic: true}
		}
		elems = append(elems, nextItem)
		lastElem = nextItem
	}
	closingLit := ")"
	if closing == lexer.TokenRBracket {
		closingLit = "]"
	}
	p.expectDelimitedClose(lastElem, closing, closingLit)
	return &ast.TupleLit{Position: pos, Elements: elems}
}

func (p *Parser) parseDict() ast.Expr {
	p.delimiterDepth++
	defer func() { p.delimiterDepth-- }()
	pos := p.curPos()
	entries := make([]ast.DictEntry, 0)
	if p.peekTokenIs(lexer.TokenRBrace) {
		p.nextToken()
		return &ast.DictLit{Position: pos, Entries: entries}
	}

	p.nextToken()
	var lastVal ast.Expr
	for {
		ePos := p.curPos()
		key := p.parseExpr(PREC_LOWEST)
		if !p.expectPeek(lexer.TokenColon) {
			return nil
		}
		p.nextToken()
		val := p.parseExpr(PREC_LOWEST)
		entries = append(entries, ast.DictEntry{Position: ePos, Key: key, Value: val})
		lastVal = val

		if p.hasNextComma(val) {
			if p.peekTokenIs(lexer.TokenRBrace) {
				p.nextToken()
				return &ast.DictLit{Position: pos, Entries: entries}
			}
			p.nextToken()
		} else {
			break
		}
	}
	p.expectDelimitedClose(lastVal, lexer.TokenRBrace, "}")
	return &ast.DictLit{Position: pos, Entries: entries}
}

func tokenPrecedence(t lexer.TokenType) int {
	switch t {
	case lexer.TokenElse:
		return PREC_ELSE
	case lexer.TokenPipeGreater:
		return PREC_PIPE
	case lexer.TokenQuestion:
		return PREC_TERNARY
	case lexer.TokenOr:
		return PREC_LOGICAL_OR
	case lexer.TokenAnd:
		return PREC_LOGICAL_AND
	case lexer.TokenEq, lexer.TokenNotEq, lexer.TokenRegexMatch:
		return PREC_EQUALITY
	case lexer.TokenIs:
		return PREC_IS
	case lexer.TokenLt, lexer.TokenLte, lexer.TokenGt, lexer.TokenGte:
		return PREC_COMPARISON
	case lexer.TokenQuestionQuestion:
		return PREC_COALESCE
	case lexer.TokenPipe:
		return PREC_BIT_OR
	case lexer.TokenCaret:
		return PREC_BIT_XOR
	case lexer.TokenAmpersand:
		return PREC_BIT_AND
	case lexer.TokenLShift, lexer.TokenRShift:
		return PREC_SHIFT
	case lexer.TokenPlus, lexer.TokenMinus:
		return PREC_SUM
	case lexer.TokenStar, lexer.TokenSlash, lexer.TokenPercent:
		return PREC_PRODUCT
	case lexer.TokenLParen:
		return PREC_CALL
	case lexer.TokenLBracket:
		return PREC_INDEX
	case lexer.TokenDot, lexer.TokenQuestionDot:
		return PREC_DOT
	case lexer.TokenColonColon:
		return PREC_SCOPE
	case lexer.TokenNot:
		return PREC_POSTFIX
	default:
		return PREC_LOWEST
	}
}

func (p *Parser) peekPrecedence() int {
	return tokenPrecedence(p.peekToken.Type)
}

func (p *Parser) curPrecedence() int {
	return tokenPrecedence(p.curToken.Type)
}

func unwrapOptionalChain(left ast.Expr) (ast.Expr, *ast.OptionalChainExpr) {
	if oc, ok := left.(*ast.OptionalChainExpr); ok && !oc.WrappedInParens {
		return oc.Expr, oc
	}
	return left, nil
}

func rewrapOptionalChain(node, base ast.Expr, chain *ast.OptionalChainExpr, pos ast.Position) ast.Expr {
	if node == nil {
		return nil
	}
	if chain != nil {
		return &ast.OptionalChainExpr{
			Position: chain.Position,
			Base:     chain.Base,
			Expr:     node,
		}
	}
	return &ast.OptionalChainExpr{
		Position: pos,
		Base:     base,
		Expr:     node,
	}
}

func (p *Parser) parseInfix(left ast.Expr) ast.Expr {
	pos := p.curPos()
	switch p.curToken.Type {
	case lexer.TokenColonColon:
		ident, ok := left.(*ast.Identifier)
		if !ok {
			p.addError(pos.Line, pos.Col, "expected module identifier before '::'")
			p.nextToken() // consume '::'
			if p.curTokenIs(lexer.TokenIdent) {
				p.nextToken() // consume member identifier if present
			}
			return nil
		}
		p.nextToken() // consume '::'
		if !p.curTokenIs(lexer.TokenIdent) {
			p.addError(p.curToken.Line, p.curToken.Col, "expected member identifier after '::', got %s", lexer.FormatToken(p.curToken))
			return nil
		}
		memberName := p.curToken.Literal
		return &ast.ModuleAccessExpr{
			Position: ident.Position,
			Module:   ident.Name,
			Member:   memberName,
		}
	case lexer.TokenQuestionDot:
		inner, chain := unwrapOptionalChain(left)
		var step ast.Expr
		switch p.peekToken.Type {
		case lexer.TokenLParen:
			p.nextToken() // advance to '('
			args := p.parseCallArguments()
			var block *ast.BlockLiteral
			if p.peekTokenIs(lexer.TokenDo) {
				p.nextToken()
				block = p.parseBlockLiteral()
			}
			step = &ast.SafeCallExpr{
				Position: pos,
				Callee:   inner,
				Args:     args,
				Block:    block,
			}
		case lexer.TokenLBracket:
			p.nextToken() // advance to '['
			p.nextToken() // consume '['
			if p.curTokenIs(lexer.TokenRBracket) {
				p.addError(p.curToken.Line, p.curToken.Col, "bracket expression cannot be empty")
				return nil
			}
			p.delimiterDepth++
			idx := p.parseExpr(PREC_LOWEST)
			p.delimiterDepth--
			if !p.expectDelimitedClose(idx, lexer.TokenRBracket, "]") {
				return nil
			}
			step = &ast.SafeIndexExpr{
				Position: pos,
				Target:   inner,
				Index:    idx,
			}
		default:
			p.nextToken() // consume '?.'
			var member string
			if p.curTokenIs(lexer.TokenIdent) {
				member = p.curToken.Literal
			} else if isOperatorMethodToken(p.curToken.Type) {
				member = p.parseOperatorMethodName()
			} else {
				p.addError(p.curToken.Line, p.curToken.Col, "expected identifier, '(', or '[' after '?.', got %s", lexer.FormatToken(p.curToken))
				return nil
			}
			step = &ast.SafeMemberAccessExpr{
				Position: pos,
				Target:   inner,
				Member:   member,
			}
		}
		return rewrapOptionalChain(step, inner, chain, pos)
	case lexer.TokenDot:
		inner, chain := unwrapOptionalChain(left)
		p.nextToken() // consume '.'
		var member string
		if p.curTokenIs(lexer.TokenIdent) {
			member = p.curToken.Literal
		} else if isOperatorMethodToken(p.curToken.Type) {
			member = p.parseOperatorMethodName()
		} else {
			p.addError(p.curToken.Line, p.curToken.Col, "expected identifier after '.', got %s", lexer.FormatToken(p.curToken))
			return nil
		}
		node := &ast.MemberAccessExpr{
			Position: pos,
			Target:   inner,
			Member:   member,
		}
		if chain != nil {
			return rewrapOptionalChain(node, inner, chain, pos)
		}
		return node
	case lexer.TokenQuestionQuestion:
		prec := p.curPrecedence()
		p.nextToken()
		right := p.parseExpr(prec)
		return &ast.CoalesceExpr{
			Position: pos,
			Left:     left,
			Right:    right,
		}
	case lexer.TokenQuestion:
		// cond ? then : else
		p.nextToken()
		thenExpr := p.parseExpr(PREC_TERNARY)
		p.expectPeek(lexer.TokenColon)
		p.nextToken()
		elseExpr := p.parseExpr(PREC_TERNARY - 1)
		return &ast.TernaryExpr{
			Position: pos,
			Cond:     left,
			Then:     thenExpr,
			Else:     elseExpr,
		}
	case lexer.TokenIs:
		tok := p.curToken
		p.nextToken() // consume 'is'
		var typeParts []string
		var closers []lexer.TokenType
		delimiterError := false
		for {
			if len(closers) == 0 && !isIsExprTypeToken(p.curToken.Type) {
				break
			}
			closers = updateDelimiterClosers(closers, p.curToken.Type)
			typeParts = append(typeParts, p.curToken.Literal)
			if len(closers) == 0 {
				if isIsExprContinuationToken(p.curToken.Type) {
					// Must continue to next component
				} else if isIsExprContinuationToken(p.peekToken.Type) || p.peekTokenIs(lexer.TokenLBracket) {
					// Continue if followed by '|', '.', '::', '->', or '[' (to capture invalid brackets for error reporting)
				} else {
					break
				}
			} else if p.checkPeekDelimiterMismatch(closers, "type expression") {
				delimiterError = true
				break
			}
			p.nextToken()
		}
		if len(typeParts) == 0 && !delimiterError {
			p.addError(tok.Line, tok.Col, "expected type annotation or pattern after 'is'")
		}
		annot := normalizeTypeAnnot(typeParts)
		if !delimiterError {
			p.validateTypeAnnotation(annot, tok.Line, tok.Col)
		}
		return &ast.IsExpr{
			Position:  pos,
			Expr:      left,
			TypeAnnot: annot,
		}
	case lexer.TokenPlus, lexer.TokenMinus, lexer.TokenStar, lexer.TokenSlash, lexer.TokenPercent,
		lexer.TokenEq, lexer.TokenNotEq, lexer.TokenRegexMatch, lexer.TokenLt, lexer.TokenLte, lexer.TokenGt, lexer.TokenGte,
		lexer.TokenAnd, lexer.TokenOr,
		lexer.TokenPipe, lexer.TokenCaret, lexer.TokenAmpersand,
		lexer.TokenLShift, lexer.TokenRShift:
		op := p.curToken.Literal
		prec := p.curPrecedence()
		p.nextToken()
		right := p.parseExpr(prec)
		return &ast.BinaryExpr{
			Position: pos,
			Op:       op,
			Left:     left,
			Right:    right,
		}
	case lexer.TokenLParen:
		// f(a, b)
		inner, chain := unwrapOptionalChain(left)
		args := p.parseCallArguments()
		var block *ast.BlockLiteral
		if p.peekTokenIs(lexer.TokenDo) {
			p.nextToken()
			block = p.parseBlockLiteral()
		}
		node := &ast.CallExpr{
			Position: pos,
			Callee:   inner,
			Args:     args,
			Block:    block,
		}
		if chain != nil {
			return rewrapOptionalChain(node, inner, chain, pos)
		}
		return node
	case lexer.TokenLBracket:
		// target[index] or target[TypeArgs...]
		inner, chain := unwrapOptionalChain(left)
		rest := p.peekToken.Literal + " " + p.l.PeekRestOfLine()
		isArrow := hasArrowBeforeRBracket(rest)
		p.nextToken() // consume '['
		if p.curTokenIs(lexer.TokenRBracket) {
			p.addError(p.curToken.Line, p.curToken.Col, "bracket expression cannot be empty")
			return nil
		}
		if isArrow {
			var typeArgs []string
			for {
				arg := p.parseTypeAnnotString()
				typeArgs = append(typeArgs, arg)
				if p.peekTokenIs(lexer.TokenComma) {
					p.nextToken() // advance to ','
					if p.peekTokenIs(lexer.TokenRBracket) {
						break
					}
					p.nextToken() // advance to start of next type annot
				} else {
					break
				}
			}
			if !p.expectPeek(lexer.TokenRBracket) {
				return nil
			}
			node := &ast.TypeInstExpr{
				Position: pos,
				Target:   inner,
				TypeArgs: typeArgs,
			}
			if chain != nil {
				return rewrapOptionalChain(node, inner, chain, pos)
			}
			return node
		}
		p.delimiterDepth++
		idx := p.parseExpr(PREC_LOWEST)
		p.delimiterDepth--
		if p.peekTokenIs(lexer.TokenComma) {
			firstArg := exprToTypeAnnot(idx)
			if firstArg == "" {
				p.addError(p.peekToken.Line, p.peekToken.Col, "unexpected ',' in index expression")
				return nil
			}
			typeArgs := []string{firstArg}
			for p.peekTokenIs(lexer.TokenComma) {
				p.nextToken() // advance to ','
				if p.peekTokenIs(lexer.TokenRBracket) {
					break
				}
				p.nextToken() // advance to start of next type annot
				arg := p.parseTypeAnnotString()
				typeArgs = append(typeArgs, arg)
			}
			if !p.expectPeek(lexer.TokenRBracket) {
				return nil
			}
			node := &ast.TypeInstExpr{
				Position: pos,
				Target:   inner,
				TypeArgs: typeArgs,
			}
			if chain != nil {
				return rewrapOptionalChain(node, inner, chain, pos)
			}
			return node
		}
		if !p.expectPeek(lexer.TokenRBracket) {
			return nil
		}
		typeArg := exprToTypeAnnot(idx)
		node := &ast.IndexExpr{
			Position: pos,
			Target:   inner,
			Index:    idx,
			TypeArg:  typeArg,
		}
		if chain != nil {
			return rewrapOptionalChain(node, inner, chain, pos)
		}
		return node
	case lexer.TokenPipeGreater:
		// left |> right => right(left)
		prec := p.curPrecedence()
		isOp := isOperatorMethodToken(p.peekToken.Type)
		if p.peekToken.Type == lexer.TokenPipe && !strings.HasPrefix(strings.TrimSpace(p.l.PeekRestOfLine()), "(") {
			isOp = false
		}
		if isOp {
			p.nextToken() // advance to operator token
			opName := p.parseOperatorMethodName()
			if !p.peekTokenIs(lexer.TokenLParen) {
				// Standalone operator on RHS of pipe: left |> - desugars to -(left)
				if opName == "+" || opName == "-" || opName == "~" {
					return &ast.UnaryExpr{
						Position: pos,
						Op:       opName,
						Expr:     left,
					}
				}
				p.addError(p.curToken.Line, p.curToken.Col, "unexpected operator %s on RHS of pipe", opName)
				return nil
			}
			// Operator call on RHS of pipe: left |> op(args...)
			p.nextToken() // advance to '('
			args := p.parseCallArguments()
			if opName == "[]" {
				if len(args) == 1 {
					return &ast.IndexExpr{
						Position: pos,
						Target:   left,
						Index:    args[0],
					}
				}
			}
			if len(args) == 1 {
				return &ast.BinaryExpr{
					Position: pos,
					Op:       opName,
					Left:     left,
					Right:    args[0],
				}
			}
			// General call on operator method if other arity (e.g. 0 args: left |> -() )
			return &ast.CallExpr{
				Position: pos,
				Callee: &ast.MemberAccessExpr{
					Position: pos,
					Target:   left,
					Member:   opName,
				},
				Args: args,
			}
		}
		p.nextToken()
		right := p.parseExpr(prec)
		if call, isCall := right.(*ast.CallExpr); isCall {
			newArgs := make([]ast.Expr, 0, len(call.Args)+1)
			newArgs = append(newArgs, left)
			newArgs = append(newArgs, call.Args...)
			piped := &ast.CallExpr{
				Position: pos,
				Callee:   call.Callee,
				Args:     newArgs,
				Block:    call.Block,
			}
			if p.pipeBlockCalls[call] {
				p.markPipeBlockCall(piped)
			}
			return piped
		}
		if oc, isChain := right.(*ast.OptionalChainExpr); isChain && !oc.WrappedInParens {
			var piped ast.Expr
			switch inner := oc.Expr.(type) {
			case *ast.CallExpr:
				newArgs := make([]ast.Expr, 0, len(inner.Args)+1)
				newArgs = append(newArgs, left)
				newArgs = append(newArgs, inner.Args...)
				pipedCall := &ast.CallExpr{
					Position: pos,
					Callee:   inner.Callee,
					Args:     newArgs,
					Block:    inner.Block,
				}
				if p.pipeBlockCalls[inner] {
					p.markPipeBlockCall(pipedCall)
				}
				piped = pipedCall
			case *ast.SafeCallExpr:
				newArgs := make([]ast.Expr, 0, len(inner.Args)+1)
				newArgs = append(newArgs, left)
				newArgs = append(newArgs, inner.Args...)
				piped = &ast.SafeCallExpr{
					Position: pos,
					Callee:   inner.Callee,
					Args:     newArgs,
					Block:    inner.Block,
				}
			default:
				pipedCall := &ast.CallExpr{
					Position: pos,
					Callee:   oc.Expr,
					Args:     []ast.Expr{left},
				}
				if p.exprEndsWithBlock(oc.Expr) {
					p.markPipeBlockCall(pipedCall)
				}
				piped = pipedCall
			}
			return rewrapOptionalChain(piped, oc.Base, oc, pos)
		}
		piped := &ast.CallExpr{
			Position: pos,
			Callee:   right,
			Args:     []ast.Expr{left},
		}
		if p.exprEndsWithBlock(right) {
			p.markPipeBlockCall(piped)
		}
		return piped
	case lexer.TokenElse:
		return p.parseElseExpr(left)
	case lexer.TokenNot:
		// expr! (postfix force)
		inner, chain := unwrapOptionalChain(left)
		node := &ast.ForceExpr{
			Position: pos,
			Expr:     inner,
		}
		if chain != nil {
			return rewrapOptionalChain(node, inner, chain, pos)
		}
		return node
	default:
		return left
	}
}

func isElseInlineStmtEnd(t lexer.TokenType) bool {
	switch t {
	case lexer.TokenNewline, lexer.TokenSemicolon, lexer.TokenEOF, lexer.TokenDedent,
		lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace, lexer.TokenComma, lexer.TokenColon:
		return true
	default:
		return false
	}
}

func (p *Parser) parseElseExpr(left ast.Expr) ast.Expr {
	pos := p.curPos()
	binder := ""
	hasColon := false

	if p.peekTokenIs(lexer.TokenPipe) || p.peekTokenIs(lexer.TokenOr) {
		if p.peekTokenIs(lexer.TokenOr) {
			p.nextToken() // consume '||'
			p.addError(p.curToken.Line, p.curToken.Col, "else handler binder requires a single identifier, got '||'")
			return nil
		}
		p.nextToken() // consume opening '|'
		if !p.expectPeek(lexer.TokenIdent) {
			return nil
		}
		binder = p.curToken.Literal
		if !p.expectPeek(lexer.TokenPipe) {
			return nil
		}
		if !p.expectPeek(lexer.TokenColon) {
			return nil
		}
		hasColon = true
	} else if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken() // consume ':'
		hasColon = true
	}

	if hasColon && p.peekTokenIs(lexer.TokenNewline) {
		p.nextToken() // advance past ':'
		p.skipNewlines()
		if !p.curTokenIs(lexer.TokenIndent) {
			p.addError(p.curToken.Line, p.curToken.Col, "expected indented block after 'else:'")
			return nil
		}
		p.nextToken() // consume TokenIndent

		prevDelimDepth := p.delimiterDepth
		p.delimiterDepth = 0
		defer func() { p.delimiterDepth = prevDelimDepth }()
		defer func(prev bool) { p.inSameLineBody = prev }(p.inSameLineBody)
		p.inSameLineBody = false

		body := make([]ast.Stmt, 0)
		p.skipNewlines()
		for !p.curTokenIs(lexer.TokenDedent) && !p.curTokenIs(lexer.TokenEOF) {
			prevTok := p.curToken
			stmt := p.parseStmt()
			if stmt != nil {
				body = append(body, stmt)
			}
			p.skipNewlines()
			if p.curToken == prevTok {
				p.nextToken()
			}
		}
		if p.curTokenIs(lexer.TokenDedent) {
			p.nextToken()
		}
		return &ast.ElseExpr{
			Position: pos,
			Left:     left,
			Binder:   binder,
			Body:     body,
			IsBlock:  true,
		}
	}

	p.nextToken() // advance to first token of inline handler
	if p.curTokenIs(lexer.TokenNewline) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected expression or statement after 'else' (use 'else:' for a block)")
		return nil
	}
	if isElseInlineStmtEnd(p.curToken.Type) {
		p.addError(p.curToken.Line, p.curToken.Col, "expected expression or statement after 'else', got %s", lexer.FormatToken(p.curToken))
		return nil
	}

	stmt := p.parseElseInlineStmt()
	if stmt == nil {
		return nil
	}
	return &ast.ElseExpr{
		Position: pos,
		Left:     left,
		Binder:   binder,
		Body:     []ast.Stmt{stmt},
		IsBlock:  false,
	}
}

func (p *Parser) parseElseInlineStmt() ast.Stmt {
	pos := p.curPos()
	switch p.curToken.Type {
	case lexer.TokenReturn:
		if isElseInlineStmtEnd(p.peekToken.Type) {
			return &ast.ReturnStmt{Position: pos, Value: nil}
		}
		p.nextToken()
		val := p.parseExprAtStart(PREC_LOWEST)
		return &ast.ReturnStmt{Position: pos, Value: val}
	case lexer.TokenBreak:
		if p.inClosureDepth <= 0 {
			p.addError(p.curToken.Line, p.curToken.Col, "break outside of closure or loop")
		}
		if isElseInlineStmtEnd(p.peekToken.Type) {
			return &ast.BreakStmt{Position: pos, Value: nil}
		}
		p.nextToken()
		val := p.parseExprAtStart(PREC_LOWEST)
		return &ast.BreakStmt{Position: pos, Value: val}
	case lexer.TokenContinue:
		if p.inClosureDepth <= 0 {
			p.addError(p.curToken.Line, p.curToken.Col, "continue outside of loop")
		}
		return &ast.ContinueStmt{Position: pos}
	default:
		val := p.parseExprAtStart(PREC_ELSE - 1)
		if val == nil {
			return nil
		}
		return &ast.ExprStmt{Position: pos, Value: val}
	}
}

func (p *Parser) parseCallArgumentItem() ast.Expr {
	if p.curTokenIs(lexer.TokenIdent) && p.peekTokenIs(lexer.TokenColon) {
		pos := p.curPos()
		name := p.curToken.Literal
		p.nextToken() // consume ident
		p.nextToken() // consume ':'
		val := p.parseExpr(PREC_LOWEST)
		return &ast.NamedArgExpr{
			Position: pos,
			Name:     name,
			Value:    val,
		}
	}
	return p.parseExpr(PREC_LOWEST)
}

func (p *Parser) parseCallArguments() []ast.Expr {
	p.delimiterDepth++
	defer func() { p.delimiterDepth-- }()
	args := make([]ast.Expr, 0)
	if p.peekTokenIs(lexer.TokenRParen) {
		p.nextToken()
		return args
	}

	p.nextToken()
	lastArg := p.parseCallArgumentItem()
	args = append(args, lastArg)

	for p.hasNextComma(lastArg) {
		if p.peekTokenIs(lexer.TokenRParen) {
			p.nextToken()
			return args
		}
		p.nextToken()
		lastArg = p.parseCallArgumentItem()
		args = append(args, lastArg)
	}

	p.expectDelimitedClose(lastArg, lexer.TokenRParen, ")")
	return args
}

func (p *Parser) parseBlockLiteral() *ast.BlockLiteral {
	pos := p.curPos()
	p.inClosureDepth++
	defer func() { p.inClosureDepth-- }()

	// 'do' already consumed or at 'do'
	params := make([]ast.FuncParam, 0)
	if p.peekTokenIs(lexer.TokenPipe) {
		p.nextToken() // consume '|'
		p.nextToken()
		for !p.curTokenIs(lexer.TokenPipe) && !p.curTokenIs(lexer.TokenEOF) {
			paramPos := p.curPos()
			isVariadic := false
			if p.curTokenIs(lexer.TokenStar) {
				isVariadic = true
				p.nextToken()
			}
			if !p.curTokenIs(lexer.TokenIdent) {
				break
			}
			paramName := p.curToken.Literal
			typeAnnot := ""
			if p.peekTokenIs(lexer.TokenColon) {
				p.nextToken() // consume ':'
				p.nextToken() // advance to type annot start
				typeAnnot = strings.TrimSpace(p.parseTypeAnnotString())
			}
			params = append(params, ast.FuncParam{
				Position:   paramPos,
				Name:       paramName,
				TypeAnnot:  typeAnnot,
				IsVariadic: isVariadic,
			})
			if p.peekTokenIs(lexer.TokenComma) {
				p.nextToken()
				if p.peekTokenIs(lexer.TokenPipe) {
					break
				}
				p.nextToken()
			} else {
				break
			}
		}
		if !p.curTokenIs(lexer.TokenPipe) {
			p.expectPeek(lexer.TokenPipe)
		}
	}

	if p.peekTokenIs(lexer.TokenColon) {
		p.nextToken()
	}

	body := p.parseBlockBody()
	return &ast.BlockLiteral{
		Position: pos,
		Params:   params,
		Body:     body,
	}
}

func (p *Parser) Errors() []string {
	return p.errors
}

func normalizeTypeAnnot(parts []string) string {
	var sb strings.Builder
	for i, part := range parts {
		if i > 0 {
			prev := parts[i-1]
			if !noSpaceAfter(prev) && !noSpaceBefore(part, prev) {
				sb.WriteString(" ")
			}
		}
		sb.WriteString(part)
	}
	return sb.String()
}

func noSpaceBefore(part, prev string) bool {
	switch part {
	case ")", "]", "}", ",", ":", "::", ".":
		return true
	case "[":
		return prev != "|" && prev != "->" && prev != "," && prev != ":"
	default:
		return false
	}
}

func noSpaceAfter(prev string) bool {
	switch prev {
	case "(", "[", "{", "::", ".":
		return true
	default:
		return false
	}
}

func (p *Parser) validateTypeAnnotation(annot string, line, col int) {
	annot = strings.TrimSpace(annot)
	if annot == "" {
		return
	}
	runes := []rune(annot)
	var braceStack []int
	var bracketStack []int
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '/' {
			nextIdx := ast.SkipRegexInTypeAnnot(runes, i)
			if nextIdx > i {
				i = nextIdx - 1
				continue
			}
		}
		if i+5 <= len(runes) && string(runes[i:i+5]) == "Dict[" {
			p.addError(line, col, "invalid type annotation '%s': 'Dict[...]' is not supported (use '{Key: Value}' for dictionaries)", annot)
			return
		}
		if i+6 <= len(runes) && string(runes[i:i+6]) == "Dict [" {
			p.addError(line, col, "invalid type annotation '%s': 'Dict[...]' is not supported (use '{Key: Value}' for dictionaries)", annot)
			return
		}
		if i+6 <= len(runes) && string(runes[i:i+6]) == "Tuple[" {
			p.addError(line, col, "invalid type annotation '%s': 'Tuple[...]' is not supported (use '(T1, T2)' for tuples)", annot)
			return
		}
		if i+7 <= len(runes) && string(runes[i:i+7]) == "Tuple [" {
			p.addError(line, col, "invalid type annotation '%s': 'Tuple[...]' is not supported (use '(T1, T2)' for tuples)", annot)
			return
		}
		if r == '{' {
			braceStack = append(braceStack, i)
		} else if r == '}' {
			if len(braceStack) == 0 {
				p.addError(line, col, "unmatched '}' in type annotation '%s'", annot)
				return
			}
			startIdx := braceStack[len(braceStack)-1]
			braceStack = braceStack[:len(braceStack)-1]
			inner := string(runes[startIdx+1 : i])
			if !isValidDictAnnotationContent(inner) {
				p.addError(line, col, "invalid dictionary type annotation in '%s': expected '{Key: Value}'", annot)
				return
			}
		} else if r == '[' {
			bracketStack = append(bracketStack, i)
		} else if r == ']' {
			if len(bracketStack) == 0 {
				p.addError(line, col, "unmatched ']' in type annotation '%s'", annot)
				return
			}
			startIdx := bracketStack[len(bracketStack)-1]
			bracketStack = bracketStack[:len(bracketStack)-1]
			inner := strings.TrimSpace(string(runes[startIdx+1 : i]))
			if inner == "" {
				p.addError(line, col, "invalid type annotation '%s': empty type arguments '[]'", annot)
				return
			}
		}
	}
	if len(braceStack) > 0 {
		p.addError(line, col, "unclosed '{' in type annotation '%s'", annot)
		return
	}
	if len(bracketStack) > 0 {
		p.addError(line, col, "unclosed '[' in type annotation '%s'", annot)
		return
	}
}

func isValidDictAnnotationContent(inner string) bool {
	inner = strings.TrimSpace(inner)
	if inner == "..." {
		return true
	}
	if inner == "" {
		return false
	}
	colonIdx := -1
	pDepth := 0
	bDepth := 0
	brDepth := 0
	runes := []rune(inner)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '/' {
			nextIdx := ast.SkipRegexInTypeAnnot(runes, i)
			if nextIdx > i {
				i = nextIdx - 1
				continue
			}
		}
		if r == '(' {
			pDepth++
		} else if r == ')' {
			pDepth--
		} else if r == '[' {
			bDepth++
		} else if r == ']' {
			bDepth--
		} else if r == '{' {
			brDepth++
		} else if r == '}' {
			brDepth--
		} else if r == ':' && pDepth == 0 && bDepth == 0 && brDepth == 0 {
			if i+1 < len(runes) && runes[i+1] == ':' {
				i++ // skip '::' scope resolution operator
				continue
			}
			if colonIdx != -1 {
				// More than one top-level colon
				return false
			}
			colonIdx = i
		}
	}
	if colonIdx == -1 {
		return false
	}
	keyStr := strings.TrimSpace(string(runes[:colonIdx]))
	valStr := strings.TrimSpace(string(runes[colonIdx+1:]))
	return keyStr != "" && valStr != ""
}

func isOperatorMethodToken(t lexer.TokenType) bool {
	switch t {
	case lexer.TokenPlus, lexer.TokenMinus, lexer.TokenStar, lexer.TokenSlash, lexer.TokenPercent,
		lexer.TokenEq, lexer.TokenRegexMatch, lexer.TokenLt, lexer.TokenLte, lexer.TokenGt, lexer.TokenGte,
		lexer.TokenTilde, lexer.TokenAmpersand, lexer.TokenPipe, lexer.TokenCaret,
		lexer.TokenLShift, lexer.TokenRShift,
		lexer.TokenLBracket:
		return true
	default:
		return false
	}
}

func (p *Parser) parseOperatorMethodName() string {
	switch p.curToken.Type {
	case lexer.TokenPlus, lexer.TokenMinus, lexer.TokenStar, lexer.TokenSlash, lexer.TokenPercent,
		lexer.TokenEq, lexer.TokenRegexMatch, lexer.TokenLt, lexer.TokenLte, lexer.TokenGt, lexer.TokenGte,
		lexer.TokenTilde, lexer.TokenAmpersand, lexer.TokenPipe, lexer.TokenCaret,
		lexer.TokenLShift, lexer.TokenRShift:
		op := p.curToken.Literal
		return op
	case lexer.TokenLBracket:
		if p.peekTokenIs(lexer.TokenRBracket) {
			p.nextToken() // consume ']'
			return "[]"
		}
		return ""
	default:
		return ""
	}
}

func (p *Parser) parseTypeParams() []ast.TypeParam {
	p.nextToken() // advance to '['
	var tps []ast.TypeParam
	if p.peekTokenIs(lexer.TokenRBracket) {
		p.addError(p.peekToken.Line, p.peekToken.Col, "type parameter list cannot be empty")
		p.nextToken() // advance to ']'
		return nil
	}
	p.nextToken() // advance to first param
	seenDefault := false
	for {
		if !p.curTokenIs(lexer.TokenIdent) {
			p.addError(p.curToken.Line, p.curToken.Col, "expected type parameter name, got %s", p.curToken.Literal)
			break
		}
		tp := ast.TypeParam{
			Position: p.curPos(),
			Name:     p.curToken.Literal,
		}
		if p.peekTokenIs(lexer.TokenColon) {
			p.nextToken() // advance to ':'
			p.nextToken() // advance to constraint start
			tp.Constraint = p.parseTypeAnnotString()
		}
		if p.peekTokenIs(lexer.TokenAssign) {
			p.nextToken() // advance to '='
			p.nextToken() // advance to default type start
			errBefore := len(p.errors)
			tp.Default = p.parseTypeAnnotString()
			if tp.Default == "" && len(p.errors) == errBefore {
				p.addError(p.curToken.Line, p.curToken.Col, "expected default type after '=' for type parameter '%s'", tp.Name)
			}
			seenDefault = true
		} else if seenDefault {
			p.addError(tp.Position.Line, tp.Position.Col, "type parameter '%s' without default cannot follow type parameter with default", tp.Name)
		}
		tps = append(tps, tp)
		if p.peekTokenIs(lexer.TokenComma) {
			p.nextToken() // advance to ','
			if p.peekTokenIs(lexer.TokenRBracket) {
				break
			}
			p.nextToken() // advance to next param name
		} else {
			break
		}
	}
	if !p.expectPeek(lexer.TokenRBracket) {
		return nil
	}
	seen := make(map[string]bool)
	for _, tp := range tps {
		if seen[tp.Name] {
			p.addError(tp.Position.Line, tp.Position.Col, "duplicate type parameter '%s'", tp.Name)
		}
		seen[tp.Name] = true
	}
	return tps
}

func isGenericMethodLookahead(rest string) bool {
	depth := 0
	runes := []rune(rest)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '[' {
			depth++
		} else if r == ']' {
			depth--
			if depth == 0 {
				for j := i + 1; j < len(runes); j++ {
					if runes[j] == ' ' || runes[j] == '\t' {
						continue
					}
					return runes[j] == '('
				}
				return false
			}
		}
	}
	return false
}

func hasArrowBeforeRBracket(rest string) bool {
	depth := 1
	runes := []rune(rest)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '[' {
			depth++
		} else if r == ']' {
			depth--
			if depth <= 0 {
				return false
			}
		} else if depth == 1 {
			if r == '-' && i+1 < len(runes) && runes[i+1] == '>' {
				return true
			}
			if r == '.' && i+2 < len(runes) && runes[i+1] == '.' && runes[i+2] == '.' {
				j := i + 3
				for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t') {
					j++
				}
				if j < len(runes) && runes[j] == '}' {
					return true
				}
			}
		}
	}
	return false
}

func exprToTypeAnnot(expr ast.Expr) string {
	if expr == nil {
		return ""
	}
	switch e := expr.(type) {
	case *ast.Identifier:
		return e.Name
	case *ast.NilLit:
		return "Nil"
	case *ast.ModuleAccessExpr:
		return e.Module + "::" + e.Member
	case *ast.BinaryExpr:
		if e.Op == "|" {
			left := exprToTypeAnnot(e.Left)
			right := exprToTypeAnnot(e.Right)
			if left != "" && right != "" {
				return left + " | " + right
			}
		}
		return ""
	case *ast.IndexExpr:
		target := exprToTypeAnnot(e.Target)
		if target != "" && e.TypeArg != "" {
			return target + "[" + e.TypeArg + "]"
		}
		return ""
	case *ast.TypeInstExpr:
		target := exprToTypeAnnot(e.Target)
		if target != "" && len(e.TypeArgs) > 0 {
			return target + "[" + strings.Join(e.TypeArgs, ", ") + "]"
		}
		return ""
	case *ast.TupleLit:
		var elems []string
		for _, el := range e.Elements {
			t := exprToTypeAnnot(el)
			if t == "" {
				return ""
			}
			elems = append(elems, t)
		}
		if e.IsVariadic {
			if len(elems) == 0 {
				return "(...)"
			}
			return "(" + strings.Join(elems, ", ") + ", ...)"
		}
		return "(" + strings.Join(elems, ", ") + ")"
	case *ast.DictLit:
		if len(e.Entries) == 1 {
			k := exprToTypeAnnot(e.Entries[0].Key)
			v := exprToTypeAnnot(e.Entries[0].Value)
			if k != "" && v != "" {
				return "{" + k + ": " + v + "}"
			}
		}
		return ""
	default:
		return ""
	}
}
