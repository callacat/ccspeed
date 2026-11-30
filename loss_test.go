package main

import (
	"net"
	"testing"
	"time"
)

func TestMeasureLoss(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	if got := measureLoss(addr, 5); got != 0 {
		t.Fatalf("监听端口丢包 = %d, want 0", got)
	}
	ln.Close()
	if got := measureLoss(addr, 5); got != 5 {
		t.Fatalf("已关闭端口丢包 = %d, want 5", got)
	}
}

func TestLossValueLocked(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name string
		st   *state
		want int
	}{
		{"未测", &state{chosen: "a:1", chosenTime: now}, -1},
		{"正常", &state{
			chosen: "a:1", chosenTime: now,
			lossPct: 20, lossNode: "a:1", lossTime: now,
		}, 20},
		{"节点已切换", &state{
			chosen: "b:2", chosenTime: now,
			lossPct: 0, lossNode: "a:1", lossTime: now,
		}, -1},
		{"测量早于切换", &state{
			chosen: "a:1", chosenTime: now,
			lossPct: 0, lossNode: "a:1", lossTime: now.Add(-time.Minute),
		}, -1},
		{"结果过期", &state{
			chosen: "a:1", chosenTime: now.Add(-time.Minute),
			lossPct: 0, lossNode: "a:1", lossTime: now.Add(-lossTTL - time.Second),
		}, -1},
	}
	for _, c := range cases {
		if got := c.st.lossValueLocked(); got != c.want {
			t.Errorf("%s: lossValueLocked = %d, want %d", c.name, got, c.want)
		}
	}
}
