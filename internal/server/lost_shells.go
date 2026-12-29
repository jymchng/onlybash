package server

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A background command ends with the daemon, and its record too. The model was
// told that it hears of the end, so it is told of this one as well.

// noteLostShells queues a notice for each background command of the session
// that the transcript has as running and that this daemon does not know.
func (e *Executor) noteLostShells(s *core.Session) error {
	ws, err := e.workspace(s)
	if err != nil {
		return err
	}
	tr, err := e.srv.transcripts.Open(filepath.Join(ws, "memory", "transcript.json"))
	if err != nil {
		return err
	}
	for _, sh := range lostShells(tr.Entries()) {
		if _, known := e.srv.shells.Get(sh.id); !known {
			e.srv.shells.Notify(s.ID, sh.notice())
		}
	}
	return nil
}

type lostShell struct{ id, title, run, script string } // run and script: a workflow's

// workflowStarted finds the answer of a workflow's start, of the tool or of
// /NAME, whose prompt has it in its text.
var workflowStarted = lazyregexp.New(`\{[^\n]*"status":"started","workflow":[^\n]*\}`)

func (l lostShell) notice() string {
	if l.run != "" {
		return fmt.Sprintf("Workflow %q (shell %s) did not finish: the OnlyBash daemon ended while it ran.\nThe answers of its agents that finished are kept. If the user wants it to go on, call workflow with scriptPath %q and resumeFromRunId %q.", l.title, l.id, l.script, l.run)
	}
	return fmt.Sprintf("Background command %q (shell %s) did not finish: the OnlyBash daemon ended while it ran.\nIts output is gone; what it wrote to files is there. Start it again only if it is still needed.", l.title, l.id)
}

// carriedShell is a line of a summary about a command that still ran.
var carriedShell = lazyregexp.New(`(?m)^- command (\w+): (.*)$`)

// lostShells are the background commands of the entries of which no later one
// tells the end, the oldest first. A rewind, /clear or a summary may have
// taken one away: that is not told again.
func lostShells(entries []runtime.TranscriptEntry) (open []lostShell) {
	calls := map[string]string{} // arguments by call id
	gone := func(id string) {
		for i, sh := range open {
			if sh.id == id {
				open = append(open[:i:i], open[i+1:]...)
				return
			}
		}
	}
	workflow := func(text string) {
		var w struct {
			Shell  string `json:"shell_id"`
			Run    string `json:"run_id"`
			Name   string `json:"workflow"`
			Script string `json:"script_path"`
		}
		if json.Unmarshal([]byte(workflowStarted.FindString(text)), &w) == nil && w.Shell != "" && w.Run != "" {
			open = append(open, lostShell{w.Shell, w.Name, w.Run, w.Script})
		}
	}
	for _, en := range entries {
		for _, c := range en.ToolCalls {
			calls[c.ID] = c.Arguments
		}
		switch en.Role {
		case model.RoleUser:
			for _, sh := range open {
				if strings.Contains(en.Content, "(shell "+sh.id+")") {
					gone(sh.id)
				}
			}
			for _, sh := range open { // the end of a workflow names no shell
				if sh.run != "" && strings.Contains(en.Content, fmt.Sprintf("Workflow %q ", sh.title)) {
					gone(sh.id)
					break
				}
			}
			workflow(en.Content)
			if runtime.IsSummary(en.Content) {
				for _, m := range carriedShell.FindAllStringSubmatch(en.Content, -1) {
					open = append(open, lostShell{id: m[1], title: m[2]})
				}
			}
		case model.RoleTool:
			if en.Name == runtime.ActionWorkflow {
				workflow(en.Content)
				continue
			}
			var res struct {
				ShellID    string `json:"shell_id"`
				Background bool   `json:"background"`
				State      string `json:"state"`
				OK         bool   `json:"ok"`
			}
			if json.Unmarshal([]byte(en.Content), &res) != nil || !res.OK {
				continue
			}
			var args struct {
				Command     string `json:"command"`
				Description string `json:"description"`
				ShellID     string `json:"shell_id"`
			}
			_ = json.Unmarshal([]byte(calls[en.ToolCallID]), &args)
			switch {
			case en.Name == "kill_shell":
				gone(args.ShellID)
			case en.Name == "shell_output" && res.State != runtime.ShellRunning:
				gone(res.ShellID)
			case en.Name == "bash" && res.ShellID != "" && res.Background:
				title := args.Description
				if title == "" {
					title = args.Command
				}
				open = append(open, lostShell{id: res.ShellID, title: title})
			}
		}
	}
	return open
}
