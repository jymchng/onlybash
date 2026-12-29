package store

import (
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// errDecided refuses a second decision: two terminals and a browser may show
// the same question, and whoever answers first decides.
func errDecided(a *core.Approval) error {
	return errs.Errorf("approval already %s: %w", a.State, ErrConflict)
}
