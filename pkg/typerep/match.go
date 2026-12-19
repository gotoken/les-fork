package typerep

// NominalAssignable returns a definite answer only for identity/nominal,
// primitive, union, tuple and dictionary types. Unsupported types return unknown.
// A bare target named type accepts any specialization of that declaration.
func NominalAssignable(src, target Rep) (match, known bool) {
	if !src.Known() || !target.Known() || src.n.owner != target.n.owner {
		return false, false
	}
	if src == target {
		return true, true
	}
	a, b := src.n, target.n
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
		if a.kind != "named" || a.key != b.key {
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

// NamedIdentity returns the language-level key of a known nominal representation.
func NamedIdentity(r Rep) Key {
	if r.Known() && r.n.kind == "named" {
		return r.n.key
	}
	return Key{}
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
	if !src.Known() || !target.Known() || src.n.owner != target.n.owner {
		return false, false
	}
	a, b := src.n, target.n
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
