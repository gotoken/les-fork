package types

import (
	"testing"
)

func TestRuntimePhase2TypeInferenceValid(t *testing.T) {
	code := `
import io
import bufio
import os
import fs
import path
import unicode
import json

# io helpers and Error-returning interfaces
sr: io::Reader = io::NewStringReader("hello\n")
br_mem: io::Reader = io::NewBytesReader("world".Bytes())
all: Bytes | Error = io::ReadAll(sr)

# bufio ReadByte / ReadRune / WriteString
bfr = bufio::Reader(br_mem)
ch_b: Int | Nil | Error = bfr.ReadByte()
ch_r: (String, Int) | Nil | Error = bfr.ReadRune()
bfw = bufio::Writer(Stdout)
wn: Int | Error = bfw.WriteString("ok")

# os extensions
wd: String | Error = os::Getwd()
td: String = os::TempDir()
se: () | Error = os::Setenv("LES_TEST_ENV", "1")
ue: () | Error = os::Unsetenv("LES_TEST_ENV")
cd: () | Error = os::Chdir(".")

# fs module and File satisfying io::ReadCloser / io::WriteCloser
def use_fs(p: String) -> () | Error:
    f = fs::Open(p) else |e|: return e
    rc: io::ReadCloser = f
    wc: io::WriteCloser = f
    rd = rc.Read(16)
    fl = wc.Flush()
    fn = f.Name()
    cl = f.Close()
    data: Bytes | Error = fs::ReadFile(p)
    txt: String | Error = fs::ReadTextFile(p)
    info: fs::FileInfo | Error = fs::Stat(p)
    entries: (fs::DirEntry, ...) | Error = fs::ReadDir(".")
    ex: Bool = fs::Exists(p)
    (rd, fl, fn, cl, data, txt, info, entries, ex)
    ()

# path module
sep: String = path::Sep
joined: String = path::Join("a", "b", "c.txt")
base: String = path::Base(joined)
dir: String = path::Dir(joined)
ext: String = path::Ext(joined)
clean: String = path::Clean(joined)
is_abs: Bool = path::IsAbs(joined)
(sdir, sfile) = path::Split(joined)
abs_p: String | Error = path::Abs(joined)
rel_p: String | Error = path::Rel("a", joined)

# unicode module
u_ok: Bool = unicode::IsSpace(32) && unicode::IsHexDigit(65) && unicode::IsASCIIDigit(48) && unicode::IsValidRune(65)
u_low: Int = unicode::ToLower(65)
u_up: Int = unicode::ToUpper(97)
u_ti: Int = unicode::ToTitle(97)

# json module
parsed = json::Parse("{\"a\":1}")
j1: String | Error = json::Stringify({"a": 1})
j2: String | Error = json::Stringify({"a": 1}, 2)
j3: String | Error = json::Stringify({"a": 1}, "\t")
keep = (all, ch_b, ch_r, wn, wd, td, se, ue, cd, sep, base, dir, ext, clean, is_abs, sdir, sfile, abs_p, rel_p, u_ok, u_low, u_up, u_ti, parsed, j1, j2, j3)
keep
`
	inf, err := inferStrictCheck(t, code)
	if err != nil {
		t.Fatalf("unexpected Phase 2 type error: %v", err)
	}
	for _, w := range inf.Warnings() {
		t.Errorf("unexpected Phase 2 type warning: %s", w.String())
	}
}

func TestRuntimePhase2TypeErrors(t *testing.T) {
	badCases := []struct {
		name string
		code string
	}{
		{
			name: "io::ReadAll rejects non-Reader",
			code: `import io; _ = io::ReadAll("nope")`,
		},
		{
			name: "fs::WriteFile rejects Int payload",
			code: `import fs; _ = fs::WriteFile("a.txt", 123)`,
		},
		{
			name: "path::Join rejects non-String arg",
			code: `import path; _ = path::Join("a", 123)`,
		},
		{
			name: "unicode::IsSpace rejects String",
			code: `import unicode; _ = unicode::IsSpace(" ")`,
		},
		{
			name: "json::Stringify rejects Bool indent",
			code: `import json; _ = json::Stringify({"a": 1}, true)`,
		},
		{
			name: "io::Stdin.Read returns Error union (not plain Bytes | Nil)",
			code: `import io; r: Bytes | Nil = io::Stdin.Read(4)`,
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := inferStrictCheck(t, tc.code); err == nil {
				t.Fatalf("expected type error for %s, got nil", tc.name)
			}
		})
	}
}
