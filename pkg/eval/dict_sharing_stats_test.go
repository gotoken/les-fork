//go:build dkstats

package eval

import (
	"fmt"
	"os"
	"testing"
)

// With the dkstats tag, Force panics while a dictionary tree operation runs.
func TestMain(m *testing.M) {
	rc := m.Run()
	fmt.Fprintf(os.Stderr, "tree operations: lookups=%d sets=%d, Force calls inside them: none unless a test failed\n", dictStats.lookups, dictStats.sets)
	os.Exit(rc)
}

func TestDictSharingForceGuard(t *testing.T) {
	dictStats.inHAMT++
	defer func() {
		dictStats.inHAMT--
		if recover() == nil {
			t.Fatal("the guard did not fire")
		}
	}()
	Force(NewIntValue(0))
}
