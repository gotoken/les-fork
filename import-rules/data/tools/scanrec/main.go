// scanrec: classify the inputs the parser received while the test suite ran.
// usage: scanrec runtime-events.jsonl > runtime.jsonl
package main

import (
	"bufio"
	"encoding/json"
	"os"

	"les/zz/impscan"
)

func main() {
	f, _ := os.Open(os.Args[1])
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 1<<20), 1<<28)
	enc := json.NewEncoder(os.Stdout)
	for s.Scan() {
		var m map[string]any
		if err := json.Unmarshal(s.Bytes(), &m); err != nil {
			panic(err)
		}
		if m["ev"] == "parse" {
			imps, _, _ := impscan.Classify(m["src"].(string))
			m["imports"] = imps
		}
		enc.Encode(m)
	}
}
