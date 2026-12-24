package eval

// The key of the string form built in one traversal (no quadratic copying).

import (
	"fmt"
	"strconv"
	"strings"
)

func makeDictKeyFlat(v Value) (DictKey, error) {
	v = Force(v)
	typ := keyContainerType(v)
	if typ == "" {
		return makeDictKeyWithVisited(v, nil, 0)
	}
	var w flatKeyWriter
	if err := w.writeContainer(v, make(map[any]bool), 0); err != nil {
		return DictKey{}, err
	}
	return DictKey{Type: typ, Key: w.key()}, nil
}

// flatKeyWriter writes the key of a container in one traversal. Every nested
// type and payload is framed by its byte length, but the length of a nested
// container is known only after its contents. Its prefix is left out of sb and
// recorded in prefixes; key puts the prefixes in place in one final copy. A
// parent thus never copies the finished key of a child, which would make the
// cost of a deep key quadratic.
type flatKeyWriter struct {
	sb       strings.Builder
	prefixes []flatKeyPrefix
	omitted  int // total length of the completed prefixes
}

// flatKeyPrefix is the length prefix "n:" that belongs at offset at of sb.
type flatKeyPrefix struct{ at, n int }

// writeValue forces v and writes its type and payload, each framed by its byte
// length. visited and depth are as for writeContainer.
func (w *flatKeyWriter) writeValue(v Value, visited map[any]bool, depth int) error {
	v = Force(v)
	typ := keyContainerType(v)
	if typ == "" {
		dk, err := makeDictKeyWithVisited(v, visited, depth)
		if err != nil {
			return err
		}
		writeFramedDictField(&w.sb, dk.Type)
		writeFramedDictField(&w.sb, dk.Key)
		return nil
	}
	writeFramedDictField(&w.sb, typ)
	i, start := len(w.prefixes), w.sb.Len()+w.omitted
	w.prefixes = append(w.prefixes, flatKeyPrefix{at: w.sb.Len()})
	if err := w.writeContainer(v, visited, depth); err != nil {
		return err
	}
	n := w.sb.Len() + w.omitted - start
	w.prefixes[i].n = n
	for w.omitted += len("0:"); n >= 10; n /= 10 {
		w.omitted++
	}
	return nil
}

// writeContainer writes the payload of a container. visited holds the containers
// around it, and depth is their number.
func (w *flatKeyWriter) writeContainer(v Value, visited map[any]bool, depth int) error {
	if visited[v] {
		if _, ok := v.(*DictValue); ok {
			w.sb.WriteString("{...}")
		} else {
			w.sb.WriteString("(...)")
		}
		return nil
	}
	if depth >= maxDictKeyDepth {
		return dictKeyDepthError()
	}
	visited[v] = true
	defer delete(visited, v)
	if dictStatsOn {
		dictStats.visits++
	}

	switch val := v.(type) {
	case *TupleValue:
		if val.IsVariadic {
			w.sb.WriteByte('1')
		} else {
			w.sb.WriteByte('0')
		}
		for _, el := range val.Elements {
			if err := w.writeValue(el, visited, depth+1); err != nil {
				return err
			}
		}
	case *DictValue:
		entries := val.SortedEntries()
		w.sb.WriteString(strconv.Itoa(len(entries)))
		w.sb.WriteByte(':')
		for _, e := range entries {
			// Dict keys were built when inserted; copying them restarts their depth count.
			writeFramedDictField(&w.sb, e.key.Type)
			writeFramedDictField(&w.sb, e.key.Key)
			if err := w.writeValue(e.val, visited, depth+1); err != nil {
				return err
			}
		}
	case *StructInstance:
		// Opaque handles (e.g. signal constants, term streams/states, rand, bufio) attach
		// instance-specific methods without declared fields and rely on pointer identity.
		if val.Def == nil || (len(val.Def.FieldOrder) == 0 && len(val.Def.EmbeddedNames) == 0 && len(val.Fields) > 0) {
			w.sb.WriteString(fmt.Sprintf("ptr:%p", val))
			return nil
		}

		if len(val.TypeArgs) == 0 && len(val.Def.TypeParams) > 0 {
			inferStructInstanceTypeArgs(val)
		}

		w.sb.WriteString("val:")
		writeStructDefKey(&w.sb, val.Def, val.TypeArgs)
		w.sb.WriteString(strconv.Itoa(len(val.Def.FieldOrder)))
		w.sb.WriteByte(':')
		for _, fName := range val.Def.FieldOrder {
			writeFramedDictField(&w.sb, fName)
			if fVal, ok := val.Fields[fName]; ok && fVal != nil {
				w.sb.WriteByte('1')
				if err := w.writeValue(fVal, visited, depth+1); err != nil {
					return err
				}
			} else {
				w.sb.WriteByte('0')
			}
		}
	}
	return nil
}

// key returns the payload with all length prefixes in place.
func (w *flatKeyWriter) key() string {
	payload := w.sb.String()
	if len(w.prefixes) == 0 {
		return payload
	}
	var out strings.Builder
	out.Grow(len(payload) + w.omitted)
	pos := 0
	for _, p := range w.prefixes {
		out.WriteString(payload[pos:p.at])
		out.WriteString(strconv.Itoa(p.n))
		out.WriteByte(':')
		pos = p.at
	}
	out.WriteString(payload[pos:])
	return out.String()
}
