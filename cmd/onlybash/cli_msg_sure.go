package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
)

// How long a message to another computer is sent again while no answer comes;
// tests shorten it.
var (
	msgSureFor = 90 * time.Second
	msgPause   = time.Second
)

// untilAnswered repeats send, which its key or id makes safe to repeat, until
// the host answers: a script that is told of an error would send the message
// once more, and the agent there would do the work twice.
func untilAnswered(ctx context.Context, host, name string, stderr io.Writer, send func() error) error {
	end := time.Now().Add(msgSureFor)
	for n, pause := 0, msgPause; ; n, pause = n+1, min(2*pause, 10*time.Second) {
		err := send()
		if !client.Unanswered(err) || ctx.Err() != nil {
			return err
		}
		if time.Now().Add(pause).After(end) {
			return mayHaveArrived(err, host, name)
		}
		if n == 0 {
			fmt.Fprintf(stderr, "onlybash: no answer from %s; the message is sent again until one comes, and counts once\n", host)
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
	}
}

func mayHaveArrived(err error, host, name string) error {
	return errs.Errorf("%w. It may have arrived all the same: look there before you send it again (onlybash attach %s:%s)", err, host, name)
}
