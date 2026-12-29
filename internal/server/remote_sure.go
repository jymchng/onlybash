package server

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
)

// How long a request that starts something on a host is sent again while no
// answer comes; tests shorten it.
var (
	sureFor   = 90 * time.Second
	surePause = time.Second
)

// untilAnswered sends a request to host that its key or id makes safe to send
// twice, again until the host answers it. An answer that is lost on the way
// would otherwise leave a session or turn there that nobody here knows of, and
// the model would start the same work once more.
func (h *remoteHub) untilAnswered(ctx context.Context, host string, call func(context.Context, *client.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, sureFor)
	defer cancel()
	sent := false // an earlier one may have arrived
	for pause := surePause; ; pause = min(2*pause, 10*time.Second) {
		c, err := h.reg.ClientContext(ctx, host)
		if err == nil {
			if err = call(ctx, c); !client.Unanswered(err) {
				return err
			}
			var op *net.OpError
			sent = sent || !(errors.As(err, &op) && op.Op == "dial")
		}
		if !sent {
			return err // never reached the host: nothing has started there
		}
		select {
		case <-ctx.Done():
			return mayHaveArrived(err, host)
		case <-time.After(pause):
		}
	}
}

// mayHaveArrived tells the model that no answer is not a refusal.
func mayHaveArrived(err error, host string) error {
	return errs.Errorf("%w. It may have arrived all the same: look there before you send it again (onlybash attach %s:NAME; without a name, onlybash session list on that computer)", err, host)
}
