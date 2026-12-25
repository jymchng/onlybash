package model

import (
	"context"
	"net/http"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
)

type betasKey struct{}

// WithBetas returns ctx carrying the beta features that --betas names, for
// the requests to an Anthropic-style API made under it.
func WithBetas(ctx context.Context, betas string) context.Context {
	if betas == "" {
		return ctx
	}
	return context.WithValue(ctx, betasKey{}, betas)
}

// addBetas puts them behind those the header has from the settings.
func addBetas(r *http.Request) {
	add, _ := r.Context().Value(betasKey{}).(string)
	if add == "" {
		return
	}
	if have := strings.TrimSpace(r.Header.Get("anthropic-beta")); have != "" {
		add = have + "," + add
	}
	calls.SetHeader(r.Header, "anthropic-beta", add)
}
