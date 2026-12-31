package server

import (
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// Limits is what the settings that hold for a turn let a browser choose.
type Limits struct {
	Models func(all []string) []string // those of all that may be used
	Effort func(model string) string   // the highest effort of a model, "" for any
}

// BrowserLimits are those of the next turn of a conversation, with the files
// of its folder. meta is that turn's (BrowserTurn, NewTurn).
func BrowserLimits(meta map[string]string) (*Limits, error) {
	task := &core.Task{Metadata: meta}
	st, err := config.ModelSettings(settingsDir(task), taskFlag(task))
	if err != nil {
		return nil, errs.Errorf("the settings there cannot be read: %w", err)
	}
	return &Limits{Models: st.AllowedModels, Effort: config.EffortCap(settingsDir(task), ruleSources(task), taskFlag(task))}, nil
}
