package typerep

import (
	"strconv"
	"strings"
)

// A decoded identity key, used only for the nominal subset of assignability.
type decoded struct {
	kind, primitive string
	id              ID
	variadic        bool
	args            []Rep
}

func decode(r Rep) (decoded, bool) {
	var d decoded
	key := r.key
	take := func() (string, bool) {
		i := strings.IndexByte(key, ':')
		if i < 1 {
			return "", false
		}
		n, e := strconv.Atoi(key[:i])
		if e != nil || n < 0 || n > len(key)-i-1 {
			return "", false
		}
		part := key[i+1 : i+1+n]
		key = key[i+1+n:]
		return part, true
	}
	fields := make([]string, 6)
	for i := range fields {
		v, ok := take()
		if !ok {
			return d, false
		}
		fields[i] = v
	}
	d.kind, d.primitive = fields[0], fields[1]
	u, e1 := strconv.ParseUint(fields[2], 10, 64)
	l, e2 := strconv.Atoi(fields[3])
	c, e3 := strconv.Atoi(fields[4])
	if e1 != nil || e2 != nil || e3 != nil {
		return d, false
	}
	d.id = ID{u, l, c}
	d.variadic = fields[5] == "true"
	for key != "" {
		part, ok := take()
		if !ok {
			return d, false
		}
		d.args = append(d.args, Rep{part})
	}
	return d, true
}

// NominalAssignable returns a definite answer only for identity/nominal,
// primitive, union, tuple and dictionary types. Unsupported types return unknown.
// A bare target named type accepts any specialization of that declaration.
func NominalAssignable(src, target Rep) (match, known bool) {
	if !src.Known() || !target.Known() {
		return false, false
	}
	if src == target {
		return true, true
	}
	a, ok := decode(src)
	if !ok {
		return false, false
	}
	b, ok := decode(target)
	if !ok {
		return false, false
	}
	if a.kind == "union" {
		uncertain := false
		for _, m := range a.args {
			yes, k := NominalAssignable(m, target)
			if k && !yes {
				return false, true
			}
			if !k {
				uncertain = true
			}
		}
		return !uncertain, !uncertain
	}
	if b.kind == "union" {
		uncertain := false
		for _, m := range b.args {
			yes, k := NominalAssignable(src, m)
			if k && yes {
				return true, true
			}
			if !k {
				uncertain = true
			}
		}
		return false, !uncertain
	}
	if b.kind == "named" {
		if a.kind != "named" || a.id != b.id {
			return false, true
		}
		if len(b.args) == 0 {
			return true, true
		}
		if len(a.args) != len(b.args) {
			return false, false
		}
		uncertain := false
		for i, arg := range a.args {
			yes, k := NominalAssignable(arg, b.args[i])
			if k && !yes {
				return false, true
			}
			if !k {
				uncertain = true
			}
		}
		return !uncertain, !uncertain
	}
	if b.kind == "primitive" {
		return a.kind == "primitive" && a.primitive == b.primitive, true
	}
	if b.kind == "dict" {
		if a.kind != "dict" {
			return false, true
		}
		if len(a.args) != 2 || len(b.args) != 2 {
			return false, false
		}
		return assignablePairs(a.args, b.args)
	}
	if b.kind == "tuple" {
		if a.kind != "tuple" {
			return false, true
		}
		if !b.variadic {
			if a.variadic || len(a.args) != len(b.args) {
				return false, true
			}
			return assignablePairs(a.args, b.args)
		}
		if len(b.args) == 0 {
			return true, true
		}
		if len(a.args) < len(b.args)-1 || (a.variadic && len(a.args) == 0) {
			return false, true
		}
		count := len(a.args)
		if a.variadic && len(b.args) > count {
			count = len(b.args)
		}
		uncertain := false
		for i := 0; i < count; i++ {
			ai, bi := i, i
			if ai >= len(a.args) {
				ai = len(a.args) - 1
			}
			if bi >= len(b.args) {
				bi = len(b.args) - 1
			}
			yes, k := NominalAssignable(a.args[ai], b.args[bi])
			if k && !yes {
				return false, true
			}
			if !k {
				uncertain = true
			}
		}
		return !uncertain, !uncertain
	}
	return false, false
}

// NamedDeclaration returns a declaration ID for a known nominal representation.
func NamedDeclaration(r Rep) ID {
	d, ok := decode(r)
	if ok && d.kind == "named" {
		return d.id
	}
	return ID{}
}

func assignablePairs(a, b []Rep) (bool, bool) {
	if len(a) != len(b) {
		return false, false
	}
	uncertain := false
	for i, r := range a {
		yes, k := NominalAssignable(r, b[i])
		if k && !yes {
			return false, true
		}
		if !k {
			uncertain = true
		}
	}
	return !uncertain, !uncertain
}

// NominalOverlap is the non-forcing overlap test for nominal or primitive
// patterns, including unions of them. This is not a test of the actual value.
// Compound value patterns may require demand and are left to the legacy path.
func NominalOverlap(src, target Rep) (bool, bool) {
	if !src.Known() || !target.Known() {
		return false, false
	}
	a, ok := decode(src)
	if !ok {
		return false, false
	}
	b, ok := decode(target)
	if !ok {
		return false, false
	}
	if a.kind == "union" {
		uncertain := false
		for _, m := range a.args {
			yes, k := NominalOverlap(m, target)
			if k && yes {
				return true, true
			}
			if !k {
				uncertain = true
			}
		}
		return false, !uncertain
	}
	if b.kind == "union" {
		uncertain := false
		for _, m := range b.args {
			yes, k := NominalOverlap(src, m)
			if k && yes {
				return true, true
			}
			if !k {
				uncertain = true
			}
		}
		return false, !uncertain
	}
	if b.kind != "named" && b.kind != "primitive" {
		return false, false
	}
	yes, k := NominalAssignable(src, target)
	if k && yes {
		return true, true
	}
	reverse, kr := NominalAssignable(target, src)
	if kr && reverse {
		return true, true
	}
	return false, k && kr
}
