package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jymchng/onlybash/internal/core"
)

// Spending returns what was spent in the last days, today included (PRD-078).
func (c *Client) Spending(ctx context.Context, days int) (*core.SpendingReport, error) {
	var out core.SpendingReport
	err := c.do(ctx, "GET", fmt.Sprintf("/v1/spending?days=%d", days), nil, &out)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return nil, errors.New("the running daemon is too old for it; run: onlybash restart")
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}
