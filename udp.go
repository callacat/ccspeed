package main

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

// UDP 网关（节点:端口）。
// 2026-11-28（CMP-444）：CC API 的节点数据只有 host/port，无 UDP 端口字段，
// 这里的地址是推测值、从未验证可用。DNS 已改走 TCP 隧道（见 dnsOverTCP），
// 非 53 端口的 UDP 仍走此尽力路径。
var udpNodes = []string{
	"106.75.13.238:46405",  // JP
	"106.75.225.124:46405", // KR
	"125.94.47.254:46405",  // US
}

func xorBytes(b []byte) {
	for i := range b {
		b[i] ^= xorKey
	}
}

// dnsOverTCP：DNS 查询经节点的 TCP 隧道转发（RFC 1035 TCP 报文，2 字节长度前缀）。
// 节点的 UDP 转发不可用（CMP-444），但 TCP 隧道实测可用且有节点允许到 53 端口
// 的 TCP 出站，故 DNS 单独走这条路，不出隧道、不泄漏。
func dnsOverTCP(ip net.IP, query []byte) ([]byte, error) {
	last := error(nil)
	for _, dst := range dnsTargets(ip) {
		resp, err := dnsExchange(dst, query)
		if err == nil {
			return resp, nil
		}
		last = err
	}
	return nil, last
}

// dnsTargets：首选请求里的 DNS 服务器；部分节点拒绝到 8.8.8.8:53 的 TCP，
// 实测 114.114.114.114 在全部节点可达作首选，8.8.8.8 作备用（隧道出口在境外，
// 两者返回的都是未污染结果）。
func dnsTargets(ip net.IP) []net.IP {
	out := []net.IP{ip}
	for _, fb := range []net.IP{net.IPv4(114, 114, 114, 114), net.IPv4(8, 8, 8, 8)} {
		if !ip.Equal(fb) {
			out = append(out, fb)
		}
	}
	return out
}

func dnsExchange(ip net.IP, query []byte) ([]byte, error) {
	up, node, err := dialNode(st.activeSet())
	if err != nil {
		return nil, err
	}
	defer up.Close()
	up.SetDeadline(time.Now().Add(1200 * time.Millisecond))
	if err := sendConnect(up, st.tunnelID(), ip, 53); err != nil {
		return nil, err
	}
	buf := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(buf, uint16(len(query)))
	copy(buf[2:], query)
	xorBytes(buf)
	if _, err := up.Write(buf); err != nil {
		return nil, err
	}
	var lb [2]byte
	if _, err := io.ReadFull(up, lb[:]); err != nil {
		return nil, err
	}
	xorBytes(lb[:])
	n := int(binary.BigEndian.Uint16(lb[:]))
	if n == 0 {
		return nil, fmt.Errorf("empty dns response")
	}
	resp := make([]byte, n)
	if _, err := io.ReadFull(up, resp); err != nil {
		return nil, err
	}
	xorBytes(resp)
	log.Printf("dns-over-tcp %s via %s (%s) %dB", ip, node, nodeLabel(node), n)
	return resp, nil
}

// resolveIPv4ViaTunnel 经节点隧道解析域名，绕开本地被污染的 DNS
// （CMP-467：CT103 上 223.5.5.5 把 www.google.com 答成 Facebook 的 IP）。
// 直接构造 A 查询走 dnsOverTCP，返回响应里的全部可用 IPv4。
// 结果按 TTL 缓存：隧道 DNS 每连接一次太贵，且节点偶发 EOF。
func resolveIPv4ViaTunnel(host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if v4 := usableIPv4(ip); v4 != nil {
			return []net.IP{v4}, nil
		}
		return nil, fmt.Errorf("IPv6/fake IP unsupported")
	}
	if ips, ok := dnsCacheGet(host); ok {
		return ips, nil
	}
	query, id, err := buildAQuery(host)
	if err != nil {
		return nil, err
	}
	resp, err := dnsOverTCP(net.IPv4(114, 114, 114, 114), query)
	if err != nil {
		return nil, err
	}
	ips, ttl, err := parseARecords(resp, id)
	if err != nil {
		return nil, err
	}
	var out []net.IP
	for _, ip := range ips {
		if v4 := usableIPv4(ip); v4 != nil {
			out = append(out, v4)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no usable A record")
	}
	dnsCachePut(host, out, ttl)
	return out, nil
}

type dnsEntry struct {
	ips []net.IP
	exp time.Time
}

var (
	dnsMu    sync.Mutex
	dnsCache = map[string]dnsEntry{}
)

func dnsCacheGet(host string) ([]net.IP, bool) {
	dnsMu.Lock()
	defer dnsMu.Unlock()
	e, ok := dnsCache[host]
	if !ok || time.Now().After(e.exp) {
		return nil, false
	}
	return e.ips, true
}

func dnsCachePut(host string, ips []net.IP, ttl uint32) {
	if ttl < 30 {
		ttl = 30
	}
	if ttl > 300 {
		ttl = 300
	}
	dnsMu.Lock()
	defer dnsMu.Unlock()
	if len(dnsCache) > 1024 {
		dnsCache = map[string]dnsEntry{}
	}
	dnsCache[host] = dnsEntry{ips: ips, exp: time.Now().Add(time.Duration(ttl) * time.Second)}
}

func buildAQuery(host string) ([]byte, uint16, error) {
	host = strings.TrimSuffix(host, ".")
	if host == "" || len(host) > 253 {
		return nil, 0, fmt.Errorf("bad host %q", host)
	}
	var idb [2]byte
	rand.Read(idb[:])
	id := binary.BigEndian.Uint16(idb[:])
	q := []byte{idb[0], idb[1], 0x01, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, 0, fmt.Errorf("bad label in %q", host)
		}
		q = append(q, byte(len(label)))
		q = append(q, label...)
	}
	q = append(q, 0, 0, 1, 0, 1) // root, QTYPE A, QCLASS IN
	return q, id, nil
}

// parseARecords 解析响应中的 A 记录（跳过 CNAME 链，只取 A），返回最小 TTL。
func parseARecords(msg []byte, id uint16) ([]net.IP, uint32, error) {
	if len(msg) < 12 {
		return nil, 0, fmt.Errorf("short dns response")
	}
	if binary.BigEndian.Uint16(msg) != id {
		return nil, 0, fmt.Errorf("dns id mismatch")
	}
	if rc := msg[3] & 0x0f; rc != 0 {
		return nil, 0, fmt.Errorf("dns rcode %d", rc)
	}
	qd := int(binary.BigEndian.Uint16(msg[4:6]))
	an := int(binary.BigEndian.Uint16(msg[6:8]))
	off := 12
	var err error
	for i := 0; i < qd; i++ {
		if off, err = skipDNSName(msg, off); err != nil {
			return nil, 0, err
		}
		off += 4 // QTYPE + QCLASS
	}
	var out []net.IP
	var ttl uint32
	for i := 0; i < an; i++ {
		if off, err = skipDNSName(msg, off); err != nil {
			return nil, 0, err
		}
		if off+10 > len(msg) {
			return nil, 0, fmt.Errorf("truncated rr header")
		}
		typ := binary.BigEndian.Uint16(msg[off:])
		class := binary.BigEndian.Uint16(msg[off+2:])
		rrTTL := binary.BigEndian.Uint32(msg[off+4:])
		rdlen := int(binary.BigEndian.Uint16(msg[off+8:]))
		off += 10
		if off+rdlen > len(msg) {
			return nil, 0, fmt.Errorf("truncated rr data")
		}
		if typ == 1 && class == 1 && rdlen == 4 {
			out = append(out, net.IP(append([]byte(nil), msg[off:off+4]...)))
			if ttl == 0 || rrTTL < ttl {
				ttl = rrTTL
			}
		}
		off += rdlen
	}
	if len(out) == 0 {
		return nil, 0, fmt.Errorf("no A record")
	}
	return out, ttl, nil
}

func skipDNSName(msg []byte, off int) (int, error) {
	for off < len(msg) {
		l := int(msg[off])
		switch {
		case l == 0:
			return off + 1, nil
		case l&0xc0 == 0xc0:
			if off+1 >= len(msg) {
				return 0, fmt.Errorf("bad dns pointer")
			}
			return off + 2, nil
		case l&0xc0 != 0:
			return 0, fmt.Errorf("bad dns label")
		default:
			off += 1 + l
		}
	}
	return 0, fmt.Errorf("truncated dns name")
}

func handleUDP(c net.Conn, host string, port int, udpNode string) {
	_ = host
	_ = port
	// upstream 模式无 UDP 通道（ourplay-gw 只转 TCP）。
	if upstreamProxy != "" {
		socksReply(c, 0x07) // Command not supported
		return
	}
	// 每个关联一个本地 UDP 端口和一个到节点的 UDP 套接字。
	cudp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		socksReply(c, 0x01)
		return
	}
	defer cudp.Close()
	naddr, err := net.ResolveUDPAddr("udp", udpNode)
	if err != nil {
		socksReply(c, 0x01)
		return
	}
	nudp, err := net.DialUDP("udp", nil, naddr)
	if err != nil {
		socksReply(c, 0x01)
		return
	}
	defer nudp.Close()

	assoc := uint16(cudp.LocalAddr().(*net.UDPAddr).Port)
	reply := []byte{5, 0, 0, 1, 127, 0, 0, 1, byte(assoc >> 8), byte(assoc)}
	if _, err := c.Write(reply); err != nil {
		return
	}
	c.SetDeadline(time.Time{})
	log.Printf("udp associate via %s local=%s", udpNode, cudp.LocalAddr())

	go func() {
		io.Copy(io.Discard, c)
		cudp.Close()
		nudp.Close()
	}()

	var client net.Addr
	// node -> client
	go func() {
		buf := make([]byte, 65535+14)
		for {
			nudp.SetReadDeadline(time.Now().Add(120 * time.Second))
			n, err := nudp.Read(buf)
			if err != nil {
				return
			}
			traffic.addDown(int64(n))
			if n < 14 {
				continue
			}
			// XOR decrypt the entire frame from remote node
			xorBytes(buf[:n])
			dst := net.IP(append([]byte(nil), buf[4:8]...))
			dport := binary.BigEndian.Uint16(buf[8:10])
			payload := append([]byte(nil), buf[14:n]...)
			if client == nil {
				continue
			}
			out := make([]byte, 0, 10+len(payload))
			out = append(out, 0, 0, 0, 1)
			out = append(out, dst...)
			out = append(out, byte(dport>>8), byte(dport))
			out = append(out, payload...)
			cudp.WriteTo(out, client)
		}
	}()

	buf := make([]byte, 65535)
	for {
		n, addr, err := cudp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		traffic.addUp(int64(n))
		if client == nil {
			client = addr
		}
		ip, dport, payload, ok := parseSocksUDP(buf[:n])
		if !ok {
			continue
		}
		// DNS 走 TCP 隧道：节点 UDP 转发不可用。payload/ip 是 buf 的切片，
		// 交给 goroutine 前必须复制，否则会被下一轮 ReadFromUDP 覆盖。
		if dport == 53 && client != nil {
			go func(dst net.IP, q []byte, who net.Addr) {
				resp, err := dnsOverTCP(dst, q)
				if err != nil {
					log.Printf("dns-over-tcp %s: %v", dst, err)
					return
				}
				out := make([]byte, 0, 10+len(resp))
				out = append(out, 0, 0, 0, 1)
				out = append(out, dst.To4()...)
				out = append(out, 0, 53)
				out = append(out, resp...)
				cudp.WriteTo(out, who)
				traffic.addDown(int64(len(out)))
			}(
				append(net.IP(nil), ip.To4()...),
				append([]byte(nil), payload...),
				client,
			)
			continue
		}
		frame := make([]byte, 14)
		binary.BigEndian.PutUint16(frame[1:3], assoc)
		copy(frame[4:8], ip.To4())
		binary.BigEndian.PutUint16(frame[8:10], uint16(dport))
		binary.BigEndian.PutUint16(frame[10:12], uint16(dport))
		frame = append(frame, payload...)
		// XOR encrypt the entire frame before sending to remote node
		xorBytes(frame)
		if _, err := nudp.Write(frame); err != nil {
			return
		}
	}
}

// SOCKS5 UDP 请求: RSV(2) FRAG(1) ATYP(1) DST.ADDR DST.PORT DATA
func parseSocksUDP(b []byte) (net.IP, int, []byte, bool) {
	if len(b) < 4 || b[0] != 0 || b[1] != 0 || b[2] != 0 {
		return nil, 0, nil, false
	}
	var host string
	i := 4
	switch b[3] {
	case 1:
		if len(b) < i+4+2 {
			return nil, 0, nil, false
		}
		host = net.IP(b[i : i+4]).String()
		i += 4
	case 3:
		if len(b) < i+1 {
			return nil, 0, nil, false
		}
		l := int(b[i])
		i++
		if len(b) < i+l+2 {
			return nil, 0, nil, false
		}
		host = string(b[i : i+l])
		i += l
	case 4:
		return nil, 0, nil, false
	default:
		return nil, 0, nil, false
	}
	port := int(binary.BigEndian.Uint16(b[i : i+2]))
	i += 2
	ip, err := resolveIPv4(host)
	if err != nil {
		log.Printf("udp resolve %s: %v", host, err)
		return nil, 0, nil, false
	}
	return ip, port, b[i:], true
}
