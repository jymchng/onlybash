package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// TakesFiles reports whether the server takes pictures and files for a prompt
// from another computer.
func (c *Client) TakesFiles(ctx context.Context) bool {
	info, err := c.RuntimeInfo(ctx)
	return err == nil && slices.Contains(info.Capabilities, "files")
}

// SendPicture gives the server a picture for the pasted_images of a prompt.
// name is 32 hex digits; the same one again replaces it.
func (c *Client) SendPicture(ctx context.Context, name string, data []byte) error {
	return c.putBytes(ctx, "/v1/pictures/"+name, data, &struct{}{})
}

// SendFile gives the server a file for the agent to read and returns its path
// there. id is as in SendPicture.
func (c *Client) SendFile(ctx context.Context, id, name string, data []byte) (path string, err error) {
	var out struct {
		Path string `json:"path"`
	}
	if err := c.putBytes(ctx, "/v1/files/"+id+"?name="+url.QueryEscape(name), data, &out); err != nil {
		return "", err
	}
	if out.Path == "" {
		return "", errs.Errorf("the answer names no path")
	}
	return out.Path, nil
}

func (c *Client) putBytes(ctx context.Context, path string, data []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.BaseURL()+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/octet-stream")
	if c.token != "" {
		calls.SetHeader(req.Header, "Authorization", "Bearer "+c.token)
	}
	sayProgram(req)
	c.setTerminal(req)
	hc := *c.http
	hc.Timeout = 90 * time.Second
	// The person chose where the bytes go: no redirect takes them elsewhere.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return decodeError(resp)
	}
	if resp.StatusCode >= 300 {
		return errs.Errorf("the server answered with a redirect (%d), which is not followed", resp.StatusCode)
	}
	if err := json.NewDecoder(c.answer(resp.Body)).Decode(out); err != nil {
		return errs.Errorf("decode the answer: %w", err)
	}
	return nil
}
