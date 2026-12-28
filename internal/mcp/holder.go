package mcp

// hold notes that holder uses the connection. The caller has m.mu.
func (c *conn) hold(holder string) {
	if holder == "" {
		return
	}
	if c.holders == nil {
		c.holders = map[string]bool{}
	}
	c.holders[holder] = true
}

// Leave ends the use that holder made of agents' own servers. The connections
// that nobody else holds are closed.
func (m *Manager) Leave(holder string) {
	var last []*conn
	m.mu.Lock()
	for key, c := range m.conns {
		if !c.holders[holder] {
			continue
		}
		if delete(c.holders, holder); len(c.holders) == 0 {
			delete(m.conns, key)
			last = append(last, c)
		}
	}
	m.mu.Unlock()
	for _, c := range last {
		c.close()
	}
}

func (c *conn) close() {
	if stop := c.stop.Load(); stop != nil {
		(*stop)()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.client != nil {
		_ = c.client.Close()
		c.client = nil
	}
}
