package main

import (
	"io"
	"sync/atomic"
	"time"
)

// trafficStats 是 SOCKS5 中继的会话统计：连接数 + 上下行字节数。
// 口径：TCP 全链路（CC 隧道 / fallback / upstream）+ UDP 载荷；不含 SOCKS 握手字节。
// 进程启动即为一"会话"，Android 壳随 VPN 启停核心，所以 uptime ≈ 连接时长。
type trafficStats struct {
	startedAt time.Time
	active    int64
	total     int64
	up        int64
	down      int64
}

var traffic = &trafficStats{startedAt: time.Now()}

func (t *trafficStats) connOpen() {
	atomic.AddInt64(&t.active, 1)
	atomic.AddInt64(&t.total, 1)
}

func (t *trafficStats) connClose() { atomic.AddInt64(&t.active, -1) }

func (t *trafficStats) addUp(n int64)   { atomic.AddInt64(&t.up, n) }
func (t *trafficStats) addDown(n int64) { atomic.AddInt64(&t.down, n) }

// countingWriter 把成功写出的字节数计入会话统计（direction 指向 up 或 down）。
type countingWriter struct {
	w   io.Writer
	dst *int64
}

func (c countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 {
		atomic.AddInt64(c.dst, int64(n))
	}
	return n, err
}
