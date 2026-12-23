package replapi

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const helperEnv = "REPLAPI_HELPER"

func runHelper(mode string) int {
	switch mode {
	case "split", "whole":
		return splitHelper(os.Getenv("REPLAPI_PATH"), os.Getenv("REPLAPI_BASE"), mode == "whole")
	}
	return runSignalHelper(mode)
}

// helperCommand re-runs the test binary in the given mode with a deadline.
func helperCommand(t *testing.T, mode string, env ...string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0]) // killed with SIGKILL
	cmd.Env = append(append(os.Environ(), helperEnv+"="+mode), env...)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

func dirOf(path string) string { return filepath.Dir(path) }
