package common

import (
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const statsdResolveEvery = time.Minute

// Statsd is a minimal DogStatsD sender. It does nothing while the host is empty and never returns an
// error, so metrics can't take the API down. The agent's address is looked up again every minute,
// because the agent container usually starts after this service and can change address.
type Statsd struct {
	conn *net.UDPConn
	addr atomic.Pointer[net.UDPAddr]
}

func NewStatsd(host string, port int) *Statsd {
	s := &Statsd{}
	if host != "" {
		s.conn, _ = net.ListenUDP("udp4", nil)
		go s.resolve(net.JoinHostPort(host, strconv.Itoa(port)))
	}
	return s
}

// resolve runs apart from the requests so a slow lookup can't stall them.
func (s *Statsd) resolve(address string) {
	for {
		// Not up yet leaves the last address in place.
		if addr, err := net.ResolveUDPAddr("udp4", address); err == nil {
			s.addr.Store(addr)
		}
		time.Sleep(statsdResolveEvery)
	}
}

func (s *Statsd) send(name string, value string, kind string, tags []string) {
	if s.conn == nil {
		return
	}

	addr := s.addr.Load()
	if addr == nil {
		return
	}

	line := "api." + name + ":" + value + "|" + kind
	if len(tags) > 0 {
		line += "|#" + strings.Join(tags, ",")
	}
	s.conn.WriteToUDP([]byte(line), addr)
}

func (s *Statsd) Incr(name string, tags []string) {
	s.send(name, "1", "c", tags)
}

func (s *Statsd) Timing(name string, d time.Duration, tags []string) {
	s.send(name, strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 3, 64), "ms", tags)
}
