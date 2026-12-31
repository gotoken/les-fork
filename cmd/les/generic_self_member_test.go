package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

// runSource runs src as the command does and returns its output.
func runSource(t *testing.T, src string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()
	runErr := runPipeline([]byte(src), "-", ".", nil, false, false)
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), runErr
}

func TestRunGenericStructWithFieldOfItsOwnType(t *testing.T) {
	out, err := runSource(t, `struct Node[T]:
    v: T
    next: Node[T]
    def init(v: T):
        self.v = v
        self.next = self
n = Node(1)
print n.next.v, "\n"
`)
	if err != nil || out != "1\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestRunGenericInterfaceReachingItself(t *testing.T) {
	const decls = `struct Node[T]:
    v: T
interface L[T]:
    Next(): Node[L[Int]] | Nil
    Val(): T
struct S:
    def Next() -> Node[L[Int]] | Nil: nil
    def Val() -> Int: 1
struct Bad:
    a: Int
    def Next() -> Node[L[Int]] | Nil: nil
    def Val() -> String: "s"
`
	out, err := runSource(t, decls+`x = Node[L[Int]](S())
n: Int = x.v.Val()
print n, "\n"
`)
	if err != nil || out != "1\n" {
		t.Errorf("got %q, %v", out, err)
	}
	_, err = runSource(t, decls+"x = Node[L[Int]](Bad(1))\n")
	if err == nil || !strings.Contains(err.Error(), "expected L[Int], got Bad") {
		t.Errorf("got %v", err)
	}
}
