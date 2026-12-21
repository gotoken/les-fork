package inlinefuzz

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestCorpusCost replays a fuzz corpus directory and reports the slowest and
// most allocating inputs. Set INLINEFUZZ_CORPUS to the directory.
func TestCorpusCost(t *testing.T) {
	dir := os.Getenv("INLINEFUZZ_CORPUS")
	if dir == "" {
		t.Skip("set INLINEFUZZ_CORPUS")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	type row struct {
		name  string
		bytes int
		dur   time.Duration
		alloc uint64
	}
	var rows []row
	hung, panics := 0, 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lines := strings.SplitN(string(data), "\n", 2)
		if len(lines) < 2 || !strings.HasPrefix(lines[1], "string(") {
			continue
		}
		lit := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(lines[1]), "string("), ")")
		src, err := strconv.Unquote(lit)
		if err != nil {
			continue
		}
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		st := time.Now()
		_, h, p := parseWithDeadline(src, 10*time.Second)
		d := time.Since(st)
		runtime.ReadMemStats(&m1)
		if h {
			hung++
		}
		if p != nil {
			panics++
		}
		rows = append(rows, row{filepath.Base(f), len(src), d, m1.TotalAlloc - m0.TotalAlloc})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].alloc > rows[j].alloc })
	out := fmt.Sprintf("corpus files replayed=%d hung=%d panics=%d\ntop allocations:\n", len(rows), hung, panics)
	for i := 0; i < 5 && i < len(rows); i++ {
		out += fmt.Sprintf("  %s bytes=%d time=%s alloc=%dKiB\n", rows[i].name, rows[i].bytes, rows[i].dur, rows[i].alloc>>10)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].dur > rows[j].dur })
	out += "slowest:\n"
	for i := 0; i < 3 && i < len(rows); i++ {
		out += fmt.Sprintf("  %s bytes=%d time=%s alloc=%dKiB\n", rows[i].name, rows[i].bytes, rows[i].dur, rows[i].alloc>>10)
	}
	t.Log("\n" + out)
	_ = os.WriteFile(filepath.Join("results", "corpus-cost-"+os.Getenv("INLINEFUZZ_LABEL")+".txt"), []byte(out), 0o644)
}
