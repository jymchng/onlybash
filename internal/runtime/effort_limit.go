package runtime

import (
	"sync"

	"github.com/jymchng/onlybash/internal/model"
)

// effortLimit is the highest level the settings let a model have, "" for none.
func effortLimit(cfg *Config, id string) string {
	if cfg.EffortCap == nil {
		return ""
	}
	return cfg.EffortCap(id)
}

// extraEffortTold are the conversations that know what the limit takes out of
// ONLYBASH_EXTRA_BODY.
var extraEffortTold sync.Map

// tellExtraEffort says, once in a conversation while this process runs, that
// a level of ONLYBASH_EXTRA_BODY is above the limit and is not sent.
func (e *EngineImpl) tellExtraEffort(cfg *Config, turn int, req *model.Request) {
	level := model.ExtraEffortDropped(req.EffortCap)
	if level == "" || cfg.Session == nil {
		return
	}
	if _, told := extraEffortTold.LoadOrStore(cfg.Session.ID, true); !told {
		e.emit(cfg, "model.effort_limited", map[string]any{"turn": turn, "model": req.Model, "effort": level, "limit": req.EffortCap})
	}
}
