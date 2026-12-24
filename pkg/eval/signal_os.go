//go:build !js

package eval

import (
	"os"
	"syscall"
)

var watchedSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}

func signalKindFromOS(sig os.Signal) (signalKind, bool) {
	switch sig {
	case os.Interrupt, syscall.SIGINT:
		return sigKindInterrupt, true
	case syscall.SIGTERM:
		return sigKindTerminate, true
	case syscall.SIGHUP:
		return sigKindHangup, true
	default:
		return 0, false
	}
}
