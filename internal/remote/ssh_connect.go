package remote

import (
	"context"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

// connectWait bounds the whole way to an SSH host: the login, OnlyBash's
// daemon there, and the tunnel.
const connectWait = 2 * time.Minute

// connectSSH is ensureSSH for a request. The connection is made in the
// background: on a slow line it takes longer than one request may, and ending
// it with each of them would mean that it never comes up. ctx ends the wait
// alone, and Close ends both.
func (r *Registry) connectSSH(ctx context.Context, name string, h config.RemoteHost) (*sshTunnel, error) {
	if t := r.tunnel(name); t != nil && t.alive() && sameHost(t.cfg, h) {
		r.touch(t)
		return t, nil
	}
	r.ssh.mu.Lock()
	if r.ssh.life == nil {
		r.ssh.life, r.ssh.end = context.WithCancel(context.Background())
	}
	life := r.ssh.life
	r.ssh.connecting.Add(1)
	r.ssh.mu.Unlock()
	type result struct {
		t   *sshTunnel
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer r.ssh.connecting.Done()
		ctx, cancel := context.WithTimeout(life, connectWait)
		defer cancel()
		t, _, err := r.ensureSSH(ctx, name, h, false)
		if err == nil && life.Err() != nil {
			r.dropTunnel(name, t)
			err = life.Err()
		}
		done <- result{t, err}
	}()
	select {
	case got := <-done:
		return got.t, got.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// endConnecting ends the connections that are being made.
func (r *Registry) endConnecting() {
	r.ssh.mu.Lock()
	if r.ssh.end != nil {
		r.ssh.end()
	}
	r.ssh.life, r.ssh.end = nil, nil
	r.ssh.mu.Unlock()
	r.ssh.connecting.Wait()
}
