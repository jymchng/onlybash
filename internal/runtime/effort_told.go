package runtime

import (
	"sync"

	"github.com/jymchng/onlybash/internal/model"
)

// effortTold are what a person was told of the effort: by provider, model and
// level, once while this process runs.
var effortTold sync.Map

// tellEffort says that the request went out at another effort than asked for:
// because the provider refused it, or because maxEffortLevel is set and the
// level is one of the person's own, which has no rank.
func (e *EngineImpl) tellEffort(cfg *Config, turn int, name string, r *model.EffortRefusal) {
	once := func(key string, data map[string]any) {
		if _, told := effortTold.LoadOrStore(key, true); !told {
			data["turn"] = turn
			e.emit(cfg, "model.effort_off", data)
		}
	}
	if r != nil {
		data := map[string]any{"provider": r.Provider, "model": r.Model, "effort": r.Effort}
		key := r.Provider + "\x00" + r.Model
		if r.Level {
			key += "\x00" + r.Effort
			data["reason"] = "level"
			if r.Used != "" {
				data["used"] = r.Used
			}
			if len(r.Takes) > 0 {
				data["takes"] = r.Takes
			}
		}
		once(key, data)
	}
	want := wantedEffort(cfg)
	if want == "" || model.KnownEffort(want) || cfg.EffortCap == nil {
		return
	}
	if most := cfg.EffortCap(agentModel(cfg)); most != "" {
		data := map[string]any{"provider": agentProvider(cfg), "model": name, "effort": want, "reason": "limit", "limit": most}
		if used := taskEffort(cfg); used != "" {
			data["used"] = used
		}
		once("limit\x00"+name+"\x00"+want+"\x00"+most, data)
	}
}
