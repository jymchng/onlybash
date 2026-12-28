package server

import (
	"context"
	"slices"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// startTelemetry reads once, at the start, whether the person exports usage.
func (s *Server) startTelemetry(version string) {
	cfg := config.Telemetry()
	for _, p := range cfg.Problems {
		s.Logger.Warn(p)
	}
	if !cfg.On() {
		return
	}
	s.telemetry = telemetry.Start(cfg, telemetry.Options{Version: version, User: telemetry.UserID(config.Home()), Log: s.Logger})
	s.exports = cfg.Summary()
	s.Logger.Info("OpenTelemetry export is on", "exports", s.exports)
	s.closers = append(s.closers, func() error { s.telemetry.Close(); return nil })
}

// Exports says what is sent to the person's own collector, "" for nothing.
func (s *Server) Exports() string { return s.exports }

// outside is the counter for what happens in a conversation outside a run.
// last is its latest prompt, nil when it is about none.
func (s *Server) outside(sessionID string, last *core.Task) *telemetry.Run {
	a := telemetry.About{Session: sessionID}
	if last != nil {
		a.Prompt = last.ID
	}
	return s.telemetry.Run(a)
}

// telemetry is the counter of a task's run, nil while telemetry is off.
func (e *Executor) telemetry(ctx context.Context, task *core.Task, conversation string, subagent bool) *telemetry.Run {
	x := e.srv.telemetry
	if x == nil {
		return nil
	}
	a := telemetry.About{Session: conversation, Entrypoint: "sdk-cli", Subagent: subagent, Agent: task.Metadata[agentDefinitionKey]}
	if task.Metadata[InteractiveKey] == "true" || task.Metadata[PromptUserKey] == "true" {
		a.Entrypoint = "cli"
	}
	if a.Agent != "" { // a file can take a built-in's name: then it is the person's
		d, err := e.agents(task).Find(a.Agent)
		a.BuiltinAgent = err == nil && d.Scope == agentdefs.ScopeBuiltin
	}
	if subagent {
		a.ID = task.SessionID
	}
	top := task
	for range maxConversationDepth { // up to the person's prompt
		parent, err := e.srv.Store.GetTask(ctx, top.ParentTaskID)
		if top.ParentTaskID == "" || err != nil {
			break
		}
		top = parent
	}
	a.Prompt = top.ID
	return x.Run(a)
}

// startType is Claude Code's start_type for the source of a SessionStart.
func startType(source string) string {
	switch {
	case source == "":
		return ""
	case slices.Contains([]string{runtime.StartResume, runtime.StartFork}, source):
		return "resume"
	}
	return "fresh"
}
