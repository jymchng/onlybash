package server

import (
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// fallbackModelKey is task metadata: --fallback-model, comma separated. It
// goes before the setting fallbackModel.
const fallbackModelKey = "fallback_model"

func fallbackModels(task *core.Task) []string {
	st, err := config.LoadSettings(taskFlag(task))
	if err != nil {
		st = &config.Settings{} // reported elsewhere; the flag still counts
	}
	return st.FallbackChain(task.Metadata[fallbackModelKey])
}
