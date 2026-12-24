package eval

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// PeekOptions limits PeekString. Zero means the default.
type PeekOptions struct {
	MaxDepth int // nesting levels of containers
	MaxItems int // elements shown per container
	MaxBytes int // bytes of the whole result, not counting the truncation mark

	Exprs   bool // show <thunk: source> instead of <thunk>
	MaxExpr int  // bytes of one expression; 0 means 120
}

// peekTruncated ends a result that was cut at MaxBytes.
const peekTruncated = "<truncated>"

// PeekString renders v without forcing thunks and without calling any method
// written in Les. Unevaluated thunks are shown as <thunk>, or with Exprs as what
// they would evaluate. Failed thunks are shown with their error. A result that reaches
// MaxBytes is cut there and ends with "<truncated>".
func PeekString(v Value, opt PeekOptions) string {
	if opt.MaxDepth <= 0 {
		opt.MaxDepth = 8
	}
	if opt.MaxItems <= 0 {
		opt.MaxItems = 100
	}
	if opt.MaxBytes <= 0 {
		opt.MaxBytes = 4096
	}
	if opt.MaxExpr <= 0 {
		opt.MaxExpr = 120
	}
	p := &peeker{opt: opt, active: make(map[Value]bool)}
	p.value(v, 0)
	return p.b.String()
}

type peeker struct {
	b      strings.Builder
	opt    PeekOptions
	active map[Value]bool // containers and thunks on the current path
	full   bool           // MaxBytes was reached; nothing more is written
}

// room is the number of bytes that can still be written.
func (p *peeker) room() int { return p.opt.MaxBytes - p.b.Len() }

func (p *peeker) write(s string) {
	if p.full {
		return
	}
	if n := p.room(); len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		p.b.WriteString(s[:n] + peekTruncated)
		p.full = true
		return
	}
	p.b.WriteString(s)
}

// enter marks v as being printed; it prints "..." and returns false on a cycle
// or when the depth limit is reached.
func (p *peeker) enter(v Value, depth int) bool {
	if p.active[v] || depth >= p.opt.MaxDepth {
		p.write("...")
		return false
	}
	p.active[v] = true
	return true
}

// item writes the separator for the i-th element and reports whether to show it.
func (p *peeker) item(i int) bool {
	if i > 0 {
		p.write(", ")
	}
	if i >= p.opt.MaxItems {
		p.write("...")
		return false
	}
	return !p.full
}

func (p *peeker) value(v Value, depth int) {
	if p.full {
		return
	}
	switch x := v.(type) {
	case nil:
		p.write("nil")
	case *Thunk:
		if !x.Evaluated {
			if failure, ok := x.Value.(*thunkError); ok {
				p.write(failure.String())
			} else {
				if p.opt.Exprs {
					p.write(pendingText(x, p.opt.MaxExpr))
				} else {
					p.write("<thunk>")
				}
			}
			return
		}
		if p.active[x] {
			p.write("...")
			return
		}
		p.active[x] = true
		p.value(x.Value, depth)
		delete(p.active, x)
	case StringValue:
		p.write(strconv.Quote(p.head(string(x))))
	case BytesValue:
		p.write(BytesValue(p.head(string(x))).String())
	case *MatchValue:
		p.match(x)
	case IntValue:
		// Converting a huge integer to digits is expensive.
		if x.big != nil && x.big.BitLen() > 4*p.opt.MaxBytes {
			p.write("<big Int>")
			return
		}
		p.write(x.String())
	case *TupleValue:
		if !p.enter(x, depth) {
			return
		}
		p.write("(")
		for i, e := range x.Elements {
			if !p.item(i) {
				break
			}
			p.value(e, depth+1)
		}
		if x.IsVariadic {
			p.write(", ...")
		}
		p.write(")")
		delete(p.active, x)
	case *DictValue:
		if !p.enter(x, depth) {
			return
		}
		p.write("{")
		i := 0
		x.ForEach(func(dk DictKey, key, val Value) bool {
			if !p.item(i) {
				return false
			}
			i++
			p.value(key, depth+1)
			p.write(": ")
			p.value(val, depth+1)
			return true
		})
		p.write("}")
		delete(p.active, x)
	case *StructInstance:
		if x.Def == nil || !p.enter(x, depth) {
			return
		}
		p.write(x.Def.Name)
		if len(x.TypeArgs) > 0 {
			p.write("[" + strings.Join(x.TypeArgs, ", ") + "]")
		}
		p.write("(")
		i := 0
		for _, name := range x.Def.FieldOrder {
			var field Value
			if f, ok := x.Fields[name]; ok {
				field = f
			} else if e, ok := x.Embedded[name]; ok {
				field = e
			} else {
				continue
			}
			if !p.item(i) {
				break
			}
			i++
			p.write(name + ": ")
			p.value(field, depth+1)
		}
		p.write(")")
		delete(p.active, x)
	case *StructDefValue:
		p.write("<struct " + x.Name + ">")
	default:
		// Scalars, functions, modules and interfaces run no user code.
		p.write(x.String())
	}
}

// match renders x as its String does, but converts no more of its strings than
// can be shown.
func (p *peeker) match(x *MatchValue) {
	group := func(v Value) {
		if s, ok := v.(StringValue); ok {
			p.write(inspectString(p.head(string(s))))
		} else {
			p.write("nil")
		}
	}
	p.write("<Match ")
	var groups []Value
	if len(x.Groups) == 0 {
		p.write(`""`)
	} else {
		group(x.Groups[0])
		groups = x.Groups[1:]
	}
	p.write(" groups=(")
	for i, g := range groups {
		if !p.item(i) {
			break
		}
		group(g)
	}
	if len(groups) == 1 {
		p.write(",")
	}
	p.write(")>")
}

// head cuts s to a length that already exceeds the room left, so that a long
// string is not converted as a whole.
func (p *peeker) head(s string) string {
	if n := p.room() + 1; len(s) > n {
		for n < len(s) && !utf8.RuneStart(s[n]) {
			n++
		}
		return s[:n]
	}
	return s
}
