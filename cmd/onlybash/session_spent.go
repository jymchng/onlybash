package main

import (
	"context"
	"fmt"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// addSpent puts what a conversation has used into s: the server keeps that
// apart, and what it stores with the conversation stays 0.
func addSpent(ctx context.Context, c *client.Client, s *core.Session) *core.SpendingGroup {
	sum, err := c.ConversationSpending(ctx, s.ID)
	if err != nil { // of a daemon before this version
		return nil
	}
	s.Resources.UsedTokens = sum.Tokens
	if sum.CostUSD != nil {
		s.Resources.UsedCost = *sum.CostUSD
	}
	return sum
}

// spentText is the cost of a sum, nil for one that nobody could tell.
func spentText(sum *core.SpendingGroup) string {
	switch {
	case sum == nil:
		return "unknown (the daemon is older: onlybash restart)"
	case sum.CostUSD == nil:
		return "price unknown"
	case sum.UnpricedTokens > 0:
		return fmt.Sprintf("$%.4f, without %s tokens that have no price", *sum.CostUSD, humanTokens(sum.UnpricedTokens))
	}
	return fmt.Sprintf("$%.4f", *sum.CostUSD)
}
