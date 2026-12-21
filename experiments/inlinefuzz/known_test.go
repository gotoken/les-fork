package inlinefuzz

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// knownPairs are pairs of spellings that must parse to the same program: the
// reproducers from the original reports and from both reviews.
var knownPairs = []struct{ name, a, b string }{
	// Other constructs that start a block or a statement list inside a
	// same-line body.
	{"block-literal-in-inline-body",
		"if c: run(1) do |x|:\n    if d: print \"a\"\n    else: print \"b\"\nelse: print \"e\"\nprint \"END\"\n",
		"if c:\n    run(1) do |x|:\n        if d: print \"a\"\n        else: print \"b\"\nelse: print \"e\"\nprint \"END\"\n"},
	{"error-else-block-in-inline-body",
		"if c: v = g() else:\n    if d: print \"a\"\n    else: print \"b\"\nelse: print \"e\"\nprint \"END\"\n",
		"if c:\n    v = g() else:\n        if d: print \"a\"\n        else: print \"b\"\nelse: print \"e\"\nprint \"END\"\n"},
	{"case-inline-def-with-if",
		"match x:\n    case Int: def f(): if d: print \"a\"\n    case _: print \"b\"\nprint \"END\"\n",
		"match x:\n    case Int:\n        def f(): if d: print \"a\"\n    case _: print \"b\"\nprint \"END\"\n"},
	{"match-in-inline-body-then-else",
		"if c: match x:\n    case Int: print \"a\"\nelse: print \"b\"\nprint \"END\"\n",
		"if c:\n    match x:\n        case Int: print \"a\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"inline-match-with-indented-case-block-if",
		"if c: match x:\n    case Int:\n        if d: print \"a\"\n        else: print \"i\"\nelse: print \"b\"\nprint \"END\"\n",
		"if c:\n    match x:\n        case Int:\n            if d: print \"a\"\n            else: print \"i\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"explicit-indent-then-else",
		"if c: +; if d: print \"a\"; -; else: print \"b\"\nprint \"END\"\n",
		"if c:\n    if d: print \"a\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"semicolon-sibling-if-takes-else",
		"if c: print \"a\"; if d: print \"b\"\nelse: print \"e\"\nprint \"END\"\n",
		"if c: print \"a\"\nif d: print \"b\"\nelse: print \"e\"\nprint \"END\"\n"},
	{"for-inline-nested-if-else-outer",
		"if c: for d: if e: print \"a\"\nelse: print \"b\"\nprint \"END\"\n",
		"if c:\n    for d:\n        if e: print \"a\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"else-inline-body-is-if",
		"if c: print \"a\"\nelse: if d: print \"b\"\nprint \"END\"\n",
		"if c: print \"a\"\nelse:\n    if d: print \"b\"\nprint \"END\"\n"},

	{"report-if",
		"if false: print \"unexpected\"\nprint \"END\"\n",
		"if false:\n    print \"unexpected\"\nprint \"END\"\n"},
	{"report-case-value",
		"v = match 1:\n    case Int: \"int\"\nprint \"END\"\n",
		"v = match 1:\n    case Int:\n        \"int\"\nprint \"END\"\n"},
	{"report-case-side-effect",
		"match 1:\n    case Int: print \"matched\"\nprint \"END\"\n",
		"match 1:\n    case Int:\n        print \"matched\"\nprint \"END\"\n"},
	{"report-for-condition",
		"i = 0\nfor i < 3: i = i + 1\nprint \"END\"\n",
		"i = 0\nfor i < 3:\n    i = i + 1\nprint \"END\"\n"},
	{"report-for-infinite-break",
		"for: break\nprint \"END\"\n",
		"for:\n    break\nprint \"END\"\n"},
	{"report-else",
		"x = 0\nif x == 0:\n    print \"then\"\nelse: print \"inline-else\"\nprint \"END\"\n",
		"x = 0\nif x == 0:\n    print \"then\"\nelse:\n    print \"inline-else\"\nprint \"END\"\n"},
	{"review1-nested-if",
		"if false: if true: print \"a\"\nelse: print \"b\"\nprint \"END\"\n",
		"if false:\n    if true: print \"a\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"review1-nested-if-outer-true",
		"if true: if false: print \"a\"\nelse: print \"b\"\nprint \"END\"\n",
		"if true:\n    if false: print \"a\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"review2-def-between-ifs",
		"if false: def f(): if true: print \"a\"\nelse: print \"b\"\nprint \"END\"\n",
		"if false:\n    def f(): if true: print \"a\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"review2-def-between-ifs-expanded-def",
		"if false: def f(): if true: print \"a\"\nelse: print \"b\"\nprint \"END\"\n",
		"if false:\n    def f():\n        if true: print \"a\"\nelse: print \"b\"\nprint \"END\"\n"},
	{"review2-one-line-match",
		"match 1: +; case Int: 1; case _: 2;; print \"END\"\n",
		"match 1:\n    case Int: 1\n    case _: 2\nprint \"END\"\n"},
}

func TestKnownPairs(t *testing.T) {
	for _, p := range knownPairs {
		t.Run(p.name, func(t *testing.T) {
			o, ra, rb := Compare(p.a, p.b)
			if o != BothEqual {
				t.Fatalf("outcome %s\nA errors: %v\nB errors: %v\nA ast: %s\nB ast: %s", o, ra.Errors, rb.Errors, ra.AST, rb.AST)
			}
		})
	}
}

var flagReplay = ""

// TestReplayFailures re-runs the minimized failures saved by an earlier run.
// Set INLINEFUZZ_REPLAY to a failures file.
func TestReplayFailures(t *testing.T) {
	path := os.Getenv("INLINEFUZZ_REPLAY")
	if path == "" {
		t.Skip("set INLINEFUZZ_REPLAY to a *-failures.json file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fs []Failure
	if err := json.Unmarshal(data, &fs); err != nil {
		t.Fatal(err)
	}
	counts := map[Outcome]int{}
	for _, f := range fs {
		o, _, _ := Compare(f.SrcA, f.SrcB)
		counts[o]++
		if o != BothEqual {
			t.Logf("still differs (%s): %s", o, f.Signature)
		}
	}
	summary := strings.Join([]string{
		"replayed=" + itoa(len(fs)),
		"both-accepted-equal=" + itoa(counts[BothEqual]),
		"ast-differs=" + itoa(counts[AstDiffers]),
		"one-rejected=" + itoa(counts[OneRejected]),
		"both-rejected=" + itoa(counts[BothRejected]),
	}, " ")
	t.Log(summary)
	_ = os.WriteFile(filepath.Join(filepath.Dir(path), "replay-"+strings.TrimSuffix(filepath.Base(path), ".json")+"-"+os.Getenv("INLINEFUZZ_LABEL")+".txt"), []byte(summary+"\n"), 0o644)
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
