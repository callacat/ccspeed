package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"time"
)

// CMP-467：CC 链路对 TLS 握手的 SNI / HTTP Host 做了域名拦截，
// www.google.com、www.youtube.com 等即使解析到真实 IP 也会被立刻重置
// （实测 7 个节点全中，与 DNS 无关）。这类域名改走本地 SOCKS5 上游（如 xtunnel），
// 其余流量仍走 CC 隧道。默认关闭，用 -fallback-proxy / CC_FALLBACK_PROXY 打开。
const defaultFallbackDomains = "google.com,youtube.com,googlevideo.com,ytimg.com,ggpht.com," +
	"gstatic.com,googleapis.com,googleusercontent.com,gvt1.com,gvt2.com,wikipedia.org"

var (
	fallbackProxy   string
	fallbackDomains []string
	trustedDNS      string
	// upstreamProxy 非空时全部 TCP 流量都走上游 SOCKS5（ourplay-gw 等），
	// 不碰 CC 节点与私有协议。UDP 无上游通道，直接拒绝。
	upstreamProxy string
	upstreamUser  string
	upstreamPass  string
)

// parseUpstream 解析 host:port / socks5://[user:pass@]host:port。
func parseUpstream(s string) (proxy, user, pass string, err error) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "socks5h://"), "socks5://"))
	if i := strings.LastIndex(s, "@"); i >= 0 {
		cred := s[:i]
		s = s[i+1:]
		if j := strings.Index(cred, ":"); j >= 0 {
			user, pass = cred[:j], cred[j+1:]
		} else {
			user = cred
		}
	}
	if host, _, e := net.SplitHostPort(s); e != nil || host == "" {
		return "", "", "", fmt.Errorf("bad upstream %q: need [socks5://][user:pass@]host:port", s)
	}
	return s, user, pass, nil
}

func parseDomains(s string) []string {
	var out []string
	for _, d := range strings.Split(s, ",") {
		d = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(d), ".")))
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

func matchFallbackDomain(host string) bool {
	if fallbackProxy == "" || len(fallbackDomains) == 0 {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range fallbackDomains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// dialSocks5 经上游 SOCKS5 代理连接 target；域名交给上游解析，避开本地污染 DNS。
func dialSocks5(proxy, host string, port int) (net.Conn, error) {
	return dialSocks5Auth(proxy, "", "", host, port)
}

// dialSocks5Auth 同上，支持 RFC 1929 用户名口令认证（user 空 = no-auth）。
func dialSocks5Auth(proxy, user, pass, host string, port int) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", proxy, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(8 * time.Second))
	fail := func(e error) (net.Conn, error) { c.Close(); return nil, e }
	greet := []byte{5, 1, 0}
	if user != "" {
		greet = []byte{5, 1, 2}
	}
	if _, err := c.Write(greet); err != nil {
		return fail(err)
	}
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return fail(err)
	}
	if hdr[0] != 5 || hdr[1] == 0xff {
		return fail(fmt.Errorf("socks5 upstream method %d", hdr[1]))
	}
	if hdr[1] == 2 {
		if user == "" {
			return fail(fmt.Errorf("socks5 upstream requires auth"))
		}
		req := []byte{1, byte(len(user))}
		req = append(req, user...)
		req = append(req, byte(len(pass)))
		req = append(req, pass...)
		if _, err := c.Write(req); err != nil {
			return fail(err)
		}
		var ar [2]byte
		if _, err := io.ReadFull(c, ar[:]); err != nil {
			return fail(err)
		}
		if ar[1] != 0 {
			return fail(fmt.Errorf("socks5 upstream auth failed"))
		}
	}
	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		req = append(req, 1)
		req = append(req, ip.To4()...)
	} else {
		if len(host) > 255 {
			return fail(fmt.Errorf("host too long"))
		}
		req = append(req, 3, byte(len(host)))
		req = append(req, host...)
	}
	req = append(req, byte(port>>8), byte(port))
	if _, err := c.Write(req); err != nil {
		return fail(err)
	}
	var rep [4]byte
	if _, err := io.ReadFull(c, rep[:]); err != nil {
		return fail(err)
	}
	if rep[1] != 0 {
		return fail(fmt.Errorf("socks5 upstream reply %d", rep[1]))
	}
	switch rep[3] {
	case 1:
		_, err = io.ReadFull(c, make([]byte, 6))
	case 4:
		_, err = io.ReadFull(c, make([]byte, 18))
	case 3:
		var l [1]byte
		if _, err = io.ReadFull(c, l[:]); err == nil {
			_, err = io.ReadFull(c, make([]byte, int(l[0])+2))
		}
	default:
		err = fmt.Errorf("socks5 upstream atyp %d", rep[3])
	}
	if err != nil {
		return fail(err)
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

func handleViaFallback(c net.Conn, host string, port int) {
	handleViaProxy(c, fallbackProxy, "fallback", "", "", host, port)
}

// handleViaUpstream 全部流量走上游 SOCKS5（upstream 模式）。
func handleViaUpstream(c net.Conn, host string, port int) {
	handleViaProxy(c, upstreamProxy, "upstream", upstreamUser, upstreamPass, host, port)
}

func handleViaProxy(c net.Conn, proxy, label, user, pass, host string, port int) {
	up, err := dialSocks5Auth(proxy, user, pass, host, port)
	if err != nil {
		socksReply(c, 0x04)
		log.Printf("%s %s:%d: %v", label, host, port, err)
		return
	}
	defer up.Close()
	if err := socksReply(c, 0x00); err != nil {
		return
	}
	log.Printf("relay %s:%d via %s %s", host, port, label, proxy)
	done := make(chan struct{}, 2)
	go func() { io.Copy(countingWriter{up, &traffic.up}, c); done <- struct{}{} }()
	go func() { io.Copy(countingWriter{c, &traffic.down}, up); done <- struct{}{} }()
	<-done
}
