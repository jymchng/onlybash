package web

import (
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	maxConns         = 512 // of all browsers, signed in or not
	maxAddressConns  = 64  // of one address of another computer
	maxStreams       = 200
	maxDeviceStreams = 32
	streamWrite      = 20 * time.Second // a browser that reads nothing for so long is gone
)

// rate allows a number of things a minute to each name.
type rate struct {
	perMinute int           // or in each per
	per       time.Duration // a minute
	now       func() time.Time

	mu     sync.Mutex
	since  time.Time
	counts map[string]int
}

func newRate(perMinute int) *rate {
	return &rate{perMinute: perMinute, per: time.Minute, now: time.Now, counts: map[string]int{}}
}

// allow counts one for name, and returns how many seconds to wait when that
// was too many.
func (r *rate) allow(name string) (wait int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if now.Sub(r.since) >= r.per || now.Before(r.since) {
		r.since = now
		clear(r.counts)
	}
	if _, known := r.counts[name]; !known && len(r.counts) >= 4096 {
		name = "" // so many addresses share one count
	}
	r.counts[name]++
	if r.counts[name] > r.perMinute {
		return int(r.per-now.Sub(r.since))/int(time.Second) + 1
	}
	return 0
}

func slowDown(wait int) *problem {
	p := refuse(http.StatusTooManyRequests, "slow_down", "Too many requests. Wait a little and try again.")
	p.retry = wait
	return p
}

// streams counts the open streams, and ends those of a device that was signed
// out.
type streams struct {
	mu   sync.Mutex
	open map[*openStream]struct{}
}

type openStream struct {
	device string
	end    func()
}

// add makes room for one more, or returns nil.
func (s *streams) add(device string, end func()) *openStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	own := 0
	for o := range s.open {
		if o.device == device {
			own++
		}
	}
	if len(s.open) >= maxStreams || own >= maxDeviceStreams {
		return nil
	}
	if s.open == nil {
		s.open = map[*openStream]struct{}{}
	}
	o := &openStream{device: device, end: end}
	s.open[o] = struct{}{}
	return o
}

func (s *streams) remove(o *openStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, o)
}

// check ends the streams of every device for which in says no.
func (s *streams) check(in func(device string) bool) {
	s.mu.Lock()
	devices := map[string]bool{}
	for o := range s.open {
		devices[o.device] = true
	}
	s.mu.Unlock()
	for d := range devices {
		devices[d] = in(d)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for o := range s.open {
		if ok, asked := devices[o.device]; asked && !ok {
			o.end()
		}
	}
}

// limitedListener holds at most a number of connections open, in all and from
// one address; one more is closed at once. So a flood does not fill the
// memory, and one computer does not take all the places.
type limitedListener struct {
	net.Listener
	most       int
	perAddress bool // off behind a proxy, whose address all have

	mu   sync.Mutex
	open int
	from map[string]int
}

func limitConns(l net.Listener, n int, perAddress bool) net.Listener {
	return &limitedListener{Listener: l, most: n, perAddress: perAddress, from: map[string]int{}}
}

// enter takes a place for c, which leave gives back; nil when there is none.
func (l *limitedListener) enter(c net.Conn) (leave func()) {
	from := ""
	if a, ok := c.RemoteAddr().(*net.TCPAddr); ok && l.perAddress && !a.IP.IsLoopback() {
		from = network(a.IP)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open >= l.most || from != "" && l.from[from] >= maxAddressConns {
		return nil
	}
	l.open++
	l.from[from]++
	return sync.OnceFunc(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.open--
		if l.from[from]--; l.from[from] == 0 {
			delete(l.from, from)
		}
	})
}

// network names where ip is for the limits: one home has a whole /64.
func network(ip net.IP) string {
	if ip.To4() == nil {
		ip = ip.Mask(net.CIDRMask(64, 128))
	}
	return ip.String()
}

func (l *limitedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if leave := l.enter(c); leave != nil {
			return &limitedConn{Conn: c, leave: leave}, nil
		}
		_ = c.Close()
	}
}

type limitedConn struct {
	net.Conn
	leave func()
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.leave()
	return err
}
