package api

import (
	"fmt"
	"net/netip"
)

type udpSocket struct {
	PID    int
	Inode  uint32
	Local  netip.AddrPort
	Remote netip.AddrPort // zero port when the socket isn't connected
}

// udpFlow is one conntrack entry: Src->Dst is the direction of the first
// packet, ReplySrc->ReplyDst is the answer.
type udpFlow struct {
	Src, Dst           netip.AddrPort
	ReplySrc, ReplyDst netip.AddrPort
	Bytes, ReplyBytes  uint64
}

// matchUDPFlows gives every flow to the local socket(s) it belongs to. A flow
// between two local processes (loopback) is counted once for each side.
func matchUDPFlows(socks []udpSocket, flows []udpFlow, isLocal func(netip.Addr) bool) []netSocket {
	type pair struct{ local, remote netip.AddrPort }
	connected := make(map[pair]udpSocket)
	unconnected := make(map[uint16][]udpSocket) // by local port
	for _, s := range socks {
		if s.Remote.Port() != 0 {
			connected[pair{s.Local, s.Remote}] = s
		} else {
			unconnected[s.Local.Port()] = append(unconnected[s.Local.Port()], s)
		}
	}

	owner := func(local, remote netip.AddrPort) (udpSocket, bool) {
		if s, ok := connected[pair{local, remote}]; ok {
			return s, true
		}
		for _, s := range unconnected[local.Port()] {
			bound := s.Local.Addr()
			// "::" also receives IPv4, "0.0.0.0" doesn't receive IPv6
			if bound == local.Addr() || (bound.IsUnspecified() && (bound.Is6() || local.Addr().Is4())) {
				return s, true
			}
		}
		return udpSocket{}, false
	}

	var out []netSocket
	add := func(local, remote netip.AddrPort, rx, tx uint64) {
		if !isLocal(local.Addr()) {
			return
		}
		s, ok := owner(local, remote)
		if !ok {
			return
		}
		out = append(out, netSocket{
			PID:    s.PID,
			Key:    fmt.Sprintf("udp|%d|%s|%s", s.Inode, local, remote),
			Rx:     rx,
			Tx:     tx,
			Proto:  "udp",
			Local:  formatAddr(local),
			Remote: formatAddr(remote),
		})
	}
	for _, f := range flows {
		add(f.Src, f.Dst, f.ReplyBytes, f.Bytes)           // we started it
		add(f.ReplySrc, f.ReplyDst, f.Bytes, f.ReplyBytes) // we answered it
	}
	return out
}

// formatAddr returns "" for an address that doesn't name a real endpoint.
func formatAddr(ap netip.AddrPort) string {
	if !ap.IsValid() || ap.Addr().IsUnspecified() || ap.Port() == 0 {
		return ""
	}
	return ap.String()
}
