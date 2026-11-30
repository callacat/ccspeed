package main

import (
	"io"
	"sync/atomic"
	"testing"
)

// countingWriter 必须按实际写出的字节累加 —— /api/stats 的流量口径全靠它。
func TestCountingWriter(t *testing.T) {
	var dst int64
	cw := countingWriter{w: io.Discard, dst: &dst}
	if _, err := cw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := cw.Write([]byte("world!")); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt64(&dst); got != 11 {
		t.Fatalf("统计字节 = %d, want 11", got)
	}
}
