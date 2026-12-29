package update

import (
	"context"
	"strconv"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// The channels of settings autoUpdatesChannel, Claude Code's.
const (
	Latest = "latest"
	Stable = "stable"
)

// stableAge is how old a release is before the stable channel has it. Claude
// Code's is "typically about one week old".
const stableAge = 7 * 24 * time.Hour

const releasePages = 10

// Wanted is the release to install from a channel ("" for latest). One below
// a version of lows is an error; as in Claude Code, one that is no version
// counts for nothing.
func Wanted(ctx context.Context, channel string, lows ...string) (*Release, error) {
	get := latest
	switch channel {
	case "", Latest:
	case Stable:
		get = stable
	default:
		return nil, errs.Errorf("autoUpdatesChannel: %q is not valid (want latest or stable); nothing was changed", channel)
	}
	rel, err := get(ctx)
	if err != nil {
		return nil, err
	}
	for _, low := range lows {
		if _, ok := parse(low); ok && Newer(low, rel.Tag) {
			return nil, errs.Errorf("%s is older than %s, the oldest version that the settings allow; nothing was changed", rel.Tag, low)
		}
	}
	return rel, nil
}

// stable returns the newest release that is at least stableAge old.
func stable(ctx context.Context) (*Release, error) {
	var best *Release
	for page := 1; best == nil && page <= releasePages; page++ {
		var list []Release
		if err := ask(ctx, "?per_page=100&page="+strconv.Itoa(page), &list); err != nil {
			return nil, err
		}
		for i := range list {
			r := &list[i]
			if _, ok := parse(r.Tag); !ok || r.Draft || r.Early || r.At.IsZero() || time.Since(r.At) < stableAge {
				continue
			}
			if best == nil || Newer(r.Tag, best.Tag) {
				best = r
			}
		}
		if len(list) == 0 {
			break
		}
	}
	if best == nil {
		return nil, errs.Errorf("no release is a week old, so the stable channel is empty; nothing was changed. To take the newest one, set autoUpdatesChannel to latest")
	}
	return best, nil
}
