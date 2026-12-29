package remote

import (
	"bytes"
	"sync"
)

const (
	maxSSHAnswer = 1 << 20  // a version, an address and a key
	maxSSHSaid   = 64 << 10 // ssh's own messages, of which the start is shown
)

// capped keeps the first bytes that a program writes. over is called once when
// there are more; without it the rest is dropped.
type capped struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	most int
	over func()
	cut  bool
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	room := c.most - c.buf.Len()
	if len(p) > room && !c.cut {
		if c.cut = true; c.over != nil {
			c.over()
		}
	}
	c.buf.Write(p[:min(len(p), room)])
	return len(p), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// short bounds a name that a host gives.
func short(s string) string {
	if r := []rune(s[:min(len(s), 400)]); len(r) > 100 {
		return string(r[:100]) + "…"
	}
	return s[:min(len(s), 400)]
}
