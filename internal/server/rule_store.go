package server

import (
	"errors"
	"slices"
	"sync"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

// ruleStore is where a task's permission prompt can save a rule: the
// settings.local.json of the project whose settings govern the task, so not
// of a worktree made for it. Nil where such a rule would not be read, and on
// a shared server, whose callers name the folder.
func (e *Executor) ruleStore(task *core.Task) runtime.RuleStore {
	x := e.srv.ext
	if x == nil || task.Metadata["bare"] == "true" {
		return nil
	}
	sources := settingSources(task)
	dir := x.projectDir(settingsDir(task))
	if dir == "" || len(sources) > 0 && !slices.Contains(sources, config.SourceLocal) {
		return nil
	}
	return projectRules(dir)
}

type projectRules string

// ruleStoreMu keeps two runs from losing each other's rule: the file is read
// and written again as a whole.
var ruleStoreMu sync.Mutex

func (dir projectRules) File() string {
	if config.LocalSettingsProblem(string(dir)) != "" {
		return ""
	}
	return config.LocalProjectSettingsPath(string(dir))
}

func (dir projectRules) Save(rule string) error {
	ruleStoreMu.Lock()
	defer ruleStoreMu.Unlock()
	if why := config.LocalSettingsProblem(string(dir)); why != "" {
		return errors.New(why)
	}
	_, err := config.EditPermissionRule(config.LocalProjectSettingsPath(string(dir)), "allow", rule, true)
	return err
}
