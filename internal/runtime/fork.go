package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// Fork says that a run works on with a copy of another conversation, which
// /subtask starts. Its system prompt names that conversation's session and
// files, so that both begin alike and the provider's prompt cache holds.
type Fork struct {
	SessionID     string
	ControlSocket string
	StateDir      string
}

// forkNote precedes the task in the copy.
const forkNote = "<system-reminder>\nYou are now a subagent that has a copy of the conversation above. The conversation itself goes on without you, in the same folder: change only what the task below needs, and leave to it what it was in the middle of. The session, socket and working-memory file named in the system prompt are that conversation's; use the transcript tool for yours. Do the task yourself. Your last message goes back to the conversation as the result.\n</system-reminder>\n\n"

// ForkTranscript gives the session with the state directory to a copy of the
// conversation in from, up to its last finished step. A step whose tool calls
// have no results yet stays out.
func ForkTranscript(u *Unsaved, from, to string) error {
	src, err := u.Open(filepath.Join(from, "memory", "transcript.json"))
	if err != nil {
		return errs.Errorf("read the conversation: %w", err)
	}
	entries := finishedSteps(src.Entries())
	for _, e := range entries {
		if err := copyImages(from, to, e.Images); err != nil {
			return errs.Errorf("copy an image: %w", err)
		}
	}
	dst := NewTranscript(filepath.Join(to, "memory", "transcript.json"))
	if err := dst.Replace(entries); err != nil {
		return errs.Errorf("copy the conversation: %w", err)
	}
	// The blocks added to its messages, its output style and how its MCP tools
	// are loaded: without them the
	// copy's requests would differ from the start.
	for _, name := range []string{"turn-context.json", styleFile, movedFile, deferredFile} {
		if data, err := os.ReadFile(filepath.Join(from, "memory", name)); err == nil {
			_ = os.WriteFile(filepath.Join(to, "memory", name), data, 0o600)
		}
	}
	return nil
}

func finishedSteps(entries []TranscriptEntry) []TranscriptEntry {
	done := map[string]bool{}
	for i := len(entries) - 1; i >= 0; i-- {
		switch e := entries[i]; e.Role {
		case model.RoleTool:
			done[e.ToolCallID] = true
		case model.RoleAssistant:
			for _, c := range e.ToolCalls {
				if !done[c.ID] {
					return entries[:i]
				}
			}
			return entries
		}
	}
	return entries
}

// InBackground runs a subagent of the session and delivers its answer there
// as a task notification. name is what it is called there.
func (r *Shells) InBackground(ctx context.Context, sessionID, desc, name string, run func(context.Context) (string, error)) {
	ended := r.named(sessionID, desc, name)
	r.inBackground(ctx, sessionID, func(ctx context.Context) (string, error) {
		defer ended()
		return run(ctx)
	}, func(answer string, err error) {
		r.agentEnded(sessionID, agentNotice(desc, name, answer, err), agentRow(desc, name, err))
	})
}

// AgentResumes records that a finished subagent of the session works on.
// ended delivers its answer as InBackground does.
func (r *Shells) AgentResumes(sessionID, desc, name string) (ended func(answer string, err error)) {
	free := r.named(sessionID, desc, name)
	r.AgentStarted(sessionID)
	return func(answer string, err error) {
		free()
		r.agentEnded(sessionID, agentNotice(desc, name, answer, err), agentRow(desc, name, err))
	}
}

func (r *Shells) inBackground(ctx context.Context, sessionID string, run func(context.Context) (string, error), ended func(answer string, err error)) {
	r.AgentStarted(sessionID)
	go func() {
		bg, cancel := context.WithCancel(context.WithoutCancel(ctx))
		defer cancel()
		if s := scriptOf(ctx); s.run != nil { // it ends with the workflow it works for
			defer context.AfterFunc(s.run, cancel)()
		}
		answer, err := run(bg)
		if errors.Is(err, ErrTeamEnded) {
			r.AgentGone(sessionID) // nobody is to hear of it
			return
		}
		ended(answer, err)
	}()
}

// seenAs is the session the system prompt describes.
func (cfg *Config) seenAs(ws *Workspace, tr *Transcript) (session, socket, transcript, artifacts string) {
	if f := cfg.Fork; f != nil {
		return f.SessionID, f.ControlSocket, filepath.Join(f.StateDir, "memory", "transcript.json"), filepath.Join(f.StateDir, "artifact")
	}
	return ws.SessionID, cfg.ControlSocket, tr.Path(), ws.Artifact
}
