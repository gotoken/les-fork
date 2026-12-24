package eval

import (
	"strings"
	"unicode/utf8"

	"les/pkg/ast"
	"les/pkg/parser"
	"les/pkg/source"
)

// This file describes unevaluated thunks without evaluating them.

// sourceText is the text of one input or module and where its expressions are.
type sourceText struct {
	name, text string
	spans      map[ast.Expr]source.Span
}

// newSourceText returns nil if f was parsed without ranges. It keeps neither f
// nor f.Ranges.
func newSourceText(f *parser.File) *sourceText {
	if f == nil || f.Ranges == nil {
		return nil
	}
	s := &sourceText{name: f.Name, text: f.Source, spans: make(map[ast.Expr]source.Span)}
	ast.Inspect(f.Program, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok {
			if r, ok := f.Ranges.Node(e); ok {
				s.spans[e] = r.Span
			}
		}
		return true
	})
	return s
}

// position returns the line and rune column, both 1-based, of a byte offset.
func (s *sourceText) position(off int) ast.Position {
	before := s.text[:off]
	start := strings.LastIndexByte(before, '\n') + 1
	return ast.Position{Line: strings.Count(before, "\n") + 1, Col: utf8.RuneCountInString(before[start:]) + 1}
}

// State says whether a value is available.
type State uint8

const (
	Evaluated State = iota
	Pending         // an unevaluated thunk
	Failed          // a thunk that remembers a failure
)

// PendingInfo says what an unevaluated thunk would do.
type PendingInfo struct {
	Source string       // the expression as written; "" if it is not known
	File   string       // name of the input or module
	Pos    ast.Position // start of Source, not the node position
	Op     string       // for a thunk without an expression, e.g. "gets"
}

// unevaluated follows evaluated thunks from v and returns the unevaluated one at
// the end, or nil if there is none. A cycle of evaluated thunks has none.
func unevaluated(v Value) *Thunk {
	slow, step := v, false
	for {
		t, ok := v.(*Thunk)
		if !ok {
			return nil
		}
		if !t.Evaluated {
			return t
		}
		v = t.Value
		if step {
			slow = slow.(*Thunk).Value
		}
		step = !step
		if next, ok := v.(*Thunk); ok && next == slow {
			return nil
		}
	}
}

// StateOf follows evaluated thunks and forces nothing.
func StateOf(v Value) State {
	t := unevaluated(v)
	if t == nil {
		return Evaluated
	}
	if _, ok := t.Value.(*thunkError); ok {
		return Failed
	}
	return Pending
}

// Pend describes the unevaluated thunk that v leads to, without forcing it. It
// returns false unless StateOf(v) is Pending.
func Pend(v Value) (PendingInfo, bool) {
	t := unevaluated(v)
	if t == nil {
		return PendingInfo{}, false
	}
	switch x := t.Value.(type) {
	case *thunkError:
		return PendingInfo{}, false
	case *thunkOp:
		return PendingInfo{Op: x.name}, true
	}
	if t.Env == nil || t.Env.evidence == nil || t.Env.evidence.source == nil {
		return PendingInfo{}, true
	}
	src := t.Env.evidence.source
	span, ok := src.spans[t.Expr]
	if !ok {
		return PendingInfo{}, true
	}
	return PendingInfo{Source: src.text[span.Start:span.End], File: src.name, Pos: src.position(span.Start)}, true
}

// pendingText renders an unevaluated thunk on one line, with at most max bytes
// of its expression.
func pendingText(t *Thunk, max int) string {
	info, _ := Pend(t)
	switch {
	case info.Op != "":
		return "<thunk: I/O " + info.Op + ">"
	case info.Source == "":
		return "<thunk>"
	}
	s, _, more := strings.Cut(info.Source, "\n")
	if more {
		s = strings.TrimRight(s, " \t\r")
	}
	if len(s) > max {
		n := max
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s, more = s[:n], true
	}
	if more {
		s += " ..."
	}
	return "<thunk: " + s + ">"
}

// thunkOp is stored in Thunk.Value of an unevaluated thunk that has a Producer.
type thunkOp struct{ name string }

func (o *thunkOp) String() string { return "<thunk>" }

var (
	opGets             = &thunkOp{"gets"}
	opStdinRead        = &thunkOp{"io::Stdin.Read"}
	opReaderRead       = &thunkOp{"bufio::Reader.Read"}
	opReaderReadLine   = &thunkOp{"bufio::Reader.ReadLine"}
	opReaderReadString = &thunkOp{"bufio::Reader.ReadString"}
	opReaderReadByte   = &thunkOp{"bufio::Reader.ReadByte"}
	opReaderReadRune   = &thunkOp{"bufio::Reader.ReadRune"}
	opReaderPeek       = &thunkOp{"bufio::Reader.Peek"}
)

// newOpThunk is NewActionThunk for an I/O operation that can be named while it
// is pending. The environment leads to the failure policy of the evaluator.
func (ev *Evaluator) newOpThunk(op *thunkOp, producer func() (Value, error)) *Thunk {
	return &Thunk{Producer: producer, Value: op, Env: ev.globalEnv}
}
