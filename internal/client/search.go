package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// ErrSearchUnsupported is returned by SearchSessions when the server is from
// before the search (PRD-077).
var ErrSearchUnsupported = errors.New("this server cannot search messages")

// SearchSessions looks for query in what was said in the sessions ids, in
// that order, and calls visit with each line of the answer as it comes.
// Cancel ctx to stop the server's reading.
func (c *Client) SearchSessions(ctx context.Context, query string, ids []string, visit func(core.SearchLine)) error {
	return c.search(ctx, map[string]any{"query": query, "session_ids": ids}, visit)
}

// SearchSeen is SearchSessions in what a person sees of the prompts: not in
// what a run added to them for the model. An older server refuses it.
func (c *Client) SearchSeen(ctx context.Context, query string, ids []string, visit func(core.SearchLine)) error {
	return c.search(ctx, map[string]any{"query": query, "session_ids": ids, "seen": true}, visit)
}

func (c *Client) search(ctx context.Context, body map[string]any, visit func(core.SearchLine)) error {
	const path = "/v1/sessions/search"
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL()+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/json")
	calls.SetHeader(req.Header, "Accept", "application/x-ndjson")
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	hc := *c.http
	hc.Timeout = 0 // it lasts as long as the reading
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return ErrSearchUnsupported
	case resp.StatusCode >= 400:
		return decodeError(resp)
	}
	for dec := json.NewDecoder(c.answer(resp.Body)); ; {
		var l core.SearchLine
		if err := dec.Decode(&l); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return errs.Errorf("the answer was cut off: %w", err)
		}
		visit(l)
		if l.Done {
			return nil
		}
	}
}
