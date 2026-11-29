package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func TestBuildAQuery(t *testing.T) {
	q, id, err := buildAQuery("www.google.com")
	if err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint16(q) != id {
		t.Fatalf("query id %d != returned %d", binary.BigEndian.Uint16(q), id)
	}
	want := []byte{
		0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0,
		3, 'w', 'w', 'w', 6, 'g', 'o', 'o', 'g', 'l', 'e', 3, 'c', 'o', 'm', 0,
		0, 1, 0, 1,
	}
	copy(want[0:2], q[0:2])
	if string(q) != string(want) {
		t.Fatalf("query mismatch\n got %v\nwant %v", q, want)
	}
	if _, _, err := buildAQuery(""); err == nil {
		t.Fatal("empty host should fail")
	}
	if _, _, err := buildAQuery("a..b"); err == nil {
		t.Fatal("empty label should fail")
	}
}

// 构造一个带 CNAME + 两条 A 的响应，验证解析跳过 CNAME 且保留全部 A。
func TestParseARecords(t *testing.T) {
	id := uint16(0x1234)
	msg := []byte{0x12, 0x34, 0x81, 0x80, 0, 1, 0, 3, 0, 0, 0, 0}
	// question: www.google.com A IN
	msg = append(msg, 3, 'w', 'w', 'w', 6, 'g', 'o', 'o', 'g', 'l', 'e', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1)
	// answer 1: CNAME -> www.google.com.
	msg = append(msg, 0xc0, 12, 0, 5, 0, 1, 0, 0, 0, 60, 0, 2, 0xc0, 12)
	// answer 2/3: A 142.251.150.119 / 142.251.155.119
	for _, ip := range []net.IP{{142, 251, 150, 119}, {142, 251, 155, 119}} {
		msg = append(msg, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
		msg = append(msg, ip...)
	}
	ips, _, err := parseARecords(msg, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(ips) != 2 || !ips[0].Equal(net.IPv4(142, 251, 150, 119)) || !ips[1].Equal(net.IPv4(142, 251, 155, 119)) {
		t.Fatalf("unexpected ips %v", ips)
	}
	if _, _, err := parseARecords(msg, 0x9999); err == nil {
		t.Fatal("id mismatch should fail")
	}
	bad := append([]byte(nil), msg...)
	bad[3] = 0x83 // rcode 3 NXDOMAIN
	if _, _, err := parseARecords(bad, id); err == nil {
		t.Fatal("nxdomain should fail")
	}
}

func TestMatchFallbackDomain(t *testing.T) {
	fallbackProxy = "127.0.0.1:30000"
	fallbackDomains = parseDomains(" google.com , .youtube.com ")
	for host, want := range map[string]bool{
		"www.google.com":      true,
		"google.com":          true,
		"accounts.google.com": true,
		"www.youtube.com":     true,
		"notgoogle.com":       false,
		"google.com.evil.io":  false,
		"github.com":          false,
	} {
		if got := matchFallbackDomain(host); got != want {
			t.Errorf("match(%q)=%v want %v", host, got, want)
		}
	}
	fallbackProxy = ""
	if matchFallbackDomain("www.google.com") {
		t.Fatal("disabled fallback must not match")
	}
}
