package model

import "context"

type lostUsageKey struct{}

// WithLostUsage returns a context whose model requests report to fn what the
// provider had counted for an answer that did not come to its end: a stream
// that broke off and was asked for again, or one the caller stopped. Such an
// answer is billed, and Response does not have it. fn must not block.
func WithLostUsage(ctx context.Context, fn func(Usage)) context.Context {
	return context.WithValue(ctx, lostUsageKey{}, fn)
}

// lostUsage reports u when err says that its answer is lost.
func lostUsage(ctx context.Context, err error, u Usage) {
	if fn, _ := ctx.Value(lostUsageKey{}).(func(Usage)); fn != nil && err != nil && u.Total()+u.CacheRead+u.CacheWrite > 0 {
		fn(u)
	}
}
