//go:build load && linux

package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// conn is one client connection. It speaks just enough HTTP/1.1 to be much
// cheaper than the server it measures: both share the machine.
type conn struct {
	addr, token string
	c           net.Conn
	r           *bufio.Reader
	body        []byte // of the last answer
	req         []byte
	limit       time.Duration
}

func (c *conn) close() {
	if c.c != nil {
		_ = c.c.Close()
		c.c = nil
	}
}

// send writes a request, over a new connection if there is none.
func (c *conn) send(method, path, body string) error {
	if c.c == nil {
		nc, err := net.DialTimeout("tcp", c.addr, 10*time.Second)
		if err != nil {
			return err
		}
		c.c, c.r = nc, bufio.NewReaderSize(nc, 8<<10)
	}
	b := append(c.req[:0], method...)
	b = append(append(b, ' '), path...)
	b = append(append(b, " HTTP/1.1\r\nHost: "...), c.addr...)
	b = append(append(b, "\r\nAuthorization: Bearer "...), c.token...)
	if body != "" {
		b = append(b, "\r\nContent-Type: application/json\r\nContent-Length: "...)
		b = strconv.AppendInt(b, int64(len(body)), 10)
	}
	b = append(append(b, "\r\n\r\n"...), body...)
	c.req = b
	limit := c.limit
	if limit == 0 {
		limit = 60 * time.Second
	}
	_ = c.c.SetDeadline(time.Now().Add(limit))
	_, err := c.c.Write(b)
	return err
}

// head reads the status and the headers. length is -1 for a chunked body.
func (c *conn) head() (status, length int, err error) {
	line, err := c.r.ReadSlice('\n')
	if err != nil {
		return 0, 0, err
	}
	if len(line) < 12 {
		return 0, 0, fmt.Errorf("answer %q", line)
	}
	status, _ = strconv.Atoi(string(line[9:12]))
	for {
		if line, err = c.r.ReadSlice('\n'); err != nil {
			return 0, 0, err
		}
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 {
			return status, length, nil
		}
		if v, ok := bytes.CutPrefix(line, []byte("Content-Length: ")); ok {
			length, _ = strconv.Atoi(string(v))
		} else if bytes.HasPrefix(line, []byte("Transfer-Encoding: chunked")) {
			length = -1
		}
	}
}

// chunk appends the next chunk to body; false is the end.
func (c *conn) chunk() (bool, error) {
	line, err := c.r.ReadSlice('\n')
	if err != nil {
		return false, err
	}
	n, err := strconv.ParseInt(string(bytes.TrimRight(line, "\r\n")), 16, 64)
	if err != nil {
		return false, err
	}
	if err := c.take(int(n)); err != nil {
		return false, err
	}
	_, err = c.r.Discard(2)
	return n > 0, err
}

func (c *conn) take(n int) error {
	at := len(c.body)
	if cap(c.body) < at+n {
		c.body = append(make([]byte, 0, 2*(at+n)), c.body...)
	}
	c.body = c.body[:at+n]
	_, err := io.ReadFull(c.r, c.body[at:])
	return err
}

// do sends one request and reads the whole answer.
func (c *conn) do(method, path, body string) error {
	err := c.try(method, path, body)
	if err != nil {
		c.close()
	}
	return err
}

var errStatus = errors.New("status")

func (c *conn) try(method, path, body string) error {
	if err := c.send(method, path, body); err != nil {
		return err
	}
	status, length, err := c.head()
	if err != nil {
		return err
	}
	c.body = c.body[:0]
	if length >= 0 {
		err = c.take(length)
	} else {
		for more := true; more && err == nil; {
			more, err = c.chunk()
		}
	}
	if err == nil && status >= 300 {
		err = fmt.Errorf("%w %d: %.200s", errStatus, status, c.body)
	}
	return err
}

// watch opens a stream and reads it until it ends, counting what arrives.
func (c *conn) watch(path string, opened func(), got func(int)) error {
	defer c.close()
	c.limit = time.Hour
	if err := c.send("GET", path, ""); err != nil {
		return err
	}
	status, _, err := c.head()
	if err != nil || status != 200 {
		return fmt.Errorf("stream: status %d, %v", status, err)
	}
	opened()
	for {
		c.body = c.body[:0]
		more, err := c.chunk()
		if err != nil || !more {
			return err
		}
		got(len(c.body))
	}
}

// field is the string value of the first "name":"…" in the answer.
func (c *conn) field(name string) string {
	_, rest, ok := bytes.Cut(c.body, []byte(`"`+name+`":"`))
	if !ok {
		return ""
	}
	v, _, _ := bytes.Cut(rest, []byte(`"`))
	return string(v)
}
