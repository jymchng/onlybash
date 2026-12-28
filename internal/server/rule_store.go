package server

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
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

// Edit implements runtime.RuleEditor: a hook changes the person's own settings,
// for this project or for all.
func (dir projectRules) Edit(where, list, rule string, add bool) (string, error) {
	ruleStoreMu.Lock()
	defer ruleStoreMu.Unlock()
	path := config.SettingsPath()
	switch where {
	case "userSettings":
	case "localSettings":
		if why := config.LocalSettingsProblem(string(dir)); why != "" {
			return "", errors.New(why)
		}
		path = config.LocalProjectSettingsPath(string(dir))
	default:
		return "", errs.Errorf("destination %q is not known", where)
	}
	_, err := config.EditPermissionRule(path, list, rule, add)
	return path, err
}

// conversations lists the transcripts of the latest conversations in the
// task's project, for a person whose own computer this is.
func (e *Executor) conversations(task *core.Task) func(context.Context) []string {
	dir := settingsDir(task)
	if e.srv.ext == nil || e.srv.ext.projectDir(dir) == "" {
		return nil
	}
	return func(ctx context.Context) (paths []string) {
		// A session does not know its folder; its turns do.
		list, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{ProjectDir: dir, LatestPerSession: true, Descending: true, Limit: 50})
		if err != nil {
			return nil
		}
		for _, t := range list {
			if f := e.srv.sessionFolder(t.SessionID); f != "" {
				paths = append(paths, filepath.Join(f, "memory", "transcript.json"))
			}
		}
		return paths
	}
}
