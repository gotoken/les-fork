package parser

import (
	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/source"
)

// NodeRange is the source extent of a node.
type NodeRange struct {
	Span source.Span
	// Synthetic is true for nodes the parser created without source tokens of
	// their own (the receiver of '@x', the expression statement wrapping an
	// inline lambda body, ...). Their Span covers their children, if any.
	Synthetic bool
}

// Ranges holds the source extents of the nodes of one parsed
// program. It is read-only after Parse returns and safe for concurrent reads.
//
// A node's range starts at the first token it consumed or the start of its
// first child, whichever comes first, and ends at the end of the last token
// it consumed or its last child. Layout tokens (newline, indent, dedent) and
// statement separators never end a range. Parentheses that only group an
// expression belong to no node. Comments are never part of a range unless
// they lie between the first and last token of the node.
type Ranges struct {
	nodes     map[ast.Node]NodeRange
	synthetic map[ast.Node]bool // synthetic nodes without any range
}

// Node returns the range of n. ok is false for nodes that are not part of the
// parsed tree, and for synthetic nodes without children; for the latter the
// returned NodeRange has Synthetic set.
func (r *Ranges) Node(n ast.Node) (NodeRange, bool) {
	if r == nil {
		return NodeRange{}, false
	}
	if nr, ok := r.nodes[n]; ok {
		return nr, true
	}
	if r.synthetic[n] {
		return NodeRange{Synthetic: true}, false
	}
	return NodeRange{}, false
}

type tokMark struct{ start, end int }

type rangeTracker struct {
	marks  map[ast.Node]tokMark
	parens map[ast.Node]tokMark // the outermost grouping pair around a node
}

func newRangeTracker() *rangeTracker {
	return &rangeTracker{marks: make(map[ast.Node]tokMark), parens: make(map[ast.Node]tokMark)}
}

func (p *Parser) tokens() []lexer.TokenSpan { return p.l.Metadata().Tokens }

func isLayoutOrSep(ts lexer.TokenSpan) bool {
	return ts.Synthetic || ts.Type == lexer.TokenSemicolon
}

// endFrom returns the index of the last token of a construct that started at
// token start and has just been parsed. Constructs that leave curToken on
// their last token end at curToken; constructs that moved past their end
// (a statement terminator, the dedent closing a block) end at the last token
// before the layout or separator tokens that follow them.
func (p *Parser) endFrom(start int) int {
	toks := p.tokens()
	cur := p.curIdx
	if cur >= len(toks) {
		cur = len(toks) - 1
	}
	passed := false
	for i := start + 1; i <= cur; i++ {
		if isLayoutOrSep(toks[i]) {
			passed = true
			break
		}
	}
	if cur >= 0 && start == cur && isLayoutOrSep(toks[cur]) {
		passed = true
	}
	if !passed || closesFrom(toks, start, cur) {
		return cur
	}
	for i := cur - 1; i >= start; i-- {
		if !isLayoutOrSep(toks[i]) {
			return i
		}
	}
	return start
}

// closesFrom reports whether token cur closes a bracket opened at or after
// token start: then a construct that contains layout tokens (a block inside
// brackets) still ends at cur.
func closesFrom(toks []lexer.TokenSpan, start, cur int) bool {
	depth := 0
	for i := cur; i >= start; i-- {
		switch toks[i].Type {
		case lexer.TokenRParen, lexer.TokenRBracket, lexer.TokenRBrace:
			depth++
		case lexer.TokenLParen, lexer.TokenLBracket, lexer.TokenLBrace:
			depth--
		}
		if depth <= 0 {
			return depth == 0 && i < cur
		}
	}
	return false
}

// markNode records n as spanning from token start to the construct's end,
// unless n was already recorded (an inner construct keeps its own extent
// when it is returned unchanged by an enclosing one, such as a parenthesized
// expression).
func (p *Parser) markNode(n ast.Node, start int) {
	if p.rt == nil || n == nil || start < 0 {
		return
	}
	if _, done := p.rt.marks[n]; done {
		return
	}
	p.rt.marks[n] = tokMark{start, p.endFrom(start)}
}

// markNodeTo records n as spanning tokens [start, end].
func (p *Parser) markNodeTo(n ast.Node, start, end int) {
	if p.rt == nil || n == nil || start < 0 {
		return
	}
	if _, done := p.rt.marks[n]; done {
		return
	}
	if end < start {
		end = start
	}
	p.rt.marks[n] = tokMark{start, end}
}

// markParen records one grouping pair around n, from token open to curToken.
// Pairs are closed from the inside out, so the last one is the outermost.
func (p *Parser) markParen(n ast.Node, open int) {
	if p.rt == nil || n == nil || isNilNode(n) {
		return
	}
	p.rt.parens[n] = tokMark{open, p.curIdx}
}

// prevRealIdx returns the index of the last non-layout, non-separator token
// before curToken.
func (p *Parser) prevRealIdx() int {
	toks := p.tokens()
	for i := p.curIdx - 1; i >= 0; i-- {
		if !isLayoutOrSep(toks[i]) {
			return i
		}
	}
	return 0
}

func spanOf(toks []lexer.TokenSpan, m tokMark) source.Span {
	return toks[m.start].Span.Union(toks[m.end].Span)
}

// finish computes the byte ranges of all nodes in prog.
func (rt *rangeTracker) finish(prog *ast.Program, meta *metadata) *Ranges {
	toks := meta.Tokens
	r := &Ranges{nodes: make(map[ast.Node]NodeRange), synthetic: make(map[ast.Node]bool)}
	// Post-order: children before parents, so that a parent covers them.
	var stack []ast.Node
	type frame struct {
		span source.Span
		has  bool
	}
	var frames []frame
	ast.Inspect(prog, func(n ast.Node) bool {
		if n != nil {
			stack = append(stack, n)
			frames = append(frames, frame{})
			return true
		}
		node := stack[len(stack)-1]
		fr := frames[len(frames)-1]
		stack = stack[:len(stack)-1]
		frames = frames[:len(frames)-1]
		var nr NodeRange
		ok := false
		if m, marked := rt.marks[node]; marked {
			nr.Span = spanOf(toks, m)
			if fr.has {
				nr.Span = nr.Span.Union(fr.span)
			}
			ok = true
		} else if fr.has {
			nr = NodeRange{Span: fr.span, Synthetic: true}
			ok = true
		}
		if _, isProg := node.(*ast.Program); isProg {
			nr = NodeRange{Span: source.Span{Start: 0, End: meta.File.Size()}}
			ok = true
		}
		if !ok {
			r.synthetic[node] = true
		} else {
			r.nodes[node] = nr
			if len(frames) > 0 {
				outer := nr.Span
				if m, ok := rt.parens[node]; ok {
					// A parent covers the parentheses around its child.
					outer = outer.Union(spanOf(toks, m))
				}
				parent := &frames[len(frames)-1]
				if parent.has {
					parent.span = parent.span.Union(outer)
				} else {
					parent.span, parent.has = outer, true
				}
			}
		}
		return true
	})
	return r
}

// isNilNode reports whether n is an interface holding a nil pointer (the
// parser returns typed nil nodes on some errors).
func isNilNode(n ast.Node) bool { return ast.IsNil(n) }
