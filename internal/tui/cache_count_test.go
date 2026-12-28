package tui

import (
	"regexp"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #P131: the line about the cache in /usage, and the same for the status line.
func TestCacheLineOfUsage(t *testing.T) {
	m := effortModel(t, "")
	is := func(name, want string) {
		t.Helper()
		if got := m.cacheText(); !regexp.MustCompile(`^` + want + `$`).MatchString(got) {
			t.Errorf("%s: %s", name, got)
		}
	}
	read := func(read, write float64, ago time.Duration) {
		answered(&m, ago, map[string]any{"cache_read_tokens": read, "cache_write_tokens": write, "input_tokens": 0.0})
	}
	compact := func() {
		m.readContext(&core.Event{Type: "context.compacted", Data: map[string]any{"tokens_after": 900.0}})
	}
	is("before the first request", "no requests yet")
	answered(&m, 0, map[string]any{"cache_read_tokens": 0.0, "cache_write_tokens": 0.0})
	is("nothing in the cache", "not reported by this provider")
	read(0, 10_000, 0)
	read(10_000, 1000, 0)
	read(9_001, 0, 0) // 1,999 tokens less
	is("no miss", `4 requests · 62% read from cache · 19\.0k read · 11\.0k written · 0 misses · warm \(kept 5m, last answer 0s ago\)`)
	read(0, 100_000, 0)
	read(95_000, 0, 6*time.Minute) // 5% less
	is("a miss, and cold", `6 requests · .* · 1 miss \(last \ds ago, 9\.0k tokens read again\) · cold \(kept 5m, last answer 6m.* ago\)`)
	compact()
	compact()
	read(8000, 2000, 0)
	is("a compaction is no miss", `7 requests · .* · 1 miss \(.*\) · 1 expected rebuild \(compaction\) · warm .*`)
	read(10_000, 0, 0)
	is("nor is the answer after it", `8 requests · .* · 1 miss \(.*\) · 1 expected rebuild \(compaction\) · warm .*`)
	if c := m.statusCache(); c["misses"] != 1 || c["expected_rebuilds"] != 1 || c["miss_recache_tokens"] != int64(9001) || c["last_miss_at"] == nil {
		t.Errorf("%v", c)
	}
	m.sessionID = "ses_1"
	m.clearCommand("")
	is("after /clear", "no requests yet")
	if c := m.statusCache(); c["misses"] != 0 || c["last_miss_at"] != nil || c["requests"] != 0 {
		t.Errorf("%v", c)
	}
}
