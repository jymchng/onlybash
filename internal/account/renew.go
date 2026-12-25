package account

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jymchng/onlybash/internal/auth"
)

// Keep renews the login while the daemon runs. It is never waited for, so a
// website that is slow or away delays nothing: the token stays good until its
// own end.
func Keep(ctx context.Context, home string) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if err := renew(ctx, home, time.Now()); err != nil && ctx.Err() == nil {
			slog.Info("the OnlyBash login was not renewed; trying again later", "err", err)
		}
		timer.Reset(time.Hour)
	}
}

// renew gets a new token for a person's that is a week old, and writes down
// what time it is, for a clock that is set back.
func renew(ctx context.Context, home string, now time.Time) error {
	if envToken() != "" {
		return nil
	}
	store := auth.NewStore(home)
	c, a, err := stored(store)
	if err != nil {
		return nil // signed out, or to sign in again: Current says so
	}
	at := a.at(now, c.Seen)
	if at.Sub(a.IssuedAt) < renewAfter {
		if at.Sub(c.Seen) < 6*time.Hour {
			return nil
		}
		return replace(store, c.AccessToken, func(c *auth.Credential) { c.Seen = at.UTC() })
	}
	token, fresh, err := fetch(ctx, "/auth/cli/renew", c.AccessToken, nil)
	if err == nil && (fresh.ID != a.ID || fresh.Kind != Person) {
		err = errAnswer
	}
	if err != nil {
		if at.Sub(c.Seen) >= 6*time.Hour {
			_ = replace(store, c.AccessToken, func(c *auth.Credential) { c.Seen = at.UTC() })
		}
		return err
	}
	return replace(store, c.AccessToken, func(c *auth.Credential) {
		c.AccessToken, c.Email, c.ExpiresAt, c.Seen = token, fresh.Email, fresh.ExpiresAt.UTC(), fresh.IssuedAt.UTC()
	})
}

// replace changes the login only while it is still the one that had old: the
// person may have signed out, or in as somebody else.
func replace(store *auth.Store, old string, change func(*auth.Credential)) error {
	return store.Change(storeKey, func(c *auth.Credential) bool {
		if c.AccessToken != old {
			return false
		}
		change(c)
		return true
	})
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
