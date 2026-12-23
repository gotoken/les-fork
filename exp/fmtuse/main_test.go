package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/exp/corpus"
)

func TestExamples(t *testing.T) {
	files, changed := 0, 0
	err := filepath.WalkDir("../../examples", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".les") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		src := string(b)
		out, ferr := format(src)
		if ferr != nil {
			t.Errorf("%s: %v", path, ferr)
			return nil
		}
		if d := corpus.SameParse(src, out); d != "" {
			t.Errorf("%s: %s", path, d)
		}
		again, ferr := format(out)
		if ferr != nil || again != out {
			t.Errorf("%s: not idempotent (%v)", path, ferr)
		}
		if out != src {
			changed++
			t.Logf("changed: %s", path)
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Fatal(files, err)
	}
	t.Logf("%d files, %d changed", files, changed)
}

func TestKeepsInput(t *testing.T) {
	for _, src := range []string{"x = )\n", "def f(:\n"} {
		if out, err := format(src); err == nil || out != src {
			t.Errorf("%q: %q, %v", src, out, err)
		}
	}
}
