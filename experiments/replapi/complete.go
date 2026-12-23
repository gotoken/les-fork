package replapi

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"les/pkg/ast"
	"les/pkg/lexer"
)

// Verdict is a completeness judgement about REPL input.
type Verdict int

// Verdicts.
const (
	Complete   Verdict = iota // parses as is
	Incomplete                // more input could be needed
	Invalid                   // no further input should fix it
)

func (v Verdict) String() string {
	return [...]string{"complete", "incomplete", "invalid"}[v]
}

// Tokens lexes src with the public lexer, up to and including EOF.
func Tokens(src string) []lexer.Token {
	l := lexer.NewLexer(src)
	var toks []lexer.Token
	// The bound only guards against a lexer that stops making progress.
	for range 4*len(src) + 16 {
		t := l.NextToken()
		toks = append(toks, t)
		if t.Type == lexer.TokenEOF {
			break
		}
	}
	return toks
}

// continues lists token types that cannot end a finished statement.
var continues = map[lexer.TokenType]bool{
	lexer.TokenColon: true, lexer.TokenColonColon: true, lexer.TokenComma: true,
	lexer.TokenAssign: true, lexer.TokenDot: true, lexer.TokenAt: true,
	lexer.TokenQuestion: true, lexer.TokenQuestionDot: true, lexer.TokenQuestionQuestion: true,
	lexer.TokenPipe: true, lexer.TokenPipeGreater: true, lexer.TokenArrow: true,
	lexer.TokenPlus: true, lexer.TokenMinus: true, lexer.TokenStar: true,
	lexer.TokenSlash: true, lexer.TokenPercent: true, lexer.TokenEq: true,
	lexer.TokenNotEq: true, lexer.TokenLt: true, lexer.TokenLte: true,
	lexer.TokenGt: true, lexer.TokenGte: true, lexer.TokenAnd: true,
	lexer.TokenOr: true, lexer.TokenAmpersand: true, lexer.TokenTilde: true,
	lexer.TokenCaret: true, lexer.TokenLShift: true, lexer.TokenRShift: true,
	lexer.TokenRegexMatch: true,
}

// J1 judges from tokens alone: open brackets, a trailing token that needs a
// right-hand side, a line continuation, or an open indented block make the
// input incomplete. Otherwise the parser only separates complete from invalid.
// There is no deadline: J1 does not return while the parser does not.
func J1(src string) Verdict {
	depth, openBlocks := 0, 0
	last := lexer.TokenEOF
	lastLiteral := ""
	for _, t := range Tokens(src) {
		switch t.Type {
		case lexer.TokenLParen, lexer.TokenLBracket, lexer.TokenLBrace:
			depth++
		case lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
			depth--
			if depth < 0 {
				return Invalid
			}
		case lexer.TokenDedent:
			// The lexer closes blocks still open at EOF with an empty literal.
			if t.Literal == "" {
				openBlocks++
			}
		}
		switch t.Type {
		case lexer.TokenEOF, lexer.TokenNewline, lexer.TokenIndent, lexer.TokenDedent:
		default:
			last, lastLiteral = t.Type, t.Literal
		}
	}
	// A backslash at the very end lexes as an error token naming it.
	backslash := last == lexer.TokenError && strings.Contains(lastLiteral, "line continuation") &&
		strings.HasSuffix(strings.TrimRight(src, " \t\r\n"), `\`)
	if depth > 0 || openBlocks > 0 || continues[last] || backslash {
		return Incomplete
	}
	if _, errs := Parse(src, ""); len(errs) > 0 {
		return Invalid
	}
	return Complete
}

// The parser reports positions only inside its message strings.
var errorPos = regexp.MustCompile(`(?s)^(\d+): .* at col (\d+)$`)

// ErrorPosition extracts the position from a diagnostic of a parse with an
// empty filename.
func ErrorPosition(msg string) (ast.Position, bool) {
	m := errorPos.FindStringSubmatch(msg)
	if m == nil {
		return ast.Position{}, false
	}
	line, _ := strconv.Atoi(m[1])
	col, _ := strconv.Atoi(m[2])
	return ast.Position{Line: line, Col: col}, true
}

// J2 treats a parse failure as incomplete when the first diagnostic points at
// the EOF token. There is no deadline: J2 does not return while the parser does
// not.
func J2(src string) Verdict {
	_, errs := Parse(src, "")
	return j2From(src, errs)
}

func j2From(src string, errs []string) Verdict {
	if len(errs) == 0 {
		return Complete
	}
	toks := Tokens(src)
	eof := toks[len(toks)-1]
	if p, ok := ErrorPosition(errs[0]); ok && p.Line == eof.Line && p.Col == eof.Col {
		return Incomplete
	}
	return Invalid
}

// ParseWithin parses on a separate goroutine and gives up after d. The parser
// cannot be cancelled, so a timed-out goroutine keeps running.
func ParseWithin(src string, d time.Duration) (prog *ast.Program, errs []string, timedOut bool) {
	type out struct {
		prog *ast.Program
		errs []string
	}
	ch := make(chan out, 1)
	go func() {
		p, e := Parse(src, "")
		ch <- out{p, e}
	}()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case o := <-ch:
		return o.prog, o.errs, false
	case <-timer.C:
		return nil, nil, true
	}
}
