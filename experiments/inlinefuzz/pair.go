package inlinefuzz

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Outcome classifies the comparison of two renderings of one tree.
type Outcome int

const (
	BothEqual    Outcome = iota // both accepted, ASTs equal
	BothRejected                // both rejected; excluded from equal counts
	AstDiffers                  // both accepted, ASTs differ
	OneRejected                 // exactly one rejected
)

func (o Outcome) String() string {
	return [...]string{"both-accepted-equal", "both-rejected", "ast-differs", "one-rejected"}[o]
}

func Compare(a, b string) (Outcome, ParseResult, ParseResult) {
	ra, rb := Parse(a), Parse(b)
	okA, okB := len(ra.Errors) == 0, len(rb.Errors) == 0
	switch {
	case okA && okB && ra.AST == rb.AST:
		return BothEqual, ra, rb
	case okA && okB:
		return AstDiffers, ra, rb
	case !okA && !okB:
		return BothRejected, ra, rb
	}
	return OneRejected, ra, rb
}

// Failure is one saved mismatch.
type Failure struct {
	Seed      int64  `json:"seed"`
	Index     int    `json:"index"`
	Outcome   string `json:"outcome"`
	SrcA      string `json:"src_a"`
	SrcB      string `json:"src_b"`
	Signature string `json:"signature"`
	Minimized bool   `json:"minimized"`
}

func MarshalFailures(fs []Failure) []byte {
	b, _ := json.MarshalIndent(fs, "", "  ")
	return b
}

// Signature describes the shape of a tree and where the forms differ, without
// leaf texts, so that minimized failures can be grouped.
func Signature(prog []*Node) string {
	var sb strings.Builder
	var rec func(ns []*Node)
	modeStr := func(b *Body) string {
		return fmt.Sprintf("<%d%d>", b.ModeA, b.ModeB)
	}
	rec = func(ns []*Node) {
		for _, n := range ns {
			switch n.Kind {
			case KSimple:
				sb.WriteString("s;")
			case KIf:
				sb.WriteString("if" + modeStr(&n.Then) + "(")
				rec(n.Then.Stmts)
				sb.WriteString(")")
				if n.Else != nil {
					sb.WriteString("else" + modeStr(n.Else) + "(")
					rec(n.Else.Stmts)
					sb.WriteString(")")
				}
				sb.WriteString(";")
			case KFor:
				sb.WriteString("for" + modeStr(&n.Then) + "(")
				rec(n.Then.Stmts)
				sb.WriteString(");")
			case KDef:
				sb.WriteString("def" + modeStr(&n.Then) + "(")
				rec(n.Then.Stmts)
				sb.WriteString(");")
			case KMatch:
				sb.WriteString("match(")
				for i := range n.Cases {
					sb.WriteString("case" + modeStr(&n.Cases[i].Body) + "(")
					rec(n.Cases[i].Body.Stmts)
					sb.WriteString(")")
				}
				sb.WriteString(");")
			}
		}
	}
	rec(prog)
	return sb.String()
}
