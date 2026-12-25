package sandbox

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An allowed name that leads to this computer does not open it.
func TestProxyOwnAddress(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	_, port, _ := net.SplitHostPort(addr)
	for _, c := range []struct {
		named, ok bool
		addr      string
	}{{false, false, addr}, {true, true, addr}, {false, true, "localhost:" + port}} {
		p := newProxy(func(string, uint16) (bool, error) { return c.named, nil })
		conn, err := p.dial(context.Background(), "tcp", c.addr)
		if (err == nil) != c.ok || !c.ok && !errors.Is(err, errOwnAddress) {
			t.Errorf("%+v: %v", c, err)
		}
		if conn != nil {
			_ = conn.Close()
		}
		p.close()
	}
}
