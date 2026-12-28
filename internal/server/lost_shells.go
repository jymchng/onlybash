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

type lostShell struct{ id, title string }

func (l lostShell) notice() string {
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
			if runtime.IsSummary(en.Content) {
				for _, m := range carriedShell.FindAllStringSubmatch(en.Content, -1) {
					open = append(open, lostShell{m[1], m[2]})
				}
			}
		case model.RoleTool:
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
				open = append(open, lostShell{res.ShellID, title})
			}
		}
	}
	return open
}
