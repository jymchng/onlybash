package daemon

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/client"
)

// StartedMe asks the daemon that runs whether this process is one that it
// started, or below one. It is false when none runs, or an older one that does
// not tell. Over the daemon's own socket, where there is one, the kernel says
// who asks.
func (m Manager) StartedMe(ctx context.Context) bool {
	st := m.Status(ctx)
	if !st.Running {
		return false
	}
	key, err := m.ControlKey()
	if err != nil {
		return false
	}
	options := []client.Option{client.WithToken(key)}
	path := filepath.Join(m.dir(), "api.sock")
	if _, err := os.Stat(path); err == nil {
		t := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", path)
		}}
		if yes, err := client.New(st.Lock.URL, append(options, client.WithHTTPClient(&http.Client{Transport: t}))...).FromProgram(ctx); err == nil {
			return yes
		}
	}
	yes, err := client.New(st.Lock.URL, options...).FromProgram(ctx)
	return err == nil && yes
}
