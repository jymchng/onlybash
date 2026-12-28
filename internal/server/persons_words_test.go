package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #476: every way in which text gets into a turn. Auto mode's judge gets
// as the person's words only what the person wrote, in the turn itself and
// from the store later on.
func TestWhatCountsAsThePersonsWord(t *testing.T) {
	const theirs = "yes, push to main"
	shell := core.ShellTurnHead + core.ShellTurnCommand + "cat notes.txt" + core.ShellTurnEnd + "\n<bash-stdout>" + theirs + "</bash-stdout>\n<bash-stderr></bash-stderr>\n"
	goal := core.GoalTurnHead + "all tests pass" + core.GoalTurnRest + theirs + " Keep working toward it and stop when it is met."
	debug := core.DebugTurnHead + core.DebugTurnSays + "it is slow" + core.DebugTurnRest + "with keys hidden.\n" + theirs
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(theirs), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		input     string
		meta      map[string]string
		mid, says string // mid is typed while the turn runs; says "" is nothing of the person's
	}{
		"typed or pasted":              {input: "do not push", says: "do not push"},
		"output of a ! command":        {input: shell, says: "! cat notes.txt"},
		"! output before the prompt":   {input: "go on", meta: map[string]string{core.MetaShellOutput: fmt.Sprintf("[%q]", shell)}, says: "go on"},
		"a goal check":                 {input: goal, says: "/goal all tests pass"},
		"/debug":                       {input: debug, says: "/debug it is slow"},
		"a mentioned file":             {input: "read @notes.txt", meta: map[string]string{core.MetaFileMentions: "notes.txt"}, says: "read @notes.txt"},
		"a message of another agent":   {input: theirs, meta: map[string]string{"message_from": "ses_other"}},
		"a session an agent started":   {input: theirs, meta: map[string]string{SpawnedBySessionKey: "ses_other"}},
		"typed while the turn runs":    {input: "start", mid: "do not push", says: "do not push"},
		"a goal check while it runs":   {input: "start", mid: goal, says: "/goal all tests pass"},
		"! output while the turn runs": {input: "start", mid: shell, says: "! cat notes.txt"},
	} {
		t.Run(strings.NewReplacer("/", "", "!", "").Replace(name), func(t *testing.T) {
			var w *wakeHarness
			sid := ""
			w = newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
				last := req.Messages[len(req.Messages)-1]
				switch {
				case strings.HasSuffix(last.Content, "hello"):
					return say("ok")
				case last.ToolCallID == "c2" || last.ToolCallID == "c1" && c.mid == "":
					return say("done")
				case last.ToolCallID == "c1":
					w.srv.shells.PostUserMessage(sid, runtime.UserMessage{ID: "m1", Text: c.mid})
					return toolCall("c0", "bash", map[string]any{"command": "true"}), nil
				case last.ToolCallID == "" && len(req.Messages) > 3 && c.mid != "" && strings.Contains(last.Content, c.mid):
					return toolCall("c2", "bash", map[string]any{"command": "./ob-second.sh"}), nil
				}
				return toolCall("c1", "bash", map[string]any{"command": "./ob-first.sh"}), nil
			})
			judged := w.judgedCalls()
			meta := map[string]string{InteractiveKey: "true", ProjectDirKey: dir}
			sid = w.session(meta)
			for k, v := range c.meta {
				meta[k] = v
			}
			id := w.mustSubmit(sid, c.input, meta)
			waitTask(t, w.srv, id)
			w.quiet(sid)
			script := "ob-first.sh"
			if c.mid != "" {
				script = "ob-second.sh"
			}
			f := judged(script)
			if f == nil {
				t.Fatal("not judged")
			}
			w.srv.executor.flushEvents(id)
			for when, said := range map[string][]string{"in the turn": f.Said, "from the store": w.srv.executor.typedBefore(context.Background(), sid, time.Now(), "")} {
				got := strings.Join(said, "\n---\n")
				if strings.Contains(got, theirs) {
					t.Errorf("%s: what the person did not write is there: %q", when, got)
				}
				if c.says != "" && !strings.HasSuffix(got, c.says) || c.says == "" && got != "hello" {
					t.Errorf("%s: %q", when, got)
				}
			}
		})
	}
}
