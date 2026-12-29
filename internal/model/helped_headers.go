package model

import (
	"context"
	"io"
	"net/http"

	"github.com/jymchng/onlybash/internal/calls"
)

// HeaderSource gives headers that a command of the person prints
// (customHeadersHelper) for requests to a model.
type HeaderSource interface {
	// Headers are those for the next request; none when there are none.
	Headers(ctx context.Context) (map[string]string, error)
	// Renewed are new ones after a server refused old; false when there are
	// no others.
	Renewed(ctx context.Context, old map[string]string) (map[string]string, bool)
}

// ClientWithHeaders is the client for requests that carry the headers of src.
// It follows no redirect: they are for the server that was asked.
func ClientWithHeaders(src HeaderSource) *http.Client {
	return staying(&http.Client{Transport: &headed{src: src, next: modelTransport}})
}

type headed struct {
	src  HeaderSource
	next http.RoundTripper
}

func (h *headed) RoundTrip(req *http.Request) (*http.Response, error) {
	set, err := h.src.Headers(req.Context())
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	resp, err := h.next.RoundTrip(withHeaders(req, set))
	if err != nil || resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden || req.Body != nil && req.GetBody == nil {
		return resp, err
	}
	set, ok := h.src.Renewed(req.Context(), set)
	if !ok {
		return resp, nil
	}
	again := withHeaders(req, set)
	if req.Body != nil {
		if again.Body, err = req.GetBody(); err != nil {
			return resp, nil
		}
	}
	_, _ = io.CopyN(io.Discard, resp.Body, 4096)
	_ = resp.Body.Close()
	return h.next.RoundTrip(again)
}

// withHeaders is req with the headers; a transport must leave req as it is.
func withHeaders(req *http.Request, set map[string]string) *http.Request {
	out := req.Clone(req.Context())
	for k, v := range set {
		calls.SetHeader(out.Header, k, v)
	}
	return out
}
