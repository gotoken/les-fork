// Package embeddedtypeargs compares the observable behaviour of the baseline
// and the experimental re-specialization modes on the same programs.
package embeddedtypeargs

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite expected/*.txt from the current behaviour")

var modes = []string{"base", "a", "akeep", "b", "bstrict"}

func TestModes(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "les")
	if out, err := exec.Command("go", "build", "-o", bin, "les/cmd/les").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	files, _ := filepath.Glob("[0-9]*.les")
	modular, _ := filepath.Glob("[0-9]*/main.les")
	files = append(files, modular...)
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			env := mode
			if mode == "base" {
				env = ""
			}
			var all strings.Builder
			for _, f := range files {
				cmd := exec.Command(bin, f)
				cmd.Env = append(os.Environ(), "LES_EMBED_MODE="+env)
				out, err := cmd.CombinedOutput()
				code := 0
				if err != nil {
					code = cmd.ProcessState.ExitCode()
				}
				fmt.Fprintf(&all, "=== %s (exit %d)\n%s", f, code, out)
			}
			path := filepath.Join("expected", mode+".txt")
			if *update {
				if err := os.WriteFile(path, []byte(all.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != all.String() {
				t.Errorf("output differs from %s:\n%s", path, all.String())
			}
		})
	}
}
