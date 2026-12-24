//go:build dkstats

package eval

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"
)

const dictStatsOn = true

func makeKeyCounted(v Value) (dictKey, error) {
	v = Force(v) // evaluation of the key expression is not key building
	start := time.Now()
	k, err := makeKeyInMode(v)
	dictStats.keyTime += time.Since(start)
	dictStats.keys++
	if err != nil {
		return k, err
	}
	length, retained := float64(len(k.Key)), len(k.Key)
	text := strconv.Itoa(len(k.Key))
	if k.node != nil {
		length, _ = k.node.length().Float64()
		text = k.node.lengthString()
		retained = 0
		seen := map[*keyNode]bool{}
		var walk func(*keyNode)
		walk = func(n *keyNode) {
			if seen[n] {
				return
			}
			seen[n] = true
			for _, p := range n.parts {
				retained += len(p.raw)
				if p.node != nil {
					walk(p.node)
				}
			}
		}
		walk(k.node)
	}
	if length > dictStats.maxKeyLen {
		dictStats.maxKeyLen, dictStats.maxKey = length, text
	}
	dictStats.maxRetained = max(dictStats.maxRetained, retained)
	return k, nil
}

// ReportDictStats writes the counters to stderr. keep stays reachable while
// the live heap is measured.
func ReportDictStats(keep ...any) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	total := m.TotalAlloc
	runtime.GC()
	runtime.ReadMemStats(&m)
	s := &dictStats
	maxKey := s.maxKey
	if maxKey == "" {
		maxKey = "0"
	}
	fmt.Fprintf(os.Stderr, "DKSTATS keys=%d keyNs=%d lookups=%d lookupNs=%d sets=%d setNs=%d visits=%d memoHits=%d maxKey=%s maxRetained=%d totalAlloc=%d heapAfterGC=%d\n",
		s.keys, s.keyTime, s.lookups, s.lookupTime, s.sets, s.setTime, s.visits, s.memoHits, maxKey, s.maxRetained, total, m.HeapAlloc)
	runtime.KeepAlive(keep)
}
