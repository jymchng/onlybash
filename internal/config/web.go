package config

import "github.com/jymchng/onlybash/internal/errs"

// WebAllowed says why `onlybash web` may not run: disableWebUI in the managed
// settings or the person's own, or one of these files that cannot be read. A
// project's files have no say.
func WebAllowed() error {
	for _, path := range []string{ManagedSettingsPath(), SettingsPath()} {
		s, err := readKnown(path)
		if err != nil {
			return errs.Errorf("the browser UI does not start while its settings cannot be read: %w", err)
		}
		if s != nil && s.DisableWebUI != nil && *s.DisableWebUI {
			return errs.Errorf("the browser UI is switched off by disableWebUI in %s", path)
		}
	}
	return nil
}
