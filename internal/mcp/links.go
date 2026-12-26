package mcp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jymchng/onlybash/internal/errs"
)

// A server can refuse a call until the person has opened a link, for example
// to sign in with somebody else (error -32042). The call is sent again when
// the server says that they are done there, or when they say so.

const (
	linkNeeded = -32042
	maxLinks   = 3 // of one refusal
)

// ErrFinished is why the context of a question with Finish ends.
var ErrFinished = errors.New("the server says that it is finished")

// openLinks asks the person to open what the refused call needs. It reports
// whether to call again.
func (c *Client) openLinks(ctx context.Context, refusal *rpcError) (bool, error) {
	ask, _ := ctx.Value(askerKey{}).(Asker)
	var data struct{ Elicitations []json.RawMessage }
	if json.Unmarshal(refusal.Data, &data) != nil || len(data.Elicitations) == 0 || ask == nil {
		return false, nil
	}
	if len(data.Elicitations) > maxLinks {
		return false, errs.Errorf("the server wants more than %d links to be opened", maxLinks)
	}
	if !c.busy.CompareAndSwap(false, true) {
		return false, nil
	}
	defer c.busy.Store(false)
	for _, raw := range data.Elicitations {
		form, err := parseForm(raw)
		var p struct{ ElicitationID string }
		_ = json.Unmarshal(raw, &p)
		if err == nil && form.Link == nil {
			err = errors.New("there is no link")
		}
		if err != nil {
			return false, errs.Errorf("the server refused the call until a link is opened, and it cannot be: %w", err)
		}
		done := make(chan struct{})
		c.mu.Lock()
		if c.links == nil {
			c.links = map[string]chan struct{}{}
		}
		c.links[p.ElicitationID] = done // before the person can be there
		c.mu.Unlock()
		ok := func() bool {
			defer func() {
				c.mu.Lock()
				if c.links[p.ElicitationID] == done {
					delete(c.links, p.ElicitationID)
				}
				c.mu.Unlock()
			}()
			if _, ok := ask(ctx, form); !ok {
				return false
			}
			if form.Hooked {
				return true // nobody opened it, so nobody is to say that it is done
			}
			ctx, cancel := context.WithCancelCause(ctx)
			defer cancel(nil)
			go func() {
				select {
				case <-done:
					cancel(ErrFinished)
				case <-ctx.Done():
				}
			}()
			_, ok := ask(ctx, &Form{Message: form.Message, Finish: true})
			return ok
		}()
		if !ok {
			return false, nil
		}
	}
	return true, nil
}
