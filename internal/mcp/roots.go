package mcp

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
)

type rootsKey struct{}

// WithRoots says which folders the servers used with ctx may ask for: the
// project's and those added to it.
func WithRoots(ctx context.Context, folders []string) context.Context {
	return context.WithValue(ctx, rootsKey{}, folders)
}

// setRoots takes the folders of ctx, if it has some, and reports a change.
func (c *Client) setRoots(ctx context.Context) bool {
	folders, ok := ctx.Value(rootsKey{}).([]string)
	if !ok {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.Equal(c.roots, folders) {
		return false
	}
	c.roots = slices.Clone(folders)
	return true
}

func (c *Client) rootList() []map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []map[string]string{}
	for _, dir := range c.roots {
		p := filepath.ToSlash(dir)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p // C:/work
		}
		out = append(out, map[string]string{"uri": (&url.URL{Scheme: "file", Path: p}).String(), "name": filepath.Base(dir)})
	}
	return out
}
