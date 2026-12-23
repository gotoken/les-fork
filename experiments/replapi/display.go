package replapi

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"les/pkg/eval"
)

// Limits bounds Display output.
type Limits struct {
	Depth int // nesting levels, 0 means 6
	Width int // elements per container, 0 means 16
}

// Display renders v without forcing any thunk and without calling user code
// (no Inspect or String methods). It reads only exported fields.
//
// What it cannot show: the source text of a pending expression (there is no
// public AST printer) and why an evaluating thunk is in that state.
func Display(v eval.Value, lim Limits) string {
	if lim.Depth == 0 {
		lim.Depth = 6
	}
	if lim.Width == 0 {
		lim.Width = 16
	}
	d := &displayer{lim: lim, active: make(map[any]bool)}
	d.value(v, 0)
	return d.sb.String()
}

type displayer struct {
	sb     strings.Builder
	lim    Limits
	active map[any]bool // containers and thunks on the current path
}

func (d *displayer) enter(key any, depth int) bool {
	if d.active[key] {
		d.sb.WriteString("<cycle>")
		return false
	}
	if depth >= d.lim.Depth {
		d.sb.WriteString("<deep>")
		return false
	}
	d.active[key] = true
	return true
}

func (d *displayer) value(v eval.Value, depth int) {
	switch x := v.(type) {
	case nil:
		d.sb.WriteString("<none>")
	case *eval.Thunk:
		d.thunk(x, depth)
	case eval.StringValue:
		d.sb.WriteString(strconv.Quote(string(x)))
	case *eval.TupleValue:
		if !d.enter(x, depth) {
			return
		}
		defer delete(d.active, x)
		d.sb.WriteByte('(')
		for i, e := range x.Elements {
			if i > 0 {
				d.sb.WriteString(", ")
			}
			if i >= d.lim.Width {
				d.sb.WriteString("<more>")
				break
			}
			d.value(e, depth+1)
		}
		switch {
		case x.IsVariadic:
			d.sb.WriteString(", ...")
		case len(x.Elements) == 1:
			d.sb.WriteByte(',')
		}
		d.sb.WriteByte(')')
	case *eval.DictValue:
		d.dict(x, depth)
	case *eval.StructInstance:
		if !d.enter(x, depth) {
			return
		}
		defer delete(d.active, x)
		d.sb.WriteString(x.Def.Name)
		d.sb.WriteByte('(')
		for i, name := range x.Def.FieldOrder {
			if i > 0 {
				d.sb.WriteString(", ")
			}
			if i >= d.lim.Width {
				d.sb.WriteString("<more>")
				break
			}
			d.sb.WriteString(name + ": ")
			d.value(x.Fields[name], depth+1)
		}
		d.sb.WriteByte(')')
	default:
		// The remaining value kinds render without forcing anything.
		d.sb.WriteString(x.String())
	}
}

func (d *displayer) thunk(t *eval.Thunk, depth int) {
	if t.Evaluated {
		if d.active[t] {
			d.sb.WriteString("<cycle>")
			return
		}
		d.active[t] = true
		defer delete(d.active, t)
		d.value(t.Value, depth)
		return
	}
	d.sb.WriteString("<thunk")
	switch {
	case t.Evaluating:
		d.sb.WriteString(" evaluating")
	case t.Producer != nil:
		d.sb.WriteString(" action")
	}
	if t.InferredType != nil {
		fmt.Fprintf(&d.sb, " %v", t.InferredType)
	}
	if t.Expr != nil {
		p := t.Expr.Pos()
		fmt.Fprintf(&d.sb, " at %d:%d", p.Line, p.Col)
	}
	d.sb.WriteByte('>')
}

func (d *displayer) dict(x *eval.DictValue, depth int) {
	if !d.enter(x, depth) {
		return
	}
	defer delete(d.active, x)
	type entry struct {
		key         eval.DictKey
		keyVal, val eval.Value
	}
	var entries []entry
	x.ForEach(func(k eval.DictKey, kv, v eval.Value) bool {
		entries = append(entries, entry{k, kv, v})
		return true
	})
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i].key, entries[j].key
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return a.Key < b.Key
	})
	d.sb.WriteByte('{')
	for i, e := range entries {
		if i > 0 {
			d.sb.WriteString(", ")
		}
		if i >= d.lim.Width {
			d.sb.WriteString("<more>")
			break
		}
		if e.keyVal != nil {
			d.value(e.keyVal, depth+1)
		} else {
			d.sb.WriteString(e.key.Key)
		}
		d.sb.WriteString(": ")
		d.value(e.val, depth+1)
	}
	d.sb.WriteByte('}')
}
