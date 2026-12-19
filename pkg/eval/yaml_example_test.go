package eval

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func evalYAMLScript(t *testing.T, script string, checked bool) string {
	t.Helper()

	yamlDir, err := filepath.Abs(filepath.Join("..", "..", "examples", "yaml"))
	if err != nil {
		t.Fatalf("resolve examples/yaml dir: %v", err)
	}

	l := lexer.NewLexer(script)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors:\n%s", strings.Join(errs, "\n"))
	}

	var out bytes.Buffer
	ev := NewEvaluator()
	ev.SetOutput(&out)
	ev.SetFileModuleLoader(NewFileModuleLoader(yamlDir))

	if checked {
		inf := types.NewInferencer()
		inf.EnableTypeEvidence()
		tl := types.NewFileModuleLoader(yamlDir)
		inf.SetModuleLoader(tl.Load)
		if err := inf.InferProgram(prog); err != nil {
			t.Fatalf("type error: %v", err)
		}
		if warns := inf.Warnings(); len(warns) > 0 {
			var wmsgs []string
			for _, w := range warns {
				wmsgs = append(wmsgs, w.String())
			}
			t.Fatalf("type warnings:\n%s", strings.Join(wmsgs, "\n"))
		}
		if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
			t.Fatalf("checked eval error: %v\noutput so far:\n%s", err, out.String())
		}
	} else {
		if _, err := ev.EvalProgram(prog); err != nil {
			t.Fatalf("eval error: %v\noutput so far:\n%s", err, out.String())
		}
	}
	return out.String()
}

func assertYAMLBothModes(t *testing.T, name string, script string, expected string) {
	t.Helper()
	t.Run(name+"/eval", func(t *testing.T) {
		got := evalYAMLScript(t, script, false)
		if got != expected {
			t.Fatalf("eval mismatch:\n got: %q\nwant: %q", got, expected)
		}
	})
	t.Run(name+"/checked", func(t *testing.T) {
		got := evalYAMLScript(t, script, true)
		if got != expected {
			t.Fatalf("checked mismatch:\n got: %q\nwant: %q", got, expected)
		}
	})
}

func TestYAML122CoreScalars(t *testing.T) {
	script := `
import yaml
import math

def must(src: String) -> Nil | Bool | Int | Float | String | (...) | {...}:
    v = yaml::Parse(src) else |err|:
        print "ERR:", err.Message(), "\n"
        exit(1)
    v

# Nulls
print must("") is Nil, "|"
print must("   # just comment\n") is Nil, "|"
print must("~") is Nil, "|"
print must("null") is Nil, "|"
print must("Null") is Nil, "|"
print must("NULL") is Nil, "|"
print must("NullValue"), "|"

# Booleans (YAML 1.2.2 Core Schema: only true/false variants; yes/no stay String)
print must("true") == true, "|"
print must("True") == true, "|"
print must("TRUE") == true, "|"
print must("false") == false, "|"
print must("False") == false, "|"
print must("FALSE") == false, "|"
print must("yes") == "yes", "|"
print must("no") == "no", "|"
print must("on") == "on", "|"
print must("off") == "off", "|"

# Integers (decimal including leading zero, 0o octal, 0x hex, big int)
print must("0") == 0, "|"
print must("-42") == -42, "|"
print must("+17") == 17, "|"
print must("077") == 77, "|"
print must("0o755") == 493, "|"
print must("0xDEAD") == 57005, "|"
print must("123456789012345678901234567890") == 123456789012345678901234567890, "|"

# Floats, scientific notation, inf, nan, and non-matching tokens
print must("3.14") == 3.14, "|"
print must("-0.5") == -0.5, "|"
print must(".5") == 0.5, "|"
print must("5.") == 5.0, "|"
print must("1e5") == 100000.0, "|"
print must("1.5e-2") == 0.015, "|"
infPos = must(".inf")
infNeg = must("-.Inf")
nanVal = must(".NAN")
def isPosInf(v: Nil | Bool | Int | Float | String | (...) | {...}) -> Bool:
    if v is Float:
        math::IsInf(v, 1)
    else:
        false
def isNegInf(v: Nil | Bool | Int | Float | String | (...) | {...}) -> Bool:
    if v is Float:
        math::IsInf(v, -1)
    else:
        false
def isNaNVal(v: Nil | Bool | Int | Float | String | (...) | {...}) -> Bool:
    if v is Float:
        math::IsNaN(v)
    else:
        false
print isPosInf(infPos), "|"
print isNegInf(infNeg), "|"
print isNaNVal(nanVal), "|"
print must("Inf") == "Inf", "|"
print must("NaN") == "NaN", "|"
print must("1_000") == "1_000", "|"

# Plain strings with colons, hashes, dashes
print must("http://example.com:8080/a#frag"), "|"
print must("foo#bar # trailing comment"), "|"
print must("-not-a-seq"), "|"
print must("---not-a-doc"), "|"
`
	expected := strings.Repeat("true|", 6) + "NullValue|" +
		strings.Repeat("true|", 10) +
		strings.Repeat("true|", 7) +
		strings.Repeat("true|", 12) +
		"http://example.com:8080/a#frag|foo#bar|-not-a-seq|---not-a-doc|"
	assertYAMLBothModes(t, "CoreScalars", script, expected)
}

func TestYAML122QuotedAndBlockScalars(t *testing.T) {
	script := `
import yaml

def must(src: String) -> Nil | Bool | Int | Float | String | (...) | {...}:
    v = yaml::Parse(src) else |err|:
        print "ERR:", err.Message(), "\n"
        exit(1)
    v

# Double-quoted escapes
d1 = must("\"a\\nb\\tc\\\"\\\\\\/\\0\\x41\\u3042\\U0001F600\"")
print d1 == ("a\nb\tc\"\\/" + 0.Chr() + "A" + 0x3042.Chr() + 0x1F600.Chr()), "|"

# Double-quoted special escapes (\N, \_, \L, \P, \e, \ )
d2 = must("\"\\N\\_\\L\\P\\e\\ \"")
print d2 == (0x85.Chr() + 0xA0.Chr() + 0x2028.Chr() + 0x2029.Chr() + 27.Chr() + " "), "|"

# Double-quoted line folding and escaped newline
d3 = must("\"hello\n   world\n\n   next\\\n   joined\"")
print d3 == "hello world\nnextjoined", "|"

# Single-quoted escapes and folding
s1 = must("'it''s\n  fine\n\n  done'")
print s1 == "it's fine\ndone", "|"

# Literal block scalars: clip, strip, keep, explicit indent
bClip = must("|\n  a\n  b\n\n")
bStrip = must("|-\n  a\n  b\n\n")
bKeep = must("|+\n  a\n  b\n\n")
bExp = must("|2\n    indented\n  normal\n")
print bClip == "a\nb\n", "|"
print bStrip == "a\nb", "|"
print bKeep == "a\nb\n\n", "|"
print bExp == "  indented\nnormal\n", "|"

# Folded block scalars: >, >-, >+, more-indented preserved
f1 = must(">\n  a\n  b\n\n  c\n    more\n  d\n")
f2 = must(">-\n  hello\n  world\n")
print f1 == "a b\nc\n  more\nd\n", "|"
print f2 == "hello world", "|"
`
	expected := strings.Repeat("true|", 10)
	assertYAMLBothModes(t, "QuotedAndBlockScalars", script, expected)
}

func TestYAML122CollectionsAndComplexKeys(t *testing.T) {
	script := `
import yaml
import json

src = '
# Nested block mapping + indentless sequence + compact nested mapping
server:
  host: localhost
  ports:
  - 80
  - 443
  routes:
    - path: /api
      methods: [GET, POST,]
    - path: /health
      methods:
        - GET
flow_map: {a: 1, "b":2, c: [true, nil, null, ~], empty:,}
flow_seq_pairs: [x: 10, y: 20]
multiline_plain:
  first line
  second line

  paragraph two
'

doc = yaml::Parse(src) else |err|:
    print "ERR:", err.Message(), "\n"
    exit(1)

if doc is {...}:
    srv: Nil | Bool | Int | Float | String | (...) | {...} = doc["server"]
    if srv is {...}:
        print srv["host"], "|", srv["ports"] == (80, 443), "|"
        routes: Nil | Bool | Int | Float | String | (...) | {...} = srv["routes"]
        if routes is (...):
            print routes.Len(), "|"
            r0: Nil | Bool | Int | Float | String | (...) | {...} = routes[0]
            if r0 is {...}:
                print r0["path"], "|", r0["methods"] == ("GET", "POST"), "|"
    fm: Nil | Bool | Int | Float | String | (...) | {...} = doc["flow_map"]
    if fm is {...}:
        fc: Nil | Bool | Int | Float | String | (...) | {...} = fm["c"]
        cOk = false
        if fc is (...):
            cOk = fc == (true, "nil", nil, nil) && fc[1] is String && fc[2] is Nil
        print fm["a"], "|", fm["b"], "|", cOk, "|", fm["empty"] is Nil, "|"
    fsp: Nil | Bool | Int | Float | String | (...) | {...} = doc["flow_seq_pairs"]
    print fsp == ({"x": 10}, {"y": 20}), "|"
    print doc["multiline_plain"] == "first line second line\nparagraph two", "|"

# Explicit '?' complex keys (sequence key, int key, bool key, null key)
complexSrc = '
? [1, 2]
: pair_val
?
  - a
  - b
: block_seq_key
100: hundred
true: bool_key
~: null_key
'
cdoc = yaml::Parse(complexSrc) else |err|:
    print "ERR:", err.Message(), "\n"
    exit(1)
if cdoc is {...}:
    print cdoc[(1, 2)], "|"
    print cdoc[("a", "b")], "|"
    print cdoc[100], "|"
    print cdoc[true], "|"
    print cdoc[nil], "|"
`
	expected := `localhost|true|2|/api|true|1|2|true|true|true|true|pair_val|block_seq_key|hundred|bool_key|null_key|`
	assertYAMLBothModes(t, "CollectionsAndComplexKeys", script, expected)
}

func TestYAML122AnchorsAliasesTagsAndMultiDoc(t *testing.T) {
	script := `
import yaml

# Anchors, aliases, and explicit tags
src = '
%YAML 1.2
%TAG !e! tag:yaml.org,2002:
---
str_num: !!str 123
non_spec: ! 456
forced_int: !!int "42"
forced_float: !!float "3"
forced_bool: !!bool "TRUE"
forced_null: !!null "~"
verbatim: !<tag:yaml.org,2002:str> true
custom_handle: !e!int "99"
base: &cfg
  host: db.local
  port: 5432
replica: *cfg
list:
  - &item hello
  - *item
empty_anchor: &emp
ref_empty: *emp
'

doc = yaml::Parse(src) else |err|:
    print "ERR:", err.Message(), "\n"
    exit(1)

if doc is {...}:
    print (doc["str_num"] is String && doc["str_num"] == "123"), "|"
    print (doc["non_spec"] is String && doc["non_spec"] == "456"), "|"
    print (doc["forced_int"] is Int && doc["forced_int"] == 42), "|"
    print (doc["forced_float"] is Float && doc["forced_float"] == 3.0), "|"
    print (doc["forced_bool"] is Bool && doc["forced_bool"] == true), "|"
    print doc["forced_null"] is Nil, "|"
    print (doc["verbatim"] is String && doc["verbatim"] == "true"), "|"
    print (doc["custom_handle"] is Int && doc["custom_handle"] == 99), "|"
    print doc["replica"] == {"host": "db.local", "port": 5432}, "|"
    print doc["list"] == ("hello", "hello"), "|"
    print doc["empty_anchor"] is Nil, "|", doc["ref_empty"] is Nil, "|"

# Multi-document stream
multi = '
---
first: 1
...
---
- a
- b
---
# empty doc
--- "inline scalar"
...
bare_after_end: ok
'
docs = yaml::ParseAll(multi) else |err|:
    print "ERR:", err.Message(), "\n"
    exit(1)
print docs.Len(), "|"
print docs[0] == {"first": 1}, "|"
print docs[1] == ("a", "b"), "|"
print docs[2] is Nil, "|"
print docs[3] == "inline scalar", "|"
print docs[4] == {"bare_after_end": "ok"}, "|"

# Empty stream in ParseAll
emptyDocs = yaml::ParseAll("  # only comment\n") else |err|:
    print "ERR:", err.Message(), "\n"
    exit(1)
print emptyDocs.Len(), "|"
`
	expected := strings.Repeat("true|", 12) + "5|" + strings.Repeat("true|", 5) + "0|"
	assertYAMLBothModes(t, "AnchorsAliasesTagsAndMultiDoc", script, expected)
}

func TestYAML122BytesAndFileParsing(t *testing.T) {
	tmpDir := t.TempDir()
	yamlPath := filepath.Join(tmpDir, "config.yaml")
	content := []byte{0xEF, 0xBB, 0xBF} // UTF-8 BOM
	content = append(content, []byte("name: \"Les\"\ncount: 3\n")...)
	if err := os.WriteFile(yamlPath, content, 0o644); err != nil {
		t.Fatalf("write temp yaml file: %v", err)
	}
	escapedPath := strings.ReplaceAll(yamlPath, `\`, `\\`)

	script := `
import yaml
import bytes

# UTF-8 with BOM
b8 = bytes::Buffer()
b8.WriteByte(0xEF); b8.WriteByte(0xBB); b8.WriteByte(0xBF)
b8.WriteString("k: 1")
r8 = yaml::ParseBytes(b8.Bytes()) else |err|:
    print "ERR8:", err.Message(), "\n"
    exit(1)
print r8 == {"k": 1}, "|"

# UTF-16BE with BOM: "a: 2"
b16be = bytes::Buffer()
b16be.WriteByte(0xFE); b16be.WriteByte(0xFF)
b16be.WriteByte(0x00); b16be.WriteByte(97)
b16be.WriteByte(0x00); b16be.WriteByte(58)
b16be.WriteByte(0x00); b16be.WriteByte(32)
b16be.WriteByte(0x00); b16be.WriteByte(50)
r16be = yaml::ParseBytes(b16be.Bytes()) else |err|:
    print "ERR16BE:", err.Message(), "\n"
    exit(1)
print r16be == {"a": 2}, "|"

# UTF-16LE with BOM: "b: 3"
b16le = bytes::Buffer()
b16le.WriteByte(0xFF); b16le.WriteByte(0xFE)
b16le.WriteByte(98); b16le.WriteByte(0x00)
b16le.WriteByte(58); b16le.WriteByte(0x00)
b16le.WriteByte(32); b16le.WriteByte(0x00)
b16le.WriteByte(51); b16le.WriteByte(0x00)
r16le = yaml::ParseBytes(b16le.Bytes()) else |err|:
    print "ERR16LE:", err.Message(), "\n"
    exit(1)
print r16le == {"b": 3}, "|"

# UTF-32BE with BOM: "c: 4"
b32be = bytes::Buffer()
b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(0xFE); b32be.WriteByte(0xFF)
b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(99)
b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(58)
b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(32)
b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(0x00); b32be.WriteByte(52)
r32be = yaml::ParseBytes(b32be.Bytes()) else |err|:
    print "ERR32BE:", err.Message(), "\n"
    exit(1)
print r32be == {"c": 4}, "|"

# UTF-32LE with BOM: "d: 5"
b32le = bytes::Buffer()
b32le.WriteByte(0xFF); b32le.WriteByte(0xFE); b32le.WriteByte(0x00); b32le.WriteByte(0x00)
b32le.WriteByte(100); b32le.WriteByte(0x00); b32le.WriteByte(0x00); b32le.WriteByte(0x00)
b32le.WriteByte(58); b32le.WriteByte(0x00); b32le.WriteByte(0x00); b32le.WriteByte(0x00)
b32le.WriteByte(32); b32le.WriteByte(0x00); b32le.WriteByte(0x00); b32le.WriteByte(0x00)
b32le.WriteByte(53); b32le.WriteByte(0x00); b32le.WriteByte(0x00); b32le.WriteByte(0x00)
r32le = yaml::ParseBytes(b32le.Bytes()) else |err|:
    print "ERR32LE:", err.Message(), "\n"
    exit(1)
print r32le == {"d": 5}, "|"

# ParseFile with UTF-8 BOM file
rf = yaml::ParseFile("` + escapedPath + `") else |err|:
    print "ERRF:", err.Message(), "\n"
    exit(1)
print rf == {"name": "Les", "count": 3}, "|"

# Missing file returns Error
missing = yaml::ParseFile("` + escapedPath + `.missing")
print missing is Error, "|"
`
	expected := strings.Repeat("true|", 7)
	assertYAMLBothModes(t, "BytesAndFileParsing", script, expected)
}

func TestYAML122ErrorCases(t *testing.T) {
	script := `
import yaml

def isErr(src: String) -> Bool:
    r = yaml::Parse(src)
    r is Error

# Unterminated quotes & flow collections
print isErr("\"unterminated"), "|"
print isErr("'unterminated"), "|"
print isErr("[1, 2"), "|"
print isErr("{a: 1"), "|"
print isErr("[1, , 2]"), "|"

# Invalid escapes & surrogates
print isErr("\"\\q\""), "|"
print isErr("\"\\uD800\""), "|"
print isErr("\"\\xZZ\""), "|"

# Undefined alias & anchor on alias
print isErr("*missing"), "|"
print isErr("a: &x 1\nb: &y *x"), "|"

# Duplicate keys
print isErr("a: 1\na: 2"), "|"
print isErr("{a: 1, a: 2}"), "|"

# Tab in block indentation & bad indentation
print isErr("a:\n\tb: 1"), "|"
print isErr("a: 1\n  b: 2"), "|"

# Invalid tag coercion
print isErr("!!int \"not-an-int\""), "|"
print isErr("!!bool \"yes\""), "|"
print isErr("!!float \"Inf\""), "|"

# Multiple documents rejected by Parse
print isErr("---\n1\n---\n2"), "|"

# Directive without '---'
print isErr("%YAML 1.2\na: 1"), "|"

# Error includes line and col info
errRes = yaml::Parse("a: 1\nb: *nope")
if errRes is Error:
    msg = errRes.Message()
    print (msg.Contains("line 2") && msg.Contains("col")), "|"
else:
    print "false|"
`
	expected := strings.Repeat("true|", 20)
	assertYAMLBothModes(t, "ErrorCases", script, expected)
}

func TestYAMLDemoRunsCleanly(t *testing.T) {
	demoPath := filepath.Join("..", "..", "examples", "yaml", "demo.les")
	raw, err := os.ReadFile(demoPath)
	if err != nil {
		t.Fatalf("read demo.les: %v", err)
	}
	outEval := evalYAMLScript(t, string(raw), false)
	outChecked := evalYAMLScript(t, string(raw), true)
	if outEval != outChecked {
		t.Fatalf("demo eval vs checked mismatch:\neval:\n%s\nchecked:\n%s", outEval, outChecked)
	}
	if !strings.Contains(outEval, `"name": "les-yaml-demo"`) || !strings.Contains(outEval, `"octal": 493`) || !strings.Contains(outEval, `"hex": 57005`) {
		t.Fatalf("unexpected demo output:\n%s", outEval)
	}
}

func TestYAML122EdgeCasesAndStress(t *testing.T) {
	script := `
import yaml
import bytes
import strings

def must(src: String) -> Nil | Bool | Int | Float | String | (...) | {...}:
    v = yaml::Parse(src) else |err|:
        print "ERR:", err.Message(), "\n"
        exit(1)
    v

# 1. Unicode keys, values, anchors, and rune-based error column
uDoc = must("日本語: &あ こんにちは\n絵文字: 😀\n参照: *あ\n")
print uDoc == {"日本語": "こんにちは", "絵文字": "😀", "参照": "こんにちは"}, "|"

# 2. CRLF and standalone CR line endings
crlf = must("a: 1\r\nb: |\r\n  line1\r\n  line2\r\nc: \"hi\r\n  there\"\r\n")
print crlf == {"a": 1, "b": "line1\nline2\n", "c": "hi there"}, "|"
cr = must("x: 10\ry: 20\r")
print cr == {"x": 10, "y": 20}, "|"

# 3. Folded block scalar with blank line before more-indented line (YAML 1.2.2 §8.1.3)
fMore = must(">\n  a\n\n    more\n\n  b\n")
print fMore == "a\n\n  more\n\nb\n", "|"

# 4. Block scalar indicator orderings (|2- and |-2) and empty block scalar before next key
bOrd = must("a: |2-\n    x\nb: |-2\n    y\nc: |\nd: 4\n")
print bOrd == {"a": "  x", "b": "  y", "c": "", "d": 4}, "|"

# 5. Double-quoted escaped trailing space before newline fold
dqSp = must("\"a\\ \n  b\"")
print dqSp == "a  b", "|"

# 6. Compact nested sequences (- - - 1) and sequence-of-mappings with nested sequences
nested = must("- - - 1\n- a:\n    - 10\n    - 20\n  b: 30\n- c: 40\n")
print nested == (((1,),), {"a": (10, 20), "b": 30}, {"c": 40}), "|"

# 7. Flow implicit null values {a, b} and anchors inside flow collections
flowEdge = must("{a, b}")
print flowEdge == {"a": nil, "b": nil}, "|"
flowAnc = must("[&x 7, *x, {k: &y [1, 2], k2: *y}]")
print flowAnc == (7, 7, {"k": (1, 2), "k2": (1, 2)}), "|"

# 8. Anchor scoping across documents (anchor in doc 1 does NOT leak to doc 2)
leakErr = yaml::ParseAll("---\n&a 1\n---\n*a\n")
print leakErr is Error, "|"

# 9. Anchor redefinition within the same document
redef = must("- &a 1\n- *a\n- &a 2\n- *a\n")
print redef == (1, 1, 2, 2), "|"

# 10. Depth limit guard returns Error instead of stack overflow
deepSrc = "[".Repeat(80) + "]".Repeat(80)
deepRes = yaml::Parse(deepSrc)
print deepRes is Error, "|"

# 11. BOM-less UTF-16BE ("k: 9") and invalid UTF-8 bytes
b16 = bytes::Buffer()
b16.WriteByte(0x00); b16.WriteByte(107)
b16.WriteByte(0x00); b16.WriteByte(58)
b16.WriteByte(0x00); b16.WriteByte(32)
b16.WriteByte(0x00); b16.WriteByte(57)
r16 = yaml::ParseBytes(b16.Bytes()) else |err|:
    print "ERR16:", err.Message(), "\n"
    exit(1)
print r16 == {"k": 9}, "|"

badUtf8 = bytes::Buffer()
badUtf8.WriteByte(0xFF); badUtf8.WriteByte(0xFE); badUtf8.WriteByte(0xFF)
print yaml::ParseBytes(badUtf8.Bytes()) is Error, "|"

# 12. Large YAML document (200 mapping entries) to stress HAMT Dict + byte cursor
sb = strings::Builder()
i = 0
for i < 200:
    sb.WriteString("key_" + i.String() + ": " + (i * 2).String() + "\n")
    i = i + 1
bigSrc = sb.String() else |err|:
    print "ERRSB:", err.Message(), "\n"
    exit(1)
bigDoc = must(bigSrc)
if bigDoc is {...}:
    print (bigDoc.Len() == 200 && bigDoc["key_0"] == 0 && bigDoc["key_199"] == 398), "|"
else:
    print "false|"
`
	expected := strings.Repeat("true|", 15)
	assertYAMLBothModes(t, "EdgeCasesAndStress", script, expected)
}

func TestYAMLModuleZeroTypeWarnings(t *testing.T) {
	yamlPath, err := filepath.Abs(filepath.Join("..", "..", "examples", "yaml", "yaml.les"))
	if err != nil {
		t.Fatalf("resolve yaml.les: %v", err)
	}
	raw, err := os.ReadFile(yamlPath)
	if err != nil {
		t.Fatalf("read yaml.les: %v", err)
	}
	p := parser.NewParser(lexer.NewLexer(string(raw)))
	p.SetFilename(yamlPath)
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors in yaml.les:\n%s", strings.Join(errs, "\n"))
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatalf("type error in yaml.les: %v", err)
	}
	if warns := inf.Warnings(); len(warns) > 0 {
		var wmsgs []string
		for _, w := range warns {
			wmsgs = append(wmsgs, w.String())
		}
		t.Fatalf("type warnings in yaml.les:\n%s", strings.Join(wmsgs, "\n"))
	}
}
