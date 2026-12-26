package server

import (
	"context"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/importing"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// outputStyle gives a run of a main conversation its output style. A subagent
// has instructions of its own, and so has a phase of goal-max.
func (e *Executor) outputStyle(ctx context.Context, task *core.Task, session *core.Session, cfg *runtime.Config) {
	if x := e.srv.ext; x == nil || !x.localProjects || task.ParentTaskID != "" || task.Metadata[core.MetaWorkflowRunID] != "" {
		return
	}
	dir := settingsDir(task)
	name, args := skills.CutCommand(cfg.Prompt)
	ours := (name == "/output-style" || name == "/skill-doctor" || name == "/import") && e.srv.ext.typedHere(task) && task.Metadata["disable_skills"] != "true"
	for i := range cfg.Skills {
		ours = ours && "/"+cfg.Skills[i].Name != name
	}
	if ours && name == "/import" {
		cfg.Reply = importing.Listing(dir, args)
		return
	}
	if ours && name == "/skill-doctor" {
		cfg.Reply = skills.CostReport(cfg.Skills, config.SkillUses())
		return
	}
	if ours { // the terminal app does this itself; -p sends it on
		text, err := config.OutputStyleCommand(dir, args)
		if err != nil {
			text = err.Error()
		}
		cfg.Reply = text
		return
	}
	sources, flag := ruleSources(task), taskFlag(task)
	if task.Metadata[safeModeKey] == "true" {
		sources, flag = []string{"none"}, nil
	}
	style, problem := config.ActiveOutputStyle(dir, sources, flag)
	cfg.OutputStyle = style
	e.reportSettings(ctx, task, session, session.ID+"/style", problem)
}
