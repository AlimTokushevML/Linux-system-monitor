package api

import (
	"net/netip"
	"testing"
)

func TestMatchUDPFlows(t *testing.T) {
	ap := netip.MustParseAddrPort
	isLocal := func(a netip.Addr) bool { return a.IsLoopback() || a == netip.MustParseAddr("10.0.0.2") }

	socks := []udpSocket{
		{PID: 1, Inode: 11, Local: ap("10.0.0.2:5000"), Remote: ap("1.1.1.1:443")}, // connected client
		{PID: 2, Inode: 22, Local: ap("[::]:53"), Remote: ap("[::]:0")},            // dual-stack server
		{PID: 3, Inode: 33, Local: ap("0.0.0.0:700"), Remote: ap("0.0.0.0:0")},     // IPv4-only server
		{PID: 4, Inode: 44, Local: ap("127.0.0.1:6000"), Remote: ap("127.0.0.1:53")},
	}
	flow := func(src, dst string, bytes, reply uint64) udpFlow {
		return udpFlow{Src: ap(src), Dst: ap(dst), ReplySrc: ap(dst), ReplyDst: ap(src), Bytes: bytes, ReplyBytes: reply}
	}
	flows := []udpFlow{
		flow("10.0.0.2:5000", "1.1.1.1:443", 100, 900), // outgoing
		flow("8.8.8.8:4000", "10.0.0.2:53", 70, 300),   // incoming to the server
		flow("127.0.0.1:6000", "127.0.0.1:53", 10, 20), // loopback: both ends are ours
		flow("[fe80::1]:9", "[::1]:700", 5, 5),         // IPv6 must not hit the IPv4 socket
		flow("10.0.0.9:1", "10.0.0.8:2", 1000, 1000),   // forwarded traffic, not ours
	}

	type traffic struct {
		pid    int
		remote string
		rx, tx uint64
	}
	got := map[traffic]bool{}
	for _, s := range matchUDPFlows(socks, flows, isLocal) {
		got[traffic{s.PID, s.Remote, s.Rx, s.Tx}] = true
	}
	want := []traffic{
		{1, "1.1.1.1:443", 900, 100},
		{2, "8.8.8.8:4000", 70, 300},
		{4, "127.0.0.1:53", 20, 10},
		{2, "127.0.0.1:6000", 10, 20},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %v", len(got), len(want), got)
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing %+v in %v", w, got)
		}
	}
}
