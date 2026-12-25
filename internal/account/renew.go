package account

import (
	"context"
	"errors"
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
	var before time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		now := time.Now()
		if err := renew(ctx, home, now, steady(before, now, now.Sub(before))); err != nil && ctx.Err() == nil {
			slog.Info("the OnlyBash login was not renewed; trying again later", "err", err)
		}
		before = now
		timer.Reset(time.Hour)
	}
}

// steady reports whether the clock went on as time did since before. A clock
// that jumped is believed when it still says so an hour later.
func steady(before, now time.Time, passed time.Duration) bool {
	return !before.IsZero() && (now.Round(0).Sub(before.Round(0))-passed).Abs() < 10*time.Minute
}

// renew gets a new token for a person's that is a week old. With a steady
// clock it also writes down what time it is, for one that is set back later.
func renew(ctx context.Context, home string, now time.Time, steady bool) error {
	store := auth.NewStore(home)
	c, a, err := stored(store)
	if err != nil {
		return nil // signed out, or to sign in again: Current says so
	}
	at := a.at(now, c.Seen)
	if at.Sub(a.IssuedAt) >= renewAfter {
		var token string
		var fresh *Account
		token, fresh, err = fetch(ctx, "/auth/cli/renew", c.AccessToken, nil)
		switch {
		case err != nil:
		case fresh.ID != a.ID || fresh.Kind != Person:
			err = errAnswer
		case !fresh.ExpiresAt.After(a.ExpiresAt):
			err = errors.New("the website gave a login that ends before the one there is") // its clock is wrong
		default:
			return replace(store, c.AccessToken, func(c *auth.Credential) {
				c.AccessToken, c.Email, c.ExpiresAt, c.Seen = token, fresh.Email, fresh.ExpiresAt.UTC(), fresh.IssuedAt.UTC()
			})
		}
	}
	if steady && (at.Sub(c.Seen) >= 6*time.Hour || !at.Before(a.ExpiresAt) && c.Seen.Before(a.ExpiresAt)) {
		if err := replace(store, c.AccessToken, func(c *auth.Credential) { c.Seen = at.UTC() }); err != nil {
			return err
		}
	}
	return err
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
