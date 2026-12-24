package session

import (
	"errors"
	"sync/atomic"

	"les/pkg/eval"
)

// A host without a terminal observes values between inputs. Such a stop is
// numbered, so that a request that arrives late is refused.

// Ref names a value seen at one stop. It is valid until the next input starts
// to run. It holds no pointer.
type Ref struct{ stop, id uint64 }

// ErrStale is returned for a Ref of an earlier stop or of another session.
var ErrStale = errors.New("session: stale reference")

// stops numbers the stops of all sessions of the process.
var stops atomic.Uint64

// View is what can be told about a value without evaluating anything.
type View struct {
	State   eval.State
	Text    string            // as PeekString renders it, with expressions
	Pending *eval.PendingInfo // set if State is Pending
}

// newStop makes every Ref obtained so far stale.
func (s *Session) newStop() { s.stop, s.observed, s.refs = stops.Add(1), nil, nil }

// Observe returns a reference to a top-level binding. It evaluates nothing. It
// must not be called while Eval is running.
func (s *Session) Observe(name string) (Ref, bool) {
	if id, ok := s.refs[name]; ok {
		return Ref{s.stop, id}, true
	}
	v, ok := s.ev.Lookup(name)
	if !ok {
		return Ref{}, false
	}
	if s.refs == nil {
		s.refs = make(map[string]uint64)
	}
	s.observed = append(s.observed, v)
	id := uint64(len(s.observed))
	s.refs[name] = id
	return Ref{s.stop, id}, true
}

// Inspect describes the value of r. It evaluates nothing. opt.Exprs is taken to
// be true. It must not be called while Eval is running.
func (s *Session) Inspect(r Ref, opt eval.PeekOptions) (View, error) {
	if r.stop != s.stop || r.id == 0 || r.id > uint64(len(s.observed)) {
		return View{}, ErrStale
	}
	v := s.observed[r.id-1]
	opt.Exprs = true
	view := View{State: eval.StateOf(v), Text: eval.PeekString(v, opt)}
	if info, ok := eval.Pend(v); ok {
		view.Pending = &info
	}
	return view, nil
}
