package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"les/pkg/lexer"
	"les/pkg/parser"
	"les/pkg/types"
)

func runPhase2Code(t *testing.T, code string) (string, error) {
	t.Helper()
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	inf := types.NewInferencer()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatalf("type error: %v", err)
	}
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetInferencer(inf)
	ev.SetOutput(&out)
	if _, err := ev.EvalProgram(prog); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func runPhase2CheckedCode(t *testing.T, code string) (string, error) {
	t.Helper()
	l := lexer.NewLexer(code)
	p := parser.NewParser(l)
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	inf := types.NewInferencer()
	inf.EnableTypeEvidence()
	if err := inf.InferProgram(prog); err != nil {
		t.Fatalf("type error: %v", err)
	}
	var out strings.Builder
	ev := NewEvaluator()
	ev.SetOutput(&out)
	if _, err := ev.EvalCheckedProgram(prog, inf); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func TestIOAndBufioPhase2(t *testing.T) {
	code := `
import io
import bufio

sr = io::NewStringReader("hello世界")
data = io::ReadAll(sr) else "err".Bytes()
print data.String(), "|"

br_mem = io::NewBytesReader("Aあ".Bytes())
br = bufio::Reader(br_mem)
b0 = br.ReadByte() else -1
(r0, w0) = (br.ReadRune() else ("?", 0))!
# EOF checks
eof_b = br.ReadByte() else -1
eof_r = br.ReadRune() else ("?", 0)
print b0, "|", r0, ":", w0, "|", eof_b == nil, "|", eof_r == nil, "|"

# Custom writer receiving io::Copy
struct CapWriter:
    buf: String
    def Write(self, b: Bytes) -> Int | Error:
        self.buf = self.buf + b.String()
        b.Len()
    def Flush(self) -> () | Error:
        ()

# bufio::Writer.WriteString and io::Copy
bw = bufio::Writer(io::Stdout)
wn = bw.WriteString("copied:") else -1
_ = bw.Flush()!
print wn, "|"

# Custom reader returning Error value propagated by io::ReadAll and bufio::Reader
struct ErrReader:
    def Read(self, n: Int) -> Bytes | Nil | Error:
        Error("boom-read")

e1 = io::ReadAll(ErrReader())!
ebr = bufio::Reader(ErrReader())
e2 = ebr.ReadByte()!
msg = ""
match e1:
    case Error:
        msg = e1.Message()
    case _:
        msg = ""
print (e1 is Error), "|", (e2 is Error), "|", msg
`
	out, err := runPhase2Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := "hello世界|65|あ:3|true|true|copied:7|true|true|boom-read"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}

	// Verify io::Copy with a real temp file writer
	dir := t.TempDir()
	dstPath := strings.ReplaceAll(filepath.Join(dir, "copy.txt"), `\`, `/`)
	copyCode := fmt.Sprintf(`
import io
import fs

f = fs::Create(%q) else |e|: return e
n = io::Copy(f, io::NewStringReader("stream-data")) else -1
_ = f.Close()!
txt = fs::ReadTextFile(%q) else "err"
print n, "|", txt
`, dstPath, dstPath)
	cOut, err := runPhase2Code(t, copyCode)
	if err != nil {
		t.Fatalf("copy runtime error: %v", err)
	}
	if cOut != "11|stream-data" {
		t.Fatalf("got %q, want %q", cOut, "11|stream-data")
	}
}

func TestOsFsAndPathModules(t *testing.T) {
	dir := t.TempDir()
	normDir := strings.ReplaceAll(dir, `\`, `/`)

	code := fmt.Sprintf(`
import os
import fs
import path

_ = os::Setenv("LES_P2_KEY", "hello_env")!
env_val = os::Getenv("LES_P2_KEY")!
_ = os::Unsetenv("LES_P2_KEY")!
env_after = os::Getenv("LES_P2_KEY")!
print env_val, "|", env_after == nil, "|", (os::TempDir()).Len() > 0, "|"
print (os::Getwd() else "").Len() > 0, "|"

sub = path::Join(%q, "nested", "dir")
_ = fs::MkdirAll(sub)!
fpath = path::Join(sub, "sample.yaml")
_ = fs::WriteFile(fpath, "k: v\n")!
print fs::Exists(fpath), "|", fs::ReadTextFile(fpath) else "err", "|"
print path::Base(fpath), "|", path::Ext(fpath), "|", path::IsAbs(fpath), "|"
print (path::Rel(%q, fpath) else "err").ReplaceAll("\\", "/"), "|"

info = fs::Stat(fpath)!
match info:
    case fs::FileInfo:
        print info.Name, ":", info.Size, ":", info.IsDir, "|"
    case _:
        print "badinfo|"

entries = fs::ReadDir(sub)!
match entries:
    case (fs::DirEntry, ...):
        print entries.Len(), ":", entries[0].Name, ":", entries[0].IsDir, "|"
    case _:
        print "err|"

_ = fs::Remove(fpath)!
print fs::Exists(fpath), "|"
_ = fs::RemoveAll(path::Join(%q, "nested"))!
print fs::Exists(sub)
`, normDir, normDir, normDir)

	out, err := runPhase2Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := "hello_env|true|true|true|true|k: v\n|sample.yaml|.yaml|true|nested/dir/sample.yaml|sample.yaml:5:false|1:sample.yaml:false|false|false"
	if out != want {
		t.Fatalf("got:\n%q\nwant:\n%q", out, want)
	}

	// Non-existent file returns Error value (not fatal runtime error)
	missingCode := fmt.Sprintf(`
import fs
print (fs::ReadFile(%q) is Error), "|", (fs::Open(%q) is Error), "|", (fs::Stat(%q) is Error)
`, filepath.Join(dir, "nope.txt"), filepath.Join(dir, "nope.txt"), filepath.Join(dir, "nope.txt"))
	mOut, err := runPhase2Code(t, missingCode)
	if err != nil {
		t.Fatalf("runtime error on missing file: %v", err)
	}
	if mOut != "true|true|true" {
		t.Fatalf("got %q, want true|true|true", mOut)
	}
}

func TestUnicodeAndJsonModules(t *testing.T) {
	code := `
import unicode
import json
import math

print unicode::IsSpace(32), "|", unicode::IsSpace(0x3000), "|", unicode::IsDigit(0x35), "|", unicode::IsHexDigit(0x66), "|", unicode::IsHexDigit(0x67), "|"
print unicode::IsLetter(0x3042), "|", unicode::IsUpper(0x41), "|", unicode::IsLower(0x61), "|", unicode::IsControl(0x0A), "|", unicode::IsValidRune(0xD800), "|"
print unicode::ToLower(0x41), "|", unicode::ToUpper(0x61), "|", unicode::IsASCIIDigit(0x39), "|", unicode::IsASCIIDigit(0xFF19), "|"

raw = "{\"arr\":[1,2.5,true,null,\"hi\"],\"big\":123456789012345678901234567890,\"lt\":\"a<b&c\"}"
parsed = json::Parse(raw)!
print (parsed is Error), "|"
print json::Stringify(parsed) else "err", "|"
print json::Stringify({"a": 1}, 2) else "err", "|"

# Invalid JSON / trailing tokens / non-finite float / non-string key / infinite tuple
print json::Parse("{bad") is Error, "|", json::Parse("1 2") is Error, "|", json::Parse("") is Error, "|"
print json::Stringify(math::NaN()) is Error, "|", json::Stringify(math::Inf(1)) is Error, "|"
print json::Stringify({1: "a"}) is Error, "|", json::Stringify((1, ...)) is Error
`
	out, err := runPhase2Code(t, code)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	want := "true|true|true|true|false|true|true|true|true|false|97|65|true|false|false|{\"arr\":[1,2.5,true,null,\"hi\"],\"big\":123456789012345678901234567890,\"lt\":\"a<b&c\"}|{\n  \"a\": 1\n}|true|true|true|true|true|true|true"
	if out != want {
		t.Fatalf("got:\n%q\nwant:\n%q", out, want)
	}

	// Verify Int vs Float preservation in json::Parse
	numCode := `
import json
iv = json::Parse("42")!
fv = json::Parse("42.0")!
print (iv is Int), "|", (fv is Float), "|", (iv == 42)
`
	nOut, err := runPhase2Code(t, numCode)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if nOut != "true|true|true" {
		t.Fatalf("got %q, want true|true|true", nOut)
	}
}

func TestPhase2ReviewFixesAndCoverage(t *testing.T) {
	// 1. bufio::Writer error handled as Error value must not crash on program exit
	bwErrCode := `
import bufio
struct ErrWriter:
    def Write(self, b: Bytes) -> Int | Error:
        Error("boom-write")
    def Flush(self) -> () | Error:
        ()
bw = bufio::Writer(ErrWriter())
_ = bw.WriteString("hello")!
e = bw.Flush()!
print (e is Error)
`
	if out, err := runPhase2Code(t, bwErrCode); err != nil || out != "true" {
		t.Fatalf("bufio::Writer handled error failed: out=%q err=%v", out, err)
	}

	// 2. io::Copy propagates custom writer Error value
	copyErrCode := `
import io
struct ErrWriter:
    def Write(self, b: Bytes) -> Int | Error:
        Error("copy-boom")
    def Flush(self) -> () | Error:
        ()
res = io::Copy(ErrWriter(), io::NewStringReader("data"))!
msg = ""
match res:
    case Error:
        msg = res.Message()
    case _:
        msg = "bad"
print (res is Error), "|", msg
`
	if out, err := runPhase2Code(t, copyErrCode); err != nil || out != "true|copy-boom" {
		t.Fatalf("io::Copy error writer failed: out=%q err=%v", out, err)
	}

	// 3. fs::FileInfo/DirEntry Show & Type, fs::File closed checks, ReadTextFile invalid UTF-8, bufio::Writer(fs::Create)
	dir := t.TempDir()
	normDir := strings.ReplaceAll(dir, `\`, `/`)
	badUTF8Path := filepath.Join(dir, "bad.bin")
	if err := os.WriteFile(badUTF8Path, []byte{0xFF, 0xFE}, 0o644); err != nil {
		t.Fatal(err)
	}
	normBad := strings.ReplaceAll(badUTF8Path, `\`, `/`)
	bufFile := strings.ReplaceAll(filepath.Join(dir, "buffered.txt"), `\`, `/`)

	fsCode := fmt.Sprintf(`
import fs
import bufio
import io
import json

f = fs::Create(%q) else |e|: return e
bw = bufio::Writer(f)
bw_n = bw.WriteString("buf-data")!
bw_f = bw.Flush()!
f_c = f.Close()!
(bw_n, bw_f, f_c)
print (f.Read(0) is Error), "|", (f.Read(1) is Error), "|", (f.Write("x".Bytes()) is Error), "|", (f.Flush() is Error), "|", (f.Close() is Error), "|"
print (fs::ReadTextFile(%q) is Error), "|", (fs::ReadTextFile(%q) else "err"), "|"

info = fs::Stat(%q)!
match info:
    case fs::FileInfo:
        print (info is Show), "|", info.Type(), "|", info.Inspect().Contains("buffered.txt"), "|"
    case _:
        print "badinfo|"

entries = fs::ReadDir(%q)!
match entries:
    case (fs::DirEntry, ...):
        print (entries[0] is Show), "|", entries[0].Type(), "|", entries[0].Inspect().Contains("DirEntry"), "|"
    case _:
        print "baddir|"

print (json::Stringify({"a": 1}, "abc") is Error), "|", (json::Stringify({"a": 1}, " ".Repeat(65)) is Error), "|", (json::Stringify({"a": 1}, "\t") is Error)
`, bufFile, normBad, bufFile, bufFile, normDir)
	if out, err := runPhase2CheckedCode(t, fsCode); err != nil {
		t.Fatalf("EvalCheckedProgram Phase 2 error: %v", err)
	} else {
		want := "true|true|true|true|true|true|buf-data|true|fs.FileInfo|true|true|fs.DirEntry|true|true|true|false"
		if out != want {
			t.Fatalf("got:\n%s\nwant:\n%s", out, want)
		}
	}

	// 4. os::Chdir with working directory restore
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	chdirCode := fmt.Sprintf(`
import os
_ = os::Chdir(%q)!
wd = os::Getwd() else ""
print wd.Len() > 0
`, normDir)
	if out, err := runPhase2Code(t, chdirCode); err != nil || out != "true" {
		t.Fatalf("os::Chdir test failed: out=%q err=%v", out, err)
	}
	_ = os.Chdir(origWD)

	// 5. Remaining unicode predicates, ToTitle, and out-of-range code points
	uniCode := `
import unicode
print unicode::IsNumber(0x2160), "|", unicode::IsTitle(0x01C5), "|", unicode::IsPrint(0x41), "|", unicode::IsPunct(0x2E), "|", unicode::IsSymbol(0x2B), "|", unicode::IsMark(0x0301), "|"
print unicode::ToTitle(0x61), "|", unicode::IsSpace(-1), "|", unicode::IsSpace(0x110000), "|", unicode::ToLower(-5), "|", unicode::ToUpper(0x110000)
`
	if out, err := runPhase2Code(t, uniCode); err != nil {
		t.Fatalf("unicode extra test failed: %v", err)
	} else {
		want := "true|true|true|true|true|true|65|false|false|-5|1114112"
		if out != want {
			t.Fatalf("got %q, want %q", out, want)
		}
	}
}
