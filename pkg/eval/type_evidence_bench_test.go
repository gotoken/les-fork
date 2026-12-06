package eval

import "testing"

// These workloads include parsing/inference/evaluation, as in CLI execution.
func BenchmarkTypeEvidenceWorkloads(b *testing.B) {
	for _, tc := range []struct{ name, code, want string }{
		{"fib", `def fib(n: Int) -> Int:
    if n < 2:
        n
    else:
        fib(n-1) + fib(n-2)
print fib(27), "\n"
`, "196418"},
		{"is", `struct Box[T]:
    val: T
b = Box(val: 42)
i = 0
count = 0
for i < 200000:
    if b is Box[Int]:
        count = count + 1
    i = i + 1
print count, "\n"
`, "200000"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				got, err := runLesCode(tc.code)
				if err != nil || got != tc.want {
					b.Fatalf("got %q (%v), want %q", got, err, tc.want)
				}
			}
		})
	}
}
