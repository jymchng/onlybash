package runtime

import (
	"testing"
	"time"
)

func TestLargeWorkflow(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		many, agents, ended int
		tokens              int64
		want                bool
	}{
		{25, 25, 0, 0, false}, {25, 26, 0, 0, true}, {5, 6, 0, 0, true},
		{25, 10, 1, 140_000, false}, {25, 10, 1, 160_000, true}, {25, 1, 0, 1_600_000, true},
		{0, 100, 1, 9_000_000, false}, // ultracode
	} {
		s := &scriptRun{many: c.many, info: ScriptInfo{Tokens: c.tokens, Agents: make([]ScriptAgent, c.agents)}}
		for i := range c.ended {
			s.info.Agents[i].EndedAt = &now
		}
		if got := s.snapshot(false).Large; got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
