package client

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jymchng/onlybash/internal/core"
)

// Spending returns what was spent in the last days, today included, or
// ever when days is not positive (PRD-078).
func (c *Client) Spending(ctx context.Context, days int) (*core.SpendingReport, error) {
	var out core.SpendingReport
	last := "all"
	if days > 0 {
		last = strconv.Itoa(days)
	}
	err := c.do(ctx, "GET", "/v1/spending?days="+last, nil, &out)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return nil, errors.New("the running daemon is too old for it; run: onlybash restart")
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}
