package replapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var full = os.Getenv("REPLAPI_FULL") != ""

const (
	repoRoot      = "../.."
	parseDeadline = 2 * time.Second
)

type program struct {
	name string
	src  string
	path string // set for files that are run where they are
}

func parses(src string) bool {
	_, errs, timedOut := ParseWithin(src, parseDeadline)
	return !timedOut && len(errs) == 0
}

// exampleAndDocPrograms returns examples/**/*.les and the fenced python blocks
// of the language documents that parse.
func exampleAndDocPrograms(t *testing.T) (programs []program, rejected int) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(repoRoot, "examples"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".les" {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if parses(string(b)) {
			programs = append(programs, program{name: path, src: string(b), path: path})
		} else {
			rejected++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []string{"doc/syntax.md", "doc/reference.md"} {
		b, err := os.ReadFile(filepath.Join(repoRoot, doc))
		if err != nil {
			t.Fatal(err)
		}
		var block []string
		in, indent, start := false, "", 0
		for i, line := range strings.Split(string(b), "\n") {
			trimmed := strings.TrimSpace(line)
			switch {
			case !in && trimmed == "```python":
				in, block, start = true, nil, i+1
				indent = line[:strings.Index(line, "`")]
			case in && trimmed == "```":
				in = false
				src := strings.Join(block, "\n") + "\n"
				if parses(src) {
					programs = append(programs, program{name: doc + ":" + strconv.Itoa(start), src: src})
				} else {
					rejected++
				}
			case in:
				block = append(block, strings.TrimPrefix(line, indent))
			}
		}
	}
	return programs, rejected
}

// testSourcePrograms returns multi-line string literals of the implementation's
// tests that parse as Les and call print.
func testSourcePrograms(t *testing.T) (programs []program) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(repoRoot, "pkg", "*", "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, file := range files {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, isLit := n.(*ast.BasicLit)
			if !isLit || lit.Kind != token.STRING {
				return true
			}
			src, err := strconv.Unquote(lit.Value)
			if err != nil || !strings.Contains(src, "\n") || !strings.Contains(src, "print") || seen[src] {
				return true
			}
			seen[src] = true
			if parses(src) {
				programs = append(programs, program{name: file + ":" + strconv.Itoa(fset.Position(lit.Pos()).Line), src: src})
			}
			return true
		})
	}
	return programs
}

// cuts returns the byte offsets of every token start and line end.
func cuts(src string) []int {
	lineStart := []int{0}
	for i := range len(src) {
		if src[i] == '\n' {
			lineStart = append(lineStart, i+1)
		}
	}
	set := map[int]bool{}
	for i := 1; i < len(lineStart); i++ {
		set[lineStart[i]-1] = true // before the newline
		set[lineStart[i]] = true   // after it
	}
	for _, tok := range Tokens(src) {
		if tok.Line < 1 || tok.Line > len(lineStart) {
			continue
		}
		off := lineStart[tok.Line-1]
		// Columns count runes.
		for col := 1; col < tok.Col && off < len(src); col++ {
			for off++; off < len(src) && src[off]&0xc0 == 0x80; off++ {
			}
		}
		set[off] = true
	}
	var res []int
	for off := range set {
		if off > 0 && off < len(src) && strings.TrimSpace(src[:off]) != "" {
			res = append(res, off)
		}
	}
	sort.Ints(res)
	return res
}

// continuation classifies what follows a prefix that already parses.
func continuation(rest string) string {
	sameLine, after, _ := strings.Cut(rest, "\n")
	if code := strings.TrimSpace(sameLine); code != "" && !strings.HasPrefix(code, "#") {
		return "rest of the same line"
	}
	for _, line := range strings.Split(after, "\n") {
		code := strings.TrimSpace(line)
		switch {
		case code == "" || strings.HasPrefix(code, "#"):
			continue
		case strings.HasPrefix(code, "else"):
			return "next line is else"
		case line[0] == ' ' || line[0] == '\t':
			return "next line is indented"
		case strings.ContainsRune("+-*/|&.?", rune(code[0])):
			return "next line starts with an operator"
		default:
			return "next line is a new statement"
		}
	}
	return "only blank or comment lines"
}

// fixingSuffix looks for a concatenation of at most depth fragments that makes
// src parse, shortest first.
func fixingSuffix(t *testing.T, src string, fragments []string, depth int, deadline time.Time) (string, bool) {
	t.Helper()
	level := []string{""}
	for range depth {
		var next []string
		for _, head := range level {
			if time.Now().After(deadline) {
				t.Fatalf("suffix search for %q ran out of time", src)
			}
			for _, f := range fragments {
				if parses(src + head + f) {
					return head + f, true
				}
				next = append(next, head+f)
			}
		}
		level = next
	}
	return "", false
}

// lineEndCuts judges the prefixes a line-based driver sees: each ends with a
// non-blank line, and more of the program follows.
func lineEndCuts(t *testing.T, programs []program) {
	t.Helper()
	total, timeouts, onlyComments := 0, 0, 0
	whole := map[Verdict]int{}
	invalid, early := map[string]int{}, map[string]int{}
	for _, prog := range programs {
		whole[J1(prog.src)]++
		end := 0
		for line := range strings.Lines(prog.src) {
			end += len(line)
			if strings.TrimSpace(line) == "" || strings.TrimSpace(prog.src[end:]) == "" {
				continue
			}
			prefix := prog.src[:end]
			_, errs, timedOut := ParseWithin(prefix, parseDeadline)
			if timedOut {
				timeouts++
				continue
			}
			total++
			if continuation("\n"+prog.src[end:]) == "only blank or comment lines" {
				onlyComments++
			}
			for name, v := range map[string]Verdict{"J1": J1(prefix), "J2": j2From(prefix, errs)} {
				switch v {
				case Invalid:
					invalid[name]++
				case Complete:
					early[name]++
				}
			}
		}
	}
	t.Logf("line-end prefixes: %d (only blank or comment lines follow: %d, timeouts: %d)", total, onlyComments, timeouts)
	t.Logf("J1 on whole programs: complete=%d incomplete=%d invalid=%d", whole[Complete], whole[Incomplete], whole[Invalid])
	for _, j := range []string{"J1", "J2"} {
		t.Logf("%s on line-end prefixes: invalid(wrong)=%d complete although more follows=%d", j, invalid[j], early[j])
	}
	equal(t, "line-end timeouts", timeouts, 0)
	equal(t, "line-end wrong rejections", []int{invalid["J1"], invalid["J2"]}, []int{0, 0})
	// gap: a line-based driver would run unfinished input.
	equal(t, "both judges accept some unfinished input", early["J1"] > 0 && early["J2"] > 0, true)
}

// E4: deciding whether input is complete.
func TestE4Completeness(t *testing.T) {
	programs, rejected := exampleAndDocPrograms(t)
	t.Logf("corpus: %d programs parse, %d blocks or files do not", len(programs), rejected)

	judges := []string{"J1", "J2"}
	verdicts := map[string]map[Verdict]int{"J1": {}, "J2": {}}
	firstWrong := map[string][]string{}
	follow := map[string]int{}
	total, parsedPrefixes, timeouts, sampled := 0, 0, 0, 0
	for _, prog := range programs {
		offsets := cuts(prog.src)
		stride := 1
		if !full && len(offsets) > 500 {
			stride = len(offsets)/500 + 1
			sampled++
		}
		for i := 0; i < len(offsets); i += stride {
			prefix := prog.src[:offsets[i]]
			_, errs, timedOut := ParseWithin(prefix, parseDeadline)
			if timedOut {
				timeouts++
				t.Logf("timeout: %s offset %d", prog.name, offsets[i])
				continue
			}
			total++
			if len(errs) == 0 {
				parsedPrefixes++
				follow[continuation(prog.src[offsets[i]:])]++
			}
			for _, j := range judges {
				v := j2From(prefix, errs)
				if j == "J1" {
					v = J1(prefix)
				}
				verdicts[j][v]++
				if v == Invalid && len(firstWrong[j]) < 6 {
					line := prefix[strings.LastIndexByte(strings.TrimRight(prefix, "\n"), '\n')+1:]
					first := ""
					if len(errs) > 0 {
						first = errs[0]
					}
					firstWrong[j] = append(firstWrong[j], strconv.Quote(line)+" "+first)
				}
			}
		}
	}
	t.Logf("fixable prefixes: %d (sampled programs: %d, timeouts: %d)", total, sampled, timeouts)
	t.Logf("(c) parse without error although more follows: %d %v", parsedPrefixes, follow)
	for _, j := range judges {
		t.Logf("%s on fixable prefixes: complete=%d incomplete=%d invalid(wrong)=%d", j,
			verdicts[j][Complete], verdicts[j][Incomplete], verdicts[j][Invalid])
		for _, w := range firstWrong[j] {
			t.Logf("  %s wrong: %s", j, w)
		}
	}
	equal(t, "timeouts", timeouts, 0)
	if total < 1000 || parsedPrefixes == 0 {
		t.Error("corpus too small to mean anything")
	}
	// gap: neither judge is exact.
	equal(t, "J1 rejects some fixable prefix", verdicts["J1"][Invalid] > 0, true)
	equal(t, "J2 rejects some fixable prefix", verdicts["J2"][Invalid] > 0, true)

	lineEndCuts(t, programs)

	// Errors that no appended text removes, as far as the tried suffixes show.
	data, err := os.ReadFile("testdata/invalid.txt")
	if err != nil {
		t.Fatal(err)
	}
	suffixes := []string{"", "\n", "1", " 1", " x", ")", "]", "}", ":", "\"", "'", "/", " = 1", "\n1\n", "\n    1\n",
		":\n    1\n", "):\n    1\n", "\n)\n", "\n]\n", "\n}\n", "\n;;\n", " +;", " -;", "\\\n1"}
	suffixes = append(suffixes, "x", "=1", "(", "[", "{")
	// The default search joins up to two fragments, the full run up to three.
	fragments := 2
	if full {
		fragments = 3
	}
	searchDeadline := time.Now().Add(3 * time.Minute)
	var unfixable []string
	for _, src := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n---\n") {
		if s, found := fixingSuffix(t, src, suffixes, fragments, searchDeadline); found {
			t.Errorf("%q parses with suffix %q: not an unfixable input", src, s)
			continue
		}
		unfixable = append(unfixable, src)
	}
	t.Logf("unfixable inputs: %d", len(unfixable))
	if len(unfixable) < 20 {
		t.Errorf("only %d unfixable inputs", len(unfixable))
	}
	for _, j := range []func(string) Verdict{J1, J2} {
		var waits []string
		for _, src := range unfixable {
			// As typed, and with the newline a line-based driver appends.
			for _, in := range []string{src, src + "\n"} {
				v := j(in)
				if v == Complete {
					t.Errorf("%q judged complete", in)
				}
				if v == Incomplete {
					waits = append(waits, strconv.Quote(in))
				}
			}
		}
		t.Logf("waits forever on %d of %d: %v", len(waits), 2*len(unfixable), waits)
	}

	// (d) Headers with nothing after the colon that parse with an empty body.
	var empty []string
	for _, src := range []string{
		"def f():", "def f(x: Int) -> Int:", "if true:", "if true:\n    1\nelse:", "for true:", "for:",
		"struct S:", "interface I:", "match 1:", "match 1:\n    case Int:", "l = ||:", "l = |x|:",
		"f() do |x|:", "x = f() else:", "x = f() else |e|:",
	} {
		if parses(src + "\n") {
			empty = append(empty, src)
		}
	}
	t.Logf("(d) accepted with an empty body: %q", empty)
	equal(t, "accepted empty def", J2("def f():\n"), Complete)
}
