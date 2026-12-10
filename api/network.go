package api

import (
	"time"
)

type NetUsage struct {
	Down      float64
	Up        float64
	Available bool
}

// Connection is the traffic between one process and one remote endpoint.
type Connection struct {
	PID     int
	Process string
	Proto   string // "tcp" or "udp"
	Local   string
	Remote  string // "" when the socket has no single peer
	Down    float64
	Up      float64
}

type netSocket struct {
	PID    int
	Key    string
	Rx, Tx uint64

	Proto, Local, Remote string
}

type netTracker struct {
	prev map[string]netSocket
	at   time.Time
}

// update returns rates per PID and per connection since the previous call.
// Idle sockets without a peer (listeners) are left out of the connections.
func (t *netTracker) update(socks []netSocket, now time.Time) (map[int]NetUsage, []Connection) {
	next := make(map[string]netSocket, len(socks))
	for _, s := range socks {
		if old, ok := next[s.Key]; ok { // identical keys (e.g. unconnected UDP sockets): merge
			s.Rx += old.Rx
			s.Tx += old.Tx
		}
		next[s.Key] = s
	}

	usage := make(map[int]NetUsage)
	var conns []Connection
	dt := now.Sub(t.at).Seconds()
	for key, s := range next {
		c := Connection{PID: s.PID, Proto: s.Proto, Local: s.Local, Remote: s.Remote}
		if t.prev != nil && dt > 0 {
			old := t.prev[key] // zero value for a socket opened since the last sample
			c.Down = float64(counterDelta(s.Rx, old.Rx)) / dt
			c.Up = float64(counterDelta(s.Tx, old.Tx)) / dt
			u := usage[s.PID]
			u.Down += c.Down
			u.Up += c.Up
			usage[s.PID] = u
		}
		if c.Remote != "" || c.Down+c.Up > 0 {
			conns = append(conns, c)
		}
	}

	t.prev, t.at = next, now
	return usage, conns
}

func counterDelta(cur, old uint64) uint64 {
	if cur < old {
		return 0
	}
	return cur - old
}
