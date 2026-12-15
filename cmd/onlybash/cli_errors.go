package main

import (
	"fmt"

	"github.com/jymchng/onlybash/internal/config"
)

// providerNotReadyWarning is the short warning shown when the active provider
// has no key or sign-in. It warns; it does not block the launch, because the
// operator can still switch with /model (to a configured provider) or the
// endpoint may accept a keyless request.
func providerNotReadyWarning(cfg *config.Config) string {
	return fmt.Sprintf("provider %q is not ready (no API key or sign-in) — launched anyway; use /model to pick another, or see `onlybash config providers`", cfg.Provider)
}
