package typerep

// Prepare partially evaluates a symbolic expression with no parameter bindings.
// Closed subexpressions share descriptors immediately; open expressions keep
// only their unresolved structure. Called during elaboration, not thunk creation.
func (r *Registry) Prepare(e Expr) Expr {
	if e.n == nil || e.n.kind == "concrete" || e.n.registry == r {
		return e
	}
	if rep := r.Resolve(e, Bindings{}); rep.Known() {
		return Concrete(rep)
	}
	n := *e.n
	n.registry = r
	n.args = make([]Expr, len(e.n.args))
	for i, a := range e.n.args {
		n.args[i] = r.Prepare(a)
	}
	return Expr{&n}
}

// Deferred captures a static type expression and the immutable type bindings
// visible when a thunk is created. It never captures or evaluates Les values.
// Resolve memoizes both known and unavailable evidence; it is used only by the
// single-threaded evaluator. Closed expressions do not retain a binding frame.
type Deferred struct {
	expr     Expr
	bindings Bindings
}

func (r *Registry) Defer(e Expr, b Bindings) Deferred {
	if e.n == nil || r == nil {
		return Deferred{}
	}
	if e.n.kind == "concrete" {
		if !r.owns(e.n.concrete) {
			return Deferred{}
		}
		return Deferred{expr: e}
	}
	if e.n.registry != r {
		e = r.Prepare(e)
	}
	if e.n.kind == "concrete" {
		if !r.owns(e.n.concrete) {
			return Deferred{}
		}
		return Deferred{expr: e}
	}
	return Deferred{expr: e, bindings: b}
}

func (d *Deferred) Resolve() Rep {
	if d.expr.n == nil {
		return Rep{}
	}
	if d.expr.n.kind == "concrete" {
		return d.expr.n.concrete
	}
	rep := d.expr.n.registry.Resolve(d.expr, d.bindings)
	*d = Deferred{expr: Concrete(rep)}
	return rep
}
