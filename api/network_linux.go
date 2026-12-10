//go:build linux

package api

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

var families = []uint8{unix.AF_INET, unix.AF_INET6}

// readNetSockets returns TCP sockets (counters from sock_diag, like `ss -ti`)
// and UDP flows (counters from conntrack, since UDP sockets have none).
// UDP needs root and conntrack accounting; without them TCP still works and
// warning says what is missing.
func readNetSockets() (socks []netSocket, warning string, err error) {
	owners := scanSocketOwners("/proc")

	socks, err = readTCPSockets(owners)
	if err != nil {
		return nil, "", err
	}
	udp, err := readUDPSockets(owners)
	if err != nil {
		return socks, "UDP not counted: " + err.Error(), nil
	}
	return append(socks, udp...), "", nil
}

func readTCPSockets(owners map[uint32]int) ([]netSocket, error) {
	var (
		socks    []netSocket
		firstErr error
		anyOK    bool
	)
	for _, family := range families {
		resps, err := netlink.SocketDiagTCPInfo(family)
		// an interrupted dump still returns usable (if incomplete) results
		if err != nil && !errors.Is(err, netlink.ErrDumpInterrupted) {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		anyOK = true

		for _, r := range resps {
			if r.InetDiagMsg == nil || r.TCPInfo == nil {
				continue
			}
			pid, ok := owners[r.InetDiagMsg.INode]
			if !ok {
				continue
			}
			id := r.InetDiagMsg.ID
			socks = append(socks, netSocket{
				PID:    pid,
				Key:    fmt.Sprintf("tcp|%d", r.InetDiagMsg.INode),
				Rx:     r.TCPInfo.Bytes_received,
				Tx:     r.TCPInfo.Bytes_acked,
				Proto:  "tcp",
				Local:  formatAddr(addrPort(id.Source, id.SourcePort)),
				Remote: formatAddr(addrPort(id.Destination, id.DestinationPort)),
			})
		}
	}
	if !anyOK {
		return nil, fmt.Errorf("sock_diag: %w", firstErr)
	}
	return socks, nil
}

func readUDPSockets(owners map[uint32]int) ([]netSocket, error) {
	acct, err := os.ReadFile("/proc/sys/net/netfilter/nf_conntrack_acct")
	if err != nil {
		return nil, errors.New("conntrack is not loaded (sudo modprobe nf_conntrack)")
	}
	if string(bytes.TrimSpace(acct)) != "1" {
		return nil, errors.New("run: sudo sysctl net.netfilter.nf_conntrack_acct=1")
	}

	var (
		flows   []udpFlow
		socks   []udpSocket
		tracked int
	)
	for _, family := range families {
		entries, err := netlink.ConntrackTableList(netlink.ConntrackTable, netlink.InetFamily(family))
		if errors.Is(err, unix.EPERM) {
			return nil, errors.New("reading conntrack needs sudo")
		}
		if err != nil && !errors.Is(err, netlink.ErrDumpInterrupted) {
			return nil, fmt.Errorf("conntrack: %w", err)
		}
		tracked += len(entries)
		for _, e := range entries {
			if e.Forward.Protocol != unix.IPPROTO_UDP {
				continue
			}
			flows = append(flows, udpFlow{
				Src:        addrPort(e.Forward.SrcIP, e.Forward.SrcPort),
				Dst:        addrPort(e.Forward.DstIP, e.Forward.DstPort),
				ReplySrc:   addrPort(e.Reverse.SrcIP, e.Reverse.SrcPort),
				ReplyDst:   addrPort(e.Reverse.DstIP, e.Reverse.DstPort),
				Bytes:      e.Forward.Bytes,
				ReplyBytes: e.Reverse.Bytes,
			})
		}

		resps, err := netlink.SocketDiagUDP(family)
		if err != nil && !errors.Is(err, netlink.ErrDumpInterrupted) {
			return nil, fmt.Errorf("sock_diag: %w", err)
		}
		for _, r := range resps {
			if pid, ok := owners[r.INode]; ok {
				socks = append(socks, udpSocket{
					PID:    pid,
					Inode:  r.INode,
					Local:  addrPort(r.ID.Source, r.ID.SourcePort),
					Remote: addrPort(r.ID.Destination, r.ID.DestinationPort),
				})
			}
		}
	}
	if tracked == 0 {
		return nil, errors.New("conntrack is empty (no firewall rule is using it)")
	}

	local, err := localAddrs()
	if err != nil {
		return nil, err
	}
	return matchUDPFlows(socks, flows, func(a netip.Addr) bool { return a.IsLoopback() || local[a] }), nil
}

func localAddrs() (map[netip.Addr]bool, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	local := make(map[netip.Addr]bool)
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				local[ip.Unmap()] = true
			}
		}
	}
	return local, nil
}

// addrPort unmaps IPv4-in-IPv6 so both socket families compare equal.
func addrPort(ip net.IP, port uint16) netip.AddrPort {
	a, _ := netip.AddrFromSlice(ip)
	return netip.AddrPortFrom(a.Unmap(), port)
}
