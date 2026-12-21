package inlinefuzz

import "math/rand"

// cloneProg deep-copies a tree.
func cloneProg(p []*Node) []*Node {
	out := make([]*Node, len(p))
	for i, n := range p {
		out[i] = cloneNode(n)
	}
	return out
}

func cloneBody(b Body) Body {
	return Body{Stmts: cloneProg(b.Stmts), ModeA: b.ModeA, ModeB: b.ModeB}
}

func cloneNode(n *Node) *Node {
	c := *n
	c.Then = cloneBody(n.Then)
	if n.Else != nil {
		e := cloneBody(*n.Else)
		c.Else = &e
	}
	c.Cases = make([]Case, len(n.Cases))
	for i, cs := range n.Cases {
		c.Cases[i] = Case{Pat: cs.Pat, Body: cloneBody(cs.Body)}
	}
	return &c
}

// candidates returns one-step simplifications of prog.
func candidates(prog []*Node) [][]*Node {
	var out [][]*Node
	// Delete a statement at the top level.
	if len(prog) > 1 {
		for i := range prog {
			c := cloneProg(prog)
			c = append(c[:i], c[i+1:]...)
			out = append(out, c)
		}
	}
	for i := range prog {
		for _, repl := range nodeCandidates(prog[i]) {
			c := cloneProg(prog)
			if repl == nil {
				c = append(c[:i], c[i+1:]...)
				if len(c) == 0 {
					continue
				}
			} else {
				c[i] = repl
			}
			out = append(out, c)
		}
	}
	return out
}

// nodeCandidates returns simpler replacements for n; nil means delete.
func nodeCandidates(n *Node) []*Node {
	var out []*Node
	simple := &Node{Kind: KSimple, Text: `print "a"`}
	if n.Kind != KSimple {
		out = append(out, simple)
		for _, b := range bodiesOf(n) {
			for _, s := range b.Stmts {
				out = append(out, cloneNode(s))
			}
		}
	}
	switch n.Kind {
	case KIf:
		if n.Else != nil {
			c := cloneNode(n)
			c.Else = nil
			out = append(out, c)
		}
	case KMatch:
		if len(n.Cases) > 1 {
			for i := range n.Cases {
				c := cloneNode(n)
				c.Cases = append(c.Cases[:i], c.Cases[i+1:]...)
				out = append(out, c)
			}
		}
	}
	// Shrink inside bodies: drop statements, recurse.
	for bi := range bodiesOf(n) {
		b := bodiesOf(n)[bi]
		if len(b.Stmts) > 1 {
			for j := range b.Stmts {
				c := cloneNode(n)
				cb := bodiesOf(c)[bi]
				cb.Stmts = append(cb.Stmts[:j], cb.Stmts[j+1:]...)
				out = append(out, c)
			}
		}
		for j := range b.Stmts {
			for _, repl := range nodeCandidates(b.Stmts[j]) {
				if repl == nil {
					continue
				}
				c := cloneNode(n)
				cb := bodiesOf(c)[bi]
				cb.Stmts[j] = repl
				out = append(out, c)
			}
		}
	}
	// Simplify simple text.
	if n.Kind == KSimple && n.Text != `print "a"` {
		out = append(out, &Node{Kind: KSimple, Text: `print "a"`})
	}
	if n.Kind != KSimple && n.Text != "c" && n.Kind != KDef && n.Kind != KMatch && n.Text != "" {
		c := cloneNode(n)
		c.Text = "c"
		out = append(out, c)
	}
	return out
}

// bodiesOf returns pointers to all direct bodies of n, in a stable order.
func bodiesOf(n *Node) []*Body {
	switch n.Kind {
	case KIf:
		bs := []*Body{&n.Then}
		if n.Else != nil {
			bs = append(bs, n.Else)
		}
		return bs
	case KFor, KDef:
		return []*Body{&n.Then}
	case KMatch:
		var bs []*Body
		for i := range n.Cases {
			bs = append(bs, &n.Cases[i].Body)
		}
		return bs
	}
	return nil
}

// Minimize greedily simplifies prog while bad(prog) stays true.
func Minimize(prog []*Node, bad func([]*Node) bool) []*Node {
	cur := cloneProg(prog)
	for iter := 0; iter < 200; iter++ {
		changed := false
		for _, c := range candidates(cur) {
			if bad(c) {
				cur = c
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	return cur
}

var _ = rand.Int
