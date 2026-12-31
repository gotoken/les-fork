// f2check decides, on the current AST, whether a program would be accepted by the
// two proposed import rules (a: top level only, b: leading imports only).
// It never evaluates anything. It is a throw-away model of the design, not an implementation.
//
// usage: f2check [-names tail|both] main.les...      (files and the modules they import)
//
//	f2check -corpus runtime.jsonl               (recorded inputs, one file each, names by path text)
//	f2check -session a.les b.les ...            (inputs of one session = one virtual file)
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"

	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/parser"
	"les/zz/impscan"
)

var names = flag.String("names", "current", "names of an import without as. current: the path if it is an identifier, and the module's own name (declared, else last path element); tail: the last path element only")
var corpus = flag.String("corpus", "", "runtime.jsonl")
var pathIDs = flag.Bool("pathids", false, "custom loader: a module is identified by its path string and always found")
var hostMod = flag.Bool("host", false, "a module named host is registered from Go")
var session = flag.Bool("session", false, "treat the arguments as inputs of one session")

var builtin = map[string]bool{"io": true, "bufio": true, "time": true, "rand": true, "os": true, "fs": true, "path": true, "term": true, "signal": true, "strings": true, "bytes": true, "math": true, "unicode": true, "json": true}
var ident = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var qual = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)::`)

type bind struct {
	id, path, file string
	line, col, idx int
}
type table struct {
	names    map[string]bind
	declared map[string]bind // declared name of an unaliased import -> import
	pre      map[string]bind // first use of a predeclared (built-in) name that no import had bound
	n        int
}
type diag struct{ rule, msg string }

func newTable() *table {
	return &table{names: map[string]bind{}, declared: map[string]bind{}, pre: map[string]bind{}}
}

func parse(file string, src string) (*ast.Program, []string) {
	p := parser.NewParser(lexer.NewLexer(src))
	p.SetFilename(file)
	pr := p.ParseProgram()
	return pr, p.Errors()
}

// resolve is the same search order as the two file loaders.
func resolve(base, path string) (id, file string) {
	if builtin[path] {
		return "builtin:" + path, ""
	}
	if *pathIDs {
		return "path:" + path, ""
	}
	for _, c := range []string{path + ".les", filepath.Join(path, "module.les"), filepath.Join(path, "main.les")} {
		f := filepath.Join(base, c)
		if _, err := os.Stat(f); err == nil {
			abs, _ := filepath.Abs(f)
			if r, err := filepath.EvalSymlinks(abs); err == nil {
				abs = r
			}
			return abs, f
		}
	}
	return "", ""
}

func introduced(s *ast.ImportStmt) (string, bool) {
	if s.Alias != s.Path {
		return s.Alias, true
	}
	t := filepath.Base(s.Path)
	return t, ident.MatchString(t)
}

type checker struct {
	base          string
	b             bool
	seen, loading map[string]bool
	out           []diag
}

func (c *checker) add(rule, f string, a ...any) {
	c.out = append(c.out, diag{rule, fmt.Sprintf(f, a...)})
}

func (c *checker) file(prog *ast.Program, t *table) {
	fn := filepath.Base(prog.Filename)
	first := ""
	base := t.n
	// pass 1: positions and names
	uses := map[int][]string{}
	for i, st := range prog.Body {
		if _, ok := st.(*ast.ImportStmt); !ok {
			uses[i] = refs(st)
		}
	}
	for i, st := range prog.Body {
		idx := base + i
		if imp, ok := st.(*ast.ImportStmt); ok {
			if c.b && first != "" {
				c.add("position", "%s:%d: import must come before other statements (first statement at line %s) at col %d", fn, imp.Position.Line, first, imp.Position.Col)
			}
			id, file := resolve(c.base, imp.Path)
			if id == "" {
				c.add("missing", "%s:%d: module file not found: '%s'", fn, imp.Position.Line, imp.Path)
				continue // a failed import introduces nothing
			}
			if c.loading[id] {
				c.add("cycle", "%s:%d: circular import of '%s'", fn, imp.Position.Line, imp.Path)
				continue
			}
			nb := bind{id, imp.Path, fn, imp.Position.Line, imp.Position.Col, idx}
			list := []string{}
			n, ok := introduced(imp)
			own := *names == "current" && imp.Alias == imp.Path // replaced below if the file declares a name
			if ok && !own {
				list = append(list, n)
			} else if own && ident.MatchString(imp.Path) {
				list = append(list, imp.Path)
			}
			declared := ""
			if file != "" {
				b, _ := os.ReadFile(file)
				mp, errs := parse(file, string(b))
				d := mp.ModuleName
				if d != "" && imp.Alias == imp.Path && d != filepath.Base(imp.Path) {
					if *names == "current" {
						declared = d
					} else {
						t.declared[d] = nb
					}
				}
				if !c.seen[id] && len(errs) == 0 {
					c.seen[id], c.loading[id] = true, true
					c.file(mp, newTable())
					delete(c.loading, id)
				}
			}
			if own {
				if declared == "" && ok {
					declared = n
				}
				if declared != "" && declared != imp.Path {
					list = append(list, declared)
				}
			}
			for _, n := range list {
				if u, ok := t.pre[n]; ok && u.id != nb.id {
					c.add("conflict", "%s:%d: name '%s' was already used for the built-in module at %s:%d; use 'as' to give '%s' another name at col %d", fn, nb.line, n, u.file, u.line, nb.path, nb.col)
					continue
				}
				if o, ok := t.names[n]; ok {
					if o.id != nb.id {
						c.add("conflict", "%s:%d: name '%s' already refers to module '%s' imported at %s:%d; use 'as' to give '%s' another name at col %d", fn, nb.line, n, o.path, o.file, o.line, nb.path, nb.col)
					}
					continue
				}
				t.names[n] = nb
			}
			continue
		}
		for _, n := range uses[i] {
			_, bound := t.names[n]
			if _, seen := t.pre[n]; !bound && !seen && builtin[n] {
				t.pre[n] = bind{id: "builtin:" + n, file: fn, line: st.Pos().Line}
			}
		}
		if _, ok := st.(*ast.ModuleDecl); !ok && first == "" {
			first = fmt.Sprint(st.Pos().Line)
		}
		impscan.Walk(reflect.ValueOf(st), nil, func(n any, stack []string) {
			if imp, ok := n.(*ast.ImportStmt); ok {
				c.add("block", "%s:%d: import must be at the top level of a file (inside %s) at col %d", fn, imp.Position.Line, stack[len(stack)-1], imp.Position.Col)
			}
		})
	}
	// pass 2: references
	for i, st := range prog.Body {
		if _, ok := st.(*ast.ImportStmt); ok {
			continue
		}
		done := map[string]bool{}
		for _, n := range uses[i] {
			if done[n] {
				continue
			}
			done[n] = true
			b, ok := t.names[n]
			switch {
			case ok && b.idx > base+i && !builtin[n]:
				c.add("early", "%s:%d: '%s' is used before its import at line %d", fn, st.Pos().Line, n, b.line)
			case !ok && t.declared[n].path != "":
				c.add("declared", "%s:%d: module '%s' is not a name in this file; '%s' declares it, write import \"%s\" as %s", fn, st.Pos().Line, n, t.declared[n].path, t.declared[n].path, n)
			case !ok && !builtin[n]:
				c.add("unknown", "%s:%d: module '%s' not found or not imported", fn, st.Pos().Line, n)
			}
		}
	}
	t.n += len(prog.Body)
}

// refs lists every module name written in st: m::X expressions and type names kept as strings.
func refs(st ast.Stmt) []string {
	var out []string
	var w func(v reflect.Value)
	w = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface, reflect.Ptr:
			if v.IsNil() {
				return
			}
			if m, ok := v.Interface().(*ast.ModuleAccessExpr); ok {
				out = append(out, m.Module)
				return
			}
			switch v.Interface().(type) {
			case *ast.StringLit, *ast.RegexLit:
				return
			}
			w(v.Elem())
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).IsExported() {
					w(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				w(v.Index(i))
			}
		case reflect.String:
			for _, m := range qual.FindAllStringSubmatch(v.String(), -1) {
				out = append(out, m[1])
			}
		}
	}
	w(reflect.ValueOf(st))
	return out
}

func show(label string, c *checker) {
	if len(c.out) == 0 {
		fmt.Printf("  %s: accept\n", label)
		return
	}
	for _, d := range c.out {
		fmt.Printf("  %s: %-8s %s\n", label, d.rule, d.msg)
	}
}

func main() {
	flag.Parse()
	if *hostMod {
		builtin["host"] = true
	}
	if *corpus != "" {
		runCorpus()
		return
	}
	if *session {
		for _, b := range []bool{false, true} {
			c := &checker{base: filepath.Dir(flag.Arg(0)), b: b, seen: map[string]bool{}, loading: map[string]bool{}}
			t := newTable()
			for _, f := range flag.Args() {
				s, _ := os.ReadFile(f)
				p, _ := parse(f, string(s))
				c.file(p, t)
			}
			show(map[bool]string{false: "a", true: "b"}[b]+"(leading per input)", c)
		}
		return
	}
	for _, f := range flag.Args() {
		s, _ := os.ReadFile(f)
		p, errs := parse(f, string(s))
		fmt.Println(f)
		if len(errs) > 0 {
			fmt.Println("  syntax error", errs[0])
			continue
		}
		for _, b := range []bool{false, true} {
			c := &checker{base: filepath.Dir(f), b: b, seen: map[string]bool{}, loading: map[string]bool{}}
			c.file(p, newTable())
			show(map[bool]string{false: "a", true: "b"}[b], c)
		}
	}
}

func runCorpus() {
	*pathIDs = true
	f, _ := os.Open(*corpus)
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 1<<20), 1<<28)
	seen := map[string]bool{}
	count := map[string]int{}
	for s.Scan() {
		var m map[string]any
		json.Unmarshal(s.Bytes(), &m)
		src, _ := m["src"].(string)
		if m["ev"] != "parse" || seen[src] || m["errs"].(float64) > 0 {
			continue
		}
		seen[src] = true
		p, _ := parse("input", src)
		count["inputs"]++
		for _, b := range []bool{false, true} {
			c := &checker{base: "/nonexistent", b: b, seen: map[string]bool{}, loading: map[string]bool{}}
			c.file(p, newTable())
			bad := false
			for _, d := range c.out {
				if d.rule != "missing" && d.rule != "unknown" {
					bad = true
					fmt.Println(map[bool]string{false: "a", true: "b"}[b], m["file"], m["line"], d.rule, d.msg)
				}
				if d.rule == "unknown" && !b {
					fmt.Println("unknown-name", m["file"], m["line"], d.msg)
				}
			}
			if bad {
				count[map[bool]string{false: "a rejected", true: "b rejected"}[b]]++
			}
		}
	}
	fmt.Println(count)
}
