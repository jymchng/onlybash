package main

import (
	"context"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// renamedOnHost finds the session of a host by the name it has here. The list
// on this computer keeps the name that the session was started with, so after
// a /rename there the name it shows matched nothing.
func renamedOnHost(ctx context.Context, c *client.Client, name string, there []*core.Session) *core.Session {
	host := c.RemoteHost()
	if host == "" {
		return nil
	}
	here, err := c.OnThisComputer().ListSessions(ctx, nil)
	if err != nil {
		return nil
	}
	id := ""
	for _, s := range here {
		if s.Remote != nil && s.Remote.Host == host && strings.EqualFold(s.Title, name) {
			if id != "" {
				return nil // two of that name
			}
			id = s.Remote.SessionID
		}
	}
	for _, s := range there {
		if id != "" && s.ID == id {
			return s
		}
	}
	return nil
}
