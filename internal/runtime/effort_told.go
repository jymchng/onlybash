package runtime

import (
	"sync"

	"github.com/jymchng/onlybash/internal/model"
)

// effortTold are what a person was told of the effort, while this process
// runs: once per conversation, and that a provider takes no level at all once
// for all of them.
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
	session, most := "", ""
	if cfg.Session != nil {
		session = cfg.Session.ID
	}
	if cfg.EffortCap != nil {
		most = cfg.EffortCap(agentModel(cfg))
	}
	if r != nil {
		data := map[string]any{"provider": r.Provider, "model": r.Model, "effort": r.Effort}
		key := r.Provider + "\x00" + r.Model
		if r.Level {
			key += "\x00" + r.Effort + "\x00" + session
			data["reason"] = "level"
			if r.Used != "" {
				data["used"] = r.Used
			}
			if len(r.Takes) > 0 {
				data["takes"] = r.Takes
			}
		}
		if r.Used == "" && most != "" { // no level is sent, so nothing keeps the model below it
			key += "\x00" + session + "\x00" + most
			data["limit"] = most
		}
		once(key, data)
	}
	if want := wantedEffort(cfg); most != "" && want != "" && !model.KnownEffort(want) {
		data := map[string]any{"provider": agentProvider(cfg), "model": name, "effort": want, "reason": "limit", "limit": most}
		if r != nil && r.Used != "" {
			data["used"] = r.Used
		} else if used := taskEffort(cfg); r == nil && used != "" {
			data["used"] = used
		}
		once("limit\x00"+session+"\x00"+name+"\x00"+want+"\x00"+most, data)
	}
}
