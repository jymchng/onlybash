package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jymchng/onlybash/internal/core"
)

var errOldDaemon = errors.New("the running daemon is too old for it; run: onlybash restart")

// Spending returns what was spent in the last days, today included, or
// ever when days is not positive (PRD-078); in the project of a folder, or in
// all when that is empty.
func (c *Client) Spending(ctx context.Context, days int, project string) (*core.SpendingReport, error) {
	var out core.SpendingReport
	last := "all"
	if days > 0 {
		last = strconv.Itoa(days)
	}
	path := "/v1/spending?days=" + last
	if project != "" {
		path += "&project=" + url.QueryEscape(project)
	}
	err := c.do(ctx, "GET", path, nil, &out)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return nil, errOldDaemon
	}
	if err != nil {
		return nil, err
	}
	if project != "" && out.Project == "" { // it counted every project
		return nil, errOldDaemon
	}
	return &out, nil
}
