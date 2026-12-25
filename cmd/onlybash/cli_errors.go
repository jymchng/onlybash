package main

import (
	"fmt"

	"github.com/jymchng/onlybash/internal/auth"
	"github.com/jymchng/onlybash/internal/config"
)

// providerNotReadyWarning is the short warning shown when the active provider
// has no key or sign-in. It warns; it does not block the launch, because the
// operator can still switch with /model (to a configured provider) or the
// endpoint may accept a keyless request.
func providerNotReadyWarning(cfg *config.Config) string {
	return fmt.Sprintf("provider %s is not ready. %s · or pick another with /model", auth.Shown(cfg.Provider), cfg.ProviderProblem(cfg.Provider))
}
