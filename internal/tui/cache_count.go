package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/i18n"
)

// cacheCount is what this session saw of the provider's prompt cache, for the
// line in /usage.
type cacheCount struct {
	misses, rebuilds int
	missed           time.Time // the last miss
	again            int64     // tokens that misses had the provider read again
	compacted        int64     // cached before the compaction that the next answer follows
}

// cacheMissed reports whether an answer read much less from the cache than the
// one before left there: more than 5% and 2,000 tokens, as in Claude Code.
func cacheMissed(had, read int64) bool { return had-read >= 2000 && had-read > had/20 }

// noteCompacted keeps how much was in the cache: what a shorter conversation
// loses of it is no miss.
func (m *model) noteCompacted() {
	if m.answered != nil && m.answered.cached > 0 {
		m.status.cache.compacted = m.answered.cached
	}
	m.answered = nil
}

// noteCache compares an answer with the one before it. Call it before noteAnswer.
func (m *model) noteCache(read int64) {
	c := &m.status.cache
	if c.compacted > 0 {
		if cacheMissed(c.compacted, read) {
			c.rebuilds++
		}
		c.compacted = 0
		return
	}
	if a := m.answered; a != nil && cacheMissed(a.cached, read) {
		c.misses, c.missed, c.again = c.misses+1, time.Now(), c.again+a.cached-read
	}
}

// cacheText is the line in /usage, with Claude Code's parts: how many requests,
// the share from the cache, misses, rebuilds after a compaction, warm or cold.
func (m *model) cacheText() string {
	text := promptCacheText(m.promptIn, m.promptCacheRead, m.promptCacheWrite)
	if m.promptCacheRead+m.promptCacheWrite == 0 {
		return text
	}
	c, parts := &m.status.cache, []string{i18n.N(m.statusRequests, "%d request", "%d requests"), text}
	ago := func(t time.Time) string { return shortDuration(max(0, time.Since(t)).Round(time.Second)) }
	miss := i18n.N(c.misses, "%d miss", "%d misses")
	if c.misses > 0 {
		miss += i18n.F(" (last %s ago, %s tokens read again)", ago(c.missed), humanTokens(c.again))
	}
	parts = append(parts, miss)
	if c.rebuilds > 0 {
		parts = append(parts, i18n.N(c.rebuilds, "%d expected rebuild (compaction)", "%d expected rebuilds (compaction)"))
	}
	if a := m.answered; a != nil && a.cached > 0 {
		life, state, ttl := cacheLife(switchSettings(), a.provider), i18n.T("warm"), "5m"
		if life >= time.Hour {
			ttl = fmt.Sprintf("%dh", life/time.Hour)
		}
		if time.Since(a.at) >= life {
			state = i18n.T("cold")
		}
		parts = append(parts, i18n.F("%s (kept %s, last answer %s ago)", state, ttl, ago(a.at)))
	}
	return strings.Join(parts, " · ")
}

// missFields adds what the status line's prompt_cache says of misses.
func (c *cacheCount) missFields(to map[string]any) {
	to["misses"], to["expected_rebuilds"], to["miss_recache_tokens"], to["last_miss_at"] = c.misses, c.rebuilds, c.again, nil
	if c.misses > 0 {
		to["last_miss_at"] = c.missed.Unix()
	}
}
