package eval

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"les/pkg/lexer"
	"les/pkg/parser"
)

func envInt(n string, d int) int {
	if v, err := strconv.Atoi(os.Getenv(n)); err == nil {
		return v
	}
	return d
}

// KIND=go|les|file DEPTH NEST STACK(MiB)
func TestProbe(t *testing.T) {
	kind := os.Getenv("KIND")
	if kind == "" {
		t.Skip()
	}
	depth, nest := envInt("DEPTH", 1), envInt("NEST", 1)
	if s := envInt("STACK", 0); s > 0 {
		debug.SetMaxStack(s << 20)
	}
	start := time.Now()
	res := func() (res string) {
		defer func() {
			if r := recover(); r != nil {
				res = fmt.Sprintf("panic(%T): %.150v", r, r)
			}
		}()
		if kind == "go" {
			var v Value = NewIntValue(1)
			for i := 0; i < nest; i++ {
				prev := v
				v = NewActionThunk(func() (Value, error) { MakeDictKey(prev); return NewIntValue(1), nil })
				for d := 0; d < depth; d++ {
					v = &TupleValue{Elements: []Value{v}}
				}
			}
			return fmt.Sprintf("ok keylen=%d", len(MakeDictKey(v).Key))
		}
		key := strings.Repeat("(", depth) + "f(n - 1)" + strings.Repeat(", 0)", depth)
		code := "def f(n: Int) -> Bool:\n    if n == 0:\n        false\n    else:\n        d = {}\n        d.Has(" + key + ")\nprint f(" + strconv.Itoa(nest) + ")\n"
		if kind == "file" {
			b, err := os.ReadFile(os.Getenv("FILE"))
			if err != nil {
				return err.Error()
			}
			code = strings.ReplaceAll(string(b), "NEST", strconv.Itoa(nest))
			code = strings.ReplaceAll(code, "DEPTH", strconv.Itoa(depth))
		}
		p := parser.NewParser(lexer.NewLexer(code))
		prog := p.ParseProgram()
		if e := p.Errors(); len(e) > 0 {
			return "parse: " + e[0]
		}
		ev := NewEvaluator()
		var out strings.Builder
		ev.SetOutput(&out)
		if _, err := ev.EvalProgram(prog); err != nil {
			return fmt.Sprintf("error(%d bytes): %.90v ... %s", len(err.Error()), err, err.Error()[max(0, len(err.Error())-60):])
		}
		return "ok " + strings.TrimSpace(out.String())
	}()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	hwm := ""
	b, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "VmHWM") {
			hwm = strings.Join(strings.Fields(l), "")
		}
	}
	fmt.Printf("PROBE %s depth=%d nest=%d: %s | stack=%.0fMB %s %v\n", kind, depth, nest, res, float64(m.StackSys)/(1<<20), hwm, time.Since(start).Round(time.Millisecond))
}
