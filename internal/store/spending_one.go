package store

import (
	"context"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// ConversationSpending implements SpendingStore.
func (m *Memory) ConversationSpending(ctx context.Context, session string) (sum core.Spending, err error) {
	if err := ctx.Err(); err != nil {
		return sum, err
	}
	b := &m.spending
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return sum, b.err
	}
	for _, s := range b.rows.list {
		if session != "" && s.Session == session {
			sum.Add(*s)
		}
	}
	return sum, nil
}

// ConversationSpending implements SpendingStore.
func (p *Postgres) ConversationSpending(ctx context.Context, session string) (s core.Spending, err error) {
	err = p.db.QueryRowContext(ctx, `SELECT COALESCE(sum(input), 0)::bigint, COALESCE(sum(output), 0)::bigint, COALESCE(sum(cache_read), 0)::bigint,
			COALESCE(sum(cache_write), 0)::bigint, COALESCE(sum(usd), 0)::double precision, COALESCE(sum(unpriced), 0)::bigint
		FROM spending_sessions WHERE session = $1 AND session <> ''`, session).
		Scan(&s.InputTokens, &s.OutputTokens, &s.CacheReadTokens, &s.CacheWriteTokens, &s.CostUSD, &s.UnpricedTokens)
	if err != nil {
		return core.Spending{}, errs.Errorf("spending: %w", err)
	}
	return s, nil
}
