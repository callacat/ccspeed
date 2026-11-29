package main

// upstream 模式自检：解析 + RFC1929 认证 + CONNECT 握手。假上游不依赖网络。
// 跑法：go test -run Upstream ./...

import (
	"io"
	"net"
	"testing"
)

// fakeSocks5 起一个最小 SOCKS5 上游：强制用户名口令认证，CONNECT 后回显流量。
func fakeSocks5(t *testing.T, wantUser, wantPass string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				hdr := make([]byte, 2)
				if _, err := io.ReadFull(c, hdr); err != nil || hdr[0] != 5 {
					return
				}
				methods := make([]byte, hdr[1])
				if _, err := io.ReadFull(c, methods); err != nil {
					return
				}
				if _, err := c.Write([]byte{5, 2}); err != nil { // 只接受 user/pass
					return
				}
				au := make([]byte, 2)
				if _, err := io.ReadFull(c, au); err != nil || au[0] != 1 {
					return
				}
				u := make([]byte, au[1])
				if _, err := io.ReadFull(c, u); err != nil {
					return
				}
				pl := make([]byte, 1)
				if _, err := io.ReadFull(c, pl); err != nil {
					return
				}
				p := make([]byte, pl[0])
				if _, err := io.ReadFull(c, p); err != nil {
					return
				}
				if string(u) != wantUser || string(p) != wantPass {
					c.Write([]byte{1, 1})
					return
				}
				if _, err := c.Write([]byte{1, 0}); err != nil {
					return
				}
				head := make([]byte, 4) // ver cmd rsv atyp
				if _, err := io.ReadFull(c, head); err != nil || head[1] != 1 {
					return
				}
				alen := 0
				switch head[3] {
				case 1:
					alen = 4
				case 4:
					alen = 16
				case 3:
					l := make([]byte, 1)
					if _, err := io.ReadFull(c, l); err != nil {
						return
					}
					alen = int(l[0])
				}
				if _, err := io.ReadFull(c, make([]byte, alen+2)); err != nil {
					return
				}
				if _, err := c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
					return
				}
				io.Copy(c, c) // 回显
			}(c)
		}
	}()
	return ln.Addr().String()
}

func TestParseUpstream(t *testing.T) {
	cases := []struct{ in, proxy, user, pass string }{
		{"1.2.3.4:1080", "1.2.3.4:1080", "", ""},
		{"socks5://1.2.3.4:1080", "1.2.3.4:1080", "", ""},
		{"socks5://u:p@1.2.3.4:1080", "1.2.3.4:1080", "u", "p"},
		{"u:p@1.2.3.4:1080", "1.2.3.4:1080", "u", "p"},
		{"user:p@ss@1.2.3.4:1080", "1.2.3.4:1080", "user", "p@ss"},
	}
	for _, c := range cases {
		proxy, user, pass, err := parseUpstream(c.in)
		if err != nil || proxy != c.proxy || user != c.user || pass != c.pass {
			t.Errorf("parseUpstream(%q) = %q,%q,%q,%v; want %q,%q,%q", c.in, proxy, user, pass, err, c.proxy, c.user, c.pass)
		}
	}
	if _, _, _, err := parseUpstream("nohostport"); err == nil {
		t.Error("parseUpstream(nohostport) should fail")
	}
}

func TestDialSocks5AuthUpstream(t *testing.T) {
	addr := fakeSocks5(t, "ourplay", "secret")
	c, err := dialSocks5Auth(addr, "ourplay", "secret", "example.com", 443)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(c, got); err != nil || string(got) != "ping" {
		t.Fatalf("echo = %q, %v", got, err)
	}
	// 错密码必须被拒
	if _, err := dialSocks5Auth(addr, "ourplay", "wrong", "example.com", 443); err == nil {
		t.Fatal("wrong password should fail")
	}
	// 无凭据连要求认证的上游必须被拒
	if _, err := dialSocks5Auth(addr, "", "", "example.com", 443); err == nil {
		t.Fatal("no auth against auth-required upstream should fail")
	}
}
