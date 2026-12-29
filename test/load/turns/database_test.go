//go:build load && linux

package turns

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	flagDBDelay = flag.Duration("load.db.delay", 0, "what a round trip to the database takes longer, as over a network")
	flagDBCut   = flag.Duration("load.db.cut", 0, "for how long the database is gone in the middle of the turns")
	flagDBMost  = flag.Int("load.db.max", 0, "fail when a turn takes more round trips to the database than this; unlike times, it is the same on a busy machine")
)

// database stands between the daemon and PostgreSQL. It counts what goes over
// the wire, which a busy machine does not change, and can make each round trip
// slower or the database go away. The connection must not be encrypted.
type database struct {
	target string
	ln     net.Listener
	URL    string

	mu         sync.Mutex
	trips      int // the daemon waited for an answer
	out, in    int // bytes, seen from the daemon
	connects   int
	statements map[string]int
	open       map[net.Conn]bool
	gone       bool
}

func startDatabase(t *testing.T, dsn string) *database {
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	b := &database{target: u.Host, statements: map[string]int{}, open: map[net.Conn]bool{}}
	if b.ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	u.Host = b.ln.Addr().String()
	b.URL = u.String()
	t.Cleanup(func() { b.ln.Close(); b.setGone(true) })
	go func() {
		for {
			c, err := b.ln.Accept()
			if err != nil {
				return
			}
			go b.serve(c)
		}
	}()
	return b
}

func (b *database) setGone(gone bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gone = gone
	if gone {
		for c := range b.open {
			c.Close()
		}
	}
}

// add notes an open connection, unless the database is gone.
func (b *database) add(c net.Conn) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.gone {
		return false
	}
	b.open[c] = true
	return true
}

func (b *database) serve(c net.Conn) {
	defer c.Close()
	if !b.add(c) {
		return
	}
	s, err := net.Dial("tcp", b.target)
	if err != nil {
		return
	}
	defer s.Close()
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		delete(b.open, c)
	}()
	b.mu.Lock()
	b.connects++
	b.mu.Unlock()
	go func() {
		defer c.Close()
		defer s.Close()
		b.answers(c, s)
	}()
	r, first := bufio.NewReaderSize(c, 64<<10), true
	for {
		msg, err := message(r, first)
		if err != nil {
			return
		}
		b.count(msg, first)
		first = false
		if _, err := s.Write(msg); err != nil {
			return
		}
	}
}

// answers passes on what the database says, each piece as much later as set.
func (b *database) answers(c, s net.Conn) {
	type piece struct {
		data []byte
		at   time.Time
	}
	pieces := make(chan piece, 1024)
	go func() {
		defer close(pieces)
		buf := make([]byte, 64<<10)
		for {
			n, err := s.Read(buf)
			if n > 0 {
				pieces <- piece{bytes.Clone(buf[:n]), time.Now().Add(*flagDBDelay)}
			}
			if err != nil {
				return
			}
		}
	}()
	for p := range pieces {
		time.Sleep(time.Until(p.at))
		b.mu.Lock()
		b.in += len(p.data)
		b.mu.Unlock()
		if _, err := c.Write(p.data); err != nil {
			s.Close() // the reader ends
		}
	}
}

// message reads one message of the daemon; the first has no type.
func message(r *bufio.Reader, first bool) ([]byte, error) {
	at := 1
	if first {
		at = 0
	}
	head := make([]byte, at+4)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(head[at:])) - 4
	if n < 0 || n > 64<<20 {
		return nil, fmt.Errorf("a message of %d bytes", n)
	}
	msg := append(head, make([]byte, n)...)
	_, err := io.ReadFull(r, msg[at+4:])
	return msg, err
}

var values = regexp.MustCompile(`VALUES \(.*`)

func (b *database) count(msg []byte, first bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.out += len(msg)
	if first {
		return
	}
	text := ""
	switch msg[0] {
	case 'S':
		b.trips++
	case 'Q':
		b.trips++
		text = string(bytes.TrimRight(msg[5:], "\x00"))
	case 'P': // the statement's name, then its text
		if _, q, ok := bytes.Cut(msg[5:], []byte{0}); ok {
			q, _, _ = bytes.Cut(q, []byte{0})
			text = string(q)
		}
	}
	if text = strings.Join(strings.Fields(text), " "); text != "" {
		b.statements[values.ReplaceAllString(text, "VALUES …")]++
	}
}

// traffic is what went over the wire since the last call.
type traffic struct {
	trips, statements, out, in, connects int
	top                                  []string
}

func (b *database) traffic(turns int) (all traffic) {
	if b == nil {
		return all
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	type row struct {
		text string
		n    int
	}
	var rows []row
	for text, n := range b.statements {
		rows = append(rows, row{text, n})
		all.statements += n
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Or(b.n-a.n, strings.Compare(a.text, b.text)) })
	for _, r := range rows {
		all.top = append(all.top, fmt.Sprintf("%7.2f  %.150s", float64(r.n)/float64(max(1, turns)), r.text))
	}
	all.trips, all.out, all.in, all.connects = b.trips, b.out, b.in, b.connects
	b.trips, b.out, b.in, b.connects, b.statements = 0, 0, 0, 0, map[string]int{}
	return all
}

// waits looks once a second at what the daemon's goroutines that carry turns
// wait for. The clock of a busy machine says how long turns take; this says why.
func (d *daemon) waits() (stop func() string) {
	end, ended := make(chan struct{}), make(chan struct{})
	seen, looks := map[string]int{}, 0
	go func() {
		defer close(ended)
		for {
			select {
			case <-end:
				return
			case <-time.After(time.Second):
			}
			looks++
			for block := range strings.SplitSeq(string(d.grouped()), "\n\n") {
				n := 0
				if _, err := fmt.Sscanf(strings.TrimSpace(block), "%d @", &n); err != nil {
					continue
				}
				if why := waitsFor(block); why != "" {
					seen[why] += n
				}
			}
		}
	}()
	return func() string {
		close(end)
		<-ended
		var rows []string
		for why, n := range seen {
			rows = append(rows, fmt.Sprintf("%8.1f  %s\n", float64(n)/float64(max(1, looks)), why))
		}
		slices.Sort(rows)
		slices.Reverse(rows)
		return fmt.Sprintf("  goroutines of turns, on average of %d looks, waiting for:\n%s", looks, strings.Join(rows, ""))
	}
}

func waitsFor(stack string) string {
	has := func(s string) bool { return strings.Contains(stack, s) }
	of := ""
	switch {
	case has(").submitTask"):
		of = "a request to start: "
	case has("server.(*Executor).Run+"):
		of = "before a turn: "
	case has(").executeTracked"):
		of = "in a turn: "
	case has("server.(*eventWriter).run"):
		of = "the writer of events: "
	case has("server.(*Executor).lease"):
		of = "leases: "
	case has("streamTaskEvents"):
		of = "event streams: "
	default:
		return ""
	}
	switch {
	case has("database/sql.(*DB).conn+"):
		return of + "a free connection"
	case has("lib/pq"):
		return of + "the database's answer"
	case has("eventWriter).Record"), has("eventWriter).FlushTask"):
		return of + "events to be stored"
	case has("model."):
		return of + "the model"
	case has("sync.(*Mutex)"), has("sync.(*RWMutex)"):
		return of + "a lock"
	case has("turnGates"):
		return of + "the turn before it"
	}
	return of + "something else"
}

// databaseUsed says what the turns asked of the database, and fails when that
// is more than allowed.
func (d *daemon) databaseUsed(turns int, now stats) {
	if d.db == nil || turns == 0 {
		return
	}
	n, all := float64(turns), d.db.traffic(turns)
	fmt.Printf("  database, for each turn: %.1f statements, %.1f round trips, %.1f kB to it, %.1f kB from it; %d new connections; %d waits for a free one, %.1f ms each\n",
		float64(all.statements)/n, float64(all.trips)/n, float64(all.out)/n/1024, float64(all.in)/n/1024, all.connects,
		now.PoolWaits, now.PoolWaited*1000/float64(max(1, now.PoolWaits)))
	for _, line := range all.top[:min(len(all.top), 25)] {
		fmt.Println(" ", line)
	}
	if got := float64(all.trips) / n; *flagDBMost > 0 && got > float64(*flagDBMost) {
		d.t.Errorf("a turn takes %.1f round trips to the database, more than %d", got, *flagDBMost)
	}
}
