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
)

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
	c, err := net.DialTimeout("tcp", proxy, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(8 * time.Second))
	fail := func(e error) (net.Conn, error) { c.Close(); return nil, e }
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return fail(err)
	}
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return fail(err)
	}
	if hdr[0] != 5 || hdr[1] != 0 {
		return fail(fmt.Errorf("socks5 upstream method %d", hdr[1]))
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
	up, err := dialSocks5(fallbackProxy, host, port)
	if err != nil {
		socksReply(c, 0x04)
		log.Printf("fallback %s:%d: %v", host, port, err)
		return
	}
	defer up.Close()
	if err := socksReply(c, 0x00); err != nil {
		return
	}
	log.Printf("relay %s:%d via fallback %s", host, port, fallbackProxy)
	done := make(chan struct{}, 2)
	go func() { io.Copy(up, c); done <- struct{}{} }()
	go func() { io.Copy(c, up); done <- struct{}{} }()
	<-done
}
