//go:build !js

package eval

import (
	"os"
	"slices"
	"syscall"
	"testing"
)

type fakeSignal struct{}

func (fakeSignal) String() string { return "fake" }
func (fakeSignal) Signal()        {}

func TestWatchedSignalsMapToKinds(t *testing.T) {
	cases := []struct {
		sig  os.Signal
		kind signalKind
		code int
	}{
		{syscall.SIGINT, sigKindInterrupt, 130},
		{syscall.SIGTERM, sigKindTerminate, 143},
		{syscall.SIGHUP, sigKindHangup, 129},
	}
	if len(watchedSignals) != len(cases) {
		t.Errorf("watchedSignals = %v, want %d signals", watchedSignals, len(cases))
	}
	for _, c := range cases {
		if !slices.Contains(watchedSignals, c.sig) {
			t.Errorf("%v is not watched", c.sig)
		}
		kind, ok := signalKindFromOS(c.sig)
		if !ok || kind != c.kind {
			t.Errorf("signalKindFromOS(%v) = %v, %v; want %v, true", c.sig, kind, ok, c.kind)
			continue
		}
		if got := kind.exitCode(); got != c.code {
			t.Errorf("exit code for %v = %d, want %d", c.sig, got, c.code)
		}
	}
	if kind, ok := signalKindFromOS(fakeSignal{}); ok {
		t.Errorf("signalKindFromOS(fake) = %v, true; want false", kind)
	}
}
