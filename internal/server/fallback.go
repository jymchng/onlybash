package server

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// fallbackModelKey is task metadata: --fallback-model, comma separated. It
// goes before the setting fallbackModel.
const fallbackModelKey = "fallback_model"

// fallbackModels are the models a turn may go on with when its own is not
// available: at most three, as in Claude Code, and only allowed ones.
// "default" is the default model.
func fallbackModels(task *core.Task) []string {
	st, err := config.LoadSettings(taskFlag(task))
	if err != nil {
		st = &config.Settings{} // reported elsewhere; the flag still counts
	}
	chain := st.FallbackModel
	if flag := task.Metadata[fallbackModelKey]; flag != "" {
		chain = strings.Split(flag, ",")
	}
	var out []string
	for _, m := range chain {
		if m = strings.TrimSpace(m); m == "default" {
			m = st.Model
		}
		if m != "" && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	out = allowedModels(st.AvailableModels, out)
	return out[:min(3, len(out))]
}
