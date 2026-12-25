package runtime

import (
	"encoding/json"
	"os"
	"slices"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
)

// reviewChoices are the level and the limit that a person typed for
// /code-review last. They count until others are typed, or "default".
type reviewChoices struct {
	Level string `json:"level,omitempty"`
	Most  string `json:"max_findings,omitempty"`
}

func readReviewChoices(file string) (c reviewChoices) {
	raw, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return reviewChoices{}
	}
	if !slices.Contains(config.EffortLevels, c.Level) {
		c.Level = ""
	}
	if c.Most == "default" || !findingsLimit.MatchString(c.Most) {
		c.Most = ""
	}
	return c
}

// recall fills in what was typed last and notes what is typed now. Only a
// person at a terminal changes what is remembered. It returns what a has from
// last time, for the person.
func (a *reviewArgs) recall(cfg *Config) (reused []string) {
	if cfg.ReviewChoices == "" {
		return nil
	}
	was := readReviewChoices(cfg.ReviewChoices)
	now := was
	switch {
	case a.forget:
		now.Level = ""
	case a.effort != "":
		now.Level = a.effort
	case was.Level != "" && !taskFlag(cfg, EffortFixedKey):
		a.effort = was.Level
		reused = append(reused, a.effort+" effort")
	}
	switch {
	case a.most == "default":
		now.Most = ""
	case a.most != "":
		now.Most = a.most
	case was.Most != "":
		a.most = was.Most
		reused = append(reused, "--max-findings "+a.most)
	}
	if now != was && taskFlag(cfg, "interactive") {
		if raw, err := json.Marshal(now); err == nil {
			_ = disk.Replace(cfg.ReviewChoices, raw, 0o600) // a wish, not worth failing for
		}
	}
	return reused
}
