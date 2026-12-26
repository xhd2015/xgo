package bench

import (
	"testing"

	_ "github.com/xhd2015/xgo/runtime/trap"
)

//go:noinline
func addOne(n int) int {
	return n + 1
}

func BenchmarkAddOne(b *testing.B) {
	b.ReportAllocs()
	var sink int
	for i := 0; i < b.N; i++ {
		sink = addOne(i)
	}
	_ = sink
}
