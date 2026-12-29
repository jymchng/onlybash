package client

import (
	"bytes"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"time"
)

// overloadRetryLimit bounds how long a request waits for a busy server.
var overloadRetryLimit = 30 * time.Second

// promptRetryLimit is the same for a prompt: its turn takes minutes anyway,
// and somebody who asked it wants it carried out.
var promptRetryLimit = 5 * time.Minute

type promptKey struct{}

// roundTrip sends req, again when the server had too much to do to take it
// (503 overloaded, which it answers before any effect).
func roundTrip(hc *http.Client, req *http.Request) (*http.Response, error) {
	limit := overloadRetryLimit
	if req.Context().Value(promptKey{}) != nil {
		limit = promptRetryLimit
	}
	deadline := time.Now().Add(limit)
	for {
		resp, err := sendOnce(hc, req)
		if err != nil || resp.StatusCode != http.StatusServiceUnavailable {
			return resp, err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		resp.Body = io.NopCloser(bytes.NewReader(body))
		var refusal struct {
			Error struct {
				Code         string `json:"code"`
				RetryAfterMS int    `json:"retry_after_ms"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &refusal) != nil || refusal.Error.Code != "overloaded" {
			return resp, nil
		}
		// Not all at the same moment.
		wait := time.Duration(max(refusal.Error.RetryAfterMS, 100)) * time.Millisecond
		wait = wait/2 + rand.N(wait)
		if req.Body != nil && req.GetBody == nil || time.Now().Add(wait).After(deadline) {
			return resp, nil
		}
		if sleepContext(req.Context(), wait) != nil {
			return resp, nil
		}
		if req.GetBody != nil {
			if req.Body, err = req.GetBody(); err != nil {
				return resp, nil
			}
		}
	}
}
