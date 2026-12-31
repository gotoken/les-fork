// Package zzrec appends one JSON line per event to $LES_REC.
package zzrec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
)

var ids uint64

func ID() uint64 { return atomic.AddUint64(&ids, 1) }

func Event(kind string, kv map[string]any) {
	dir := os.Getenv("LES_REC")
	if dir == "" {
		return
	}
	kv["ev"], kv["pid"], kv["seq"] = kind, os.Getpid(), ID()
	pc := make([]uintptr, 64)
	fr := runtime.CallersFrames(pc[:runtime.Callers(2, pc)])
	for {
		f, more := fr.Next()
		if strings.HasSuffix(f.File, "_test.go") {
			kv["test"], kv["file"], kv["line"] = f.Function, filepath.Base(filepath.Dir(f.File))+"/"+filepath.Base(f.File), f.Line
			if !strings.Contains(kv["test"].(string), "func") || kv["top"] != nil {
				break
			}
			kv["top"] = true
		}
		if !more {
			break
		}
	}
	delete(kv, "top")
	b, _ := json.Marshal(kv)
	h, err := os.OpenFile(dir, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	h.Write(append(b, '\n'))
	h.Close()
}
