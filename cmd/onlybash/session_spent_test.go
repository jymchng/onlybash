package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// `onlybash session get` said 0 tokens and $0.0000 of every conversation.
func TestSessionGetSaysWhatWasSpent(t *testing.T) {
	_, url, session := goalFlowServer(t, model.NewFake(nil))
	for _, c := range []struct {
		add  core.Spending
		want string
	}{
		{core.Spending{}, "tokens     0\n  spent      $0.0000\n"},
		{core.Spending{InputTokens: 1000, UnpricedTokens: 1000}, "tokens     1000\n  spent      price unknown\n"},
		{core.Spending{CacheReadTokens: 2000, CostUSD: 0.25}, "tokens     3000\n  spent      $0.2500, without 1.0k tokens that have no price\n"},
	} {
		c.add.Day, c.add.Session = "2026-12-29", session
		if err := flowStore.AddSpending(context.Background(), c.add); err != nil {
			t.Fatal(err)
		}
		var out, errs bytes.Buffer
		if code := sessionGet([]string{"--server", url, session}, &out, &errs); code != exitOK || !strings.HasSuffix(out.String(), c.want) {
			t.Errorf("%d %q %q, want %q", code, out.String(), errs.String(), c.want)
		}
	}
	var out bytes.Buffer
	if sessionGet([]string{"--server", url, "--json", session}, &out, &out); !strings.Contains(out.String(), `"used_tokens": 3000`) {
		t.Errorf("%s", out.String())
	}
}
