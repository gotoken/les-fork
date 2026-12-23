package main

import (
	"fmt"

	"les/pkg/analysis"
)

func main() {
	s, _ := analysis.Analyze(analysis.Input{URI: "/opaque/uri/x.les", Source: "import strings\nstruct A:\n    x: Int\nprint A(1).x\n"}, analysis.All())
	for _, d := range s.Diagnostics() {
		fmt.Println(d.Message)
	}
	fmt.Println(s.Status())
	s, _ = analysis.Analyze(analysis.Input{Source: "x = \"abc\ny = 1\n"}, analysis.All())
	fmt.Println(s.Status(), len(s.Diagnostics()))
}
