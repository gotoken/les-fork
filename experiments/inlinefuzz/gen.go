// Package inlinefuzz holds experiments for the same-line block body parser
// change. It is not part of any upstream submission.
package inlinefuzz

import (
	"fmt"
	"math/rand"
	"strings"
)

type Kind int

const (
	KSimple Kind = iota
	KIf
	KFor
	KMatch
	KDef
)

// Body modes: how a body is written.
const (
	ModeExpanded = 0 // newline and indentation
	ModeInline   = 1 // single statement on the header line
	ModeExplicit = 2 // `+;` ... `-;` on the header line
)

type Body struct {
	Stmts        []*Node
	ModeA, ModeB int
}

type Case struct {
	Pat  string
	Body Body
}

type Node struct {
	Kind  Kind
	Text  string // simple: statement text; if/for: condition; match: target; def: name
	Then  Body   // if then-body, for body, def body
	Else  *Body
	Cases []Case
}

type genCtx struct {
	inFor, inDef bool
}

// Feature switches used while calibrating the generator.
var (
	AllowExplicit = true
	AllowNoise    = true
)

var conds = []string{"c", "d", "x > 0", "x == 1", "true", "false"}
var pats = []string{"Int", "String", "_", "Nil", "Float"}

var simples = []string{
	`print "a"`, `print "b"`, `x = 1`, `y = x + 1`, `f(1)`, `v = g() else: 0`, `v = g() else |e|: 0`,
	`print "k", 1`, `z = [1, 2]`, "x = 1 + \\\n2",
}

type Gen struct {
	R        *rand.Rand
	MaxDepth int
}

func (g *Gen) pick(s []string) string { return s[g.R.Intn(len(s))] }

func (g *Gen) simple(c genCtx) *Node {
	if c.inFor && g.R.Intn(6) == 0 {
		return &Node{Kind: KSimple, Text: g.pick([]string{"break", "continue"})}
	}
	if c.inDef && g.R.Intn(6) == 0 {
		return &Node{Kind: KSimple, Text: g.pick([]string{"return", "return 1"})}
	}
	return &Node{Kind: KSimple, Text: g.pick(simples)}
}

func (g *Gen) body(depth int, c genCtx) Body {
	n := 1
	if g.R.Intn(4) == 0 {
		n = 2 + g.R.Intn(2)
	}
	b := Body{}
	for i := 0; i < n; i++ {
		b.Stmts = append(b.Stmts, g.stmt(depth, c))
	}
	return b
}

func (g *Gen) stmt(depth int, c genCtx) *Node {
	if depth <= 0 || g.R.Intn(3) == 0 {
		return g.simple(c)
	}
	switch g.R.Intn(10) {
	case 0, 1, 2, 3:
		n := &Node{Kind: KIf, Text: g.pick(conds), Then: g.body(depth-1, c)}
		if g.R.Intn(2) == 0 {
			e := g.body(depth-1, c)
			n.Else = &e
		}
		return n
	case 4, 5:
		cc := c
		cc.inFor = true
		t := g.pick([]string{"i < 3", "c", ""})
		return &Node{Kind: KFor, Text: t, Then: g.body(depth-1, cc)}
	case 6, 7:
		n := &Node{Kind: KMatch, Text: "x"}
		k := 1 + g.R.Intn(3)
		for i := 0; i < k; i++ {
			n.Cases = append(n.Cases, Case{Pat: g.pick(pats), Body: g.body(depth-1, c)})
		}
		return n
	default:
		cc := genCtx{inDef: true}
		return &Node{Kind: KDef, Text: fmt.Sprintf("f%d", g.R.Intn(3)), Then: g.body(depth-1, cc)}
	}
}

// Program generates a top-level statement list.
func (g *Gen) Program() []*Node {
	k := 1 + g.R.Intn(3)
	var out []*Node
	for i := 0; i < k; i++ {
		out = append(out, g.stmt(g.MaxDepth, genCtx{}))
	}
	return out
}

// RandomizeModes assigns A and B modes: B equals A except for one flipped
// eligible body when flip is true.
func (g *Gen) RandomizeModes(prog []*Node, flip bool) {
	var bodies []*Body
	walkBodies(prog, func(b *Body) { bodies = append(bodies, b) })
	for _, b := range bodies {
		m := []int{ModeExpanded, ModeInline, ModeInline, ModeExplicit}[g.R.Intn(4)]
		b.ModeA, b.ModeB = m, m
	}
	if flip && len(bodies) > 0 {
		// Flip one body that is eligible for more than one form.
		var elig []*Body
		for _, b := range bodies {
			if len(eligibleModes(b)) > 1 {
				elig = append(elig, b)
			}
		}
		if len(elig) > 0 {
			b := elig[g.R.Intn(len(elig))]
			modes := eligibleModes(b)
			a := modes[g.R.Intn(len(modes))]
			bb := modes[g.R.Intn(len(modes))]
			for bb == a {
				bb = modes[g.R.Intn(len(modes))]
			}
			b.ModeA, b.ModeB = a, bb
		}
	}
}

func walkBodies(prog []*Node, f func(*Body)) {
	for _, n := range prog {
		switch n.Kind {
		case KIf:
			f(&n.Then)
			walkBodies(n.Then.Stmts, f)
			if n.Else != nil {
				f(n.Else)
				walkBodies(n.Else.Stmts, f)
			}
		case KFor, KDef:
			f(&n.Then)
			walkBodies(n.Then.Stmts, f)
		case KMatch:
			for i := range n.Cases {
				f(&n.Cases[i].Body)
				walkBodies(n.Cases[i].Body.Stmts, f)
			}
		}
	}
}

func eligibleModes(b *Body) []int {
	modes := []int{ModeExpanded}
	if len(b.Stmts) == 1 && !(b.Stmts[0].Kind == KIf && b.Stmts[0].Else != nil) {
		modes = append(modes, ModeInline)
	}
	allSimple := len(b.Stmts) > 0 && AllowExplicit
	for _, s := range b.Stmts {
		if s.Kind != KSimple || strings.Contains(s.Text, "\n") {
			allSimple = false
		}
	}
	if allSimple {
		modes = append(modes, ModeExplicit)
	}
	return modes
}

func effMode(b *Body, want int) int {
	for _, m := range eligibleModes(b) {
		if m == want {
			return want
		}
	}
	return ModeExpanded
}

// Render writes the program in form A or B. Noise (comments, blank lines,
// joined simple statements) is random and independent per rendering.
func Render(prog []*Node, which byte, noise *rand.Rand) string {
	r := &renderer{which: which, noise: noise}
	var lines []string
	lines = append(lines, r.stmts(prog, 0)...)
	lines = append(lines, `print "END"`)
	return strings.Join(r.decorate(lines), "\n") + "\n"
}

type renderer struct {
	which byte
	noise *rand.Rand
}

func (r *renderer) mode(b *Body) int {
	if r.which == 'A' {
		return effMode(b, b.ModeA)
	}
	return effMode(b, b.ModeB)
}

func (r *renderer) stmts(ss []*Node, L int) []string {
	var out []string
	for _, s := range ss {
		out = append(out, r.stmt(s, L)...)
	}
	return out
}

func ind(L int) string { return strings.Repeat("    ", L) }

func (r *renderer) stmt(n *Node, L int) []string {
	p := ind(L)
	switch n.Kind {
	case KSimple:
		parts := strings.Split(n.Text, "\n")
		out := []string{p + parts[0]}
		for _, s := range parts[1:] {
			out = append(out, p+"        "+s)
		}
		return out
	case KIf:
		out := r.body(p+"if "+n.Text+":", &n.Then, L)
		if n.Else != nil {
			out = append(out, r.body(p+"else:", n.Else, L)...)
		}
		return out
	case KFor:
		h := p + "for:"
		if n.Text != "" {
			h = p + "for " + n.Text + ":"
		}
		return r.body(h, &n.Then, L)
	case KMatch:
		out := []string{p + "match " + n.Text + ":"}
		for i := range n.Cases {
			out = append(out, r.body(p+"    case "+n.Cases[i].Pat+":", &n.Cases[i].Body, L+1)...)
		}
		return out
	case KDef:
		return r.body(p+"def "+n.Text+"():", &n.Then, L)
	}
	return nil
}

func (r *renderer) body(hdr string, b *Body, L int) []string {
	switch r.mode(b) {
	case ModeInline:
		sub := r.stmt(b.Stmts[0], L+1)
		first := strings.TrimLeft(sub[0], " ")
		return append([]string{hdr + " " + first}, sub[1:]...)
	case ModeExplicit:
		var parts []string
		for _, s := range b.Stmts {
			parts = append(parts, s.Text)
		}
		return []string{hdr + " +; " + strings.Join(parts, "; ") + "; -;"}
	}
	out := []string{hdr}
	// Join runs of simple one-line statements with ';' sometimes.
	i := 0
	for i < len(b.Stmts) {
		s := b.Stmts[i]
		if s.Kind == KSimple && !strings.Contains(s.Text, "\n") && i+1 < len(b.Stmts) &&
			b.Stmts[i+1].Kind == KSimple && !strings.Contains(b.Stmts[i+1].Text, "\n") && AllowNoise && r.noise.Intn(3) == 0 {
			out = append(out, ind(L+1)+s.Text+"; "+b.Stmts[i+1].Text)
			i += 2
			continue
		}
		out = append(out, r.stmt(s, L+1)...)
		i++
	}
	return out
}

// decorate adds trailing comments and blank lines. A comment is never added
// to a line that ends with a backslash continuation.
func (r *renderer) decorate(lines []string) []string {
	if !AllowNoise {
		return lines
	}
	var out []string
	for _, l := range lines {
		if !strings.HasSuffix(l, "\\") && r.noise.Intn(8) == 0 {
			l += " # note"
		}
		out = append(out, l)
		if r.noise.Intn(10) == 0 && !strings.HasSuffix(l, "\\") {
			out = append(out, "")
		}
	}
	return out
}
