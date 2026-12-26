package trap_bench

import (
	"testing"
	"time"

	"github.com/xhd2015/xgo/runtime/mock"
)

var (
	sinkInt      int
	sinkInt64    int64
	sinkDuration time.Duration
)

func BenchmarkUnmockedFunctionCall(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = Simple(i)
	}
}

func BenchmarkUnmockedMethodCall(b *testing.B) {
	c := &Counter{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = c.Inc(1)
	}
}

func BenchmarkUnmockedStdTimeCalls(b *testing.B) {
	now := time.Now()
	then := now.Add(-time.Hour)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt64, sinkDuration = TimeCalls(now, then)
	}
}

func BenchmarkMockedFunctionCall(b *testing.B) {
	mock.Patch(Price, func(cents int64) (int64, error) {
		return 1, nil
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt64, _ = Price(int64(i))
	}
}

func BenchmarkOtherFunctionWhileOneMocked(b *testing.B) {
	mock.Patch(Price, func(cents int64) (int64, error) {
		return 1, nil
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt64, _ = Tax(int64(i))
	}
}
