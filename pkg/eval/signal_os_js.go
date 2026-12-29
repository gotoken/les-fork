//go:build js

package eval

import (
	"os"
	"syscall"
)

// syscall defines no SIGHUP on js. Go delivers no OS signals there, so the
// signal constants exist but none is ever received.
var watchedSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM}

func signalKindFromOS(sig os.Signal) (signalKind, bool) {
	switch sig {
	case os.Interrupt, syscall.SIGINT:
		return sigKindInterrupt, true
	case syscall.SIGTERM:
		return sigKindTerminate, true
	default:
		return 0, false
	}
}
