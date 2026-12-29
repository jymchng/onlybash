package client

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"testing"
)

func TestUnanswered(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{errors.New("no agent"), false},
		{&GoneError{errCutOff}, false},
		{&APIError{Status: 502, Code: "remote_host"}, true},
		{&APIError{Status: 502, Code: "Bad Gateway"}, true},
		{&APIError{Status: 503, Code: "no_provider"}, false},
		{&APIError{Status: 409, Code: "conflict"}, false},
		{&APIError{Status: 401, Code: "Unauthorized"}, false},
		{fmt.Errorf("send: %w", &url.Error{Op: "Post", Err: context.DeadlineExceeded}), true},
		{context.DeadlineExceeded, true},
	} {
		if got := Unanswered(c.err); got != c.want {
			t.Errorf("%v: %t", c.err, got)
		}
	}
}
