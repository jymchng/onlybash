package server

import (
	"fmt"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func TestLostShells(t *testing.T) {
	t.Parallel()
	call := func(name, args string) runtime.TranscriptEntry {
		return runtime.TranscriptEntry{Role: "assistant", ToolCalls: []model.ToolCall{{ID: "c_" + name, Name: name, Arguments: args}}}
	}
	result := func(name, content string) runtime.TranscriptEntry {
		return runtime.TranscriptEntry{Role: "tool", Name: name, ToolCallID: "c_" + name, Content: content}
	}
	user := func(text string) runtime.TranscriptEntry {
		return runtime.TranscriptEntry{Role: "user", Content: text}
	}
	begun := []runtime.TranscriptEntry{call("bash", `{"command":"npm run dev"}`), result("bash", `{"background":true,"ok":true,"shell_id":"sh_1"}`)}
	summary := user("This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\nSummary:\nx\n\nStill running in the background when the summary was made.\n- command sh_7: make all (Build)\n- agent floors: Count")
	for name, c := range map[string]struct {
		more []runtime.TranscriptEntry
		want string
	}{
		"running":            {nil, "[{sh_1 npm run dev  }]"},
		"asked while it ran": {[]runtime.TranscriptEntry{call("shell_output", `{"shell_id":"sh_1"}`), result("shell_output", `{"ok":true,"shell_id":"sh_1","state":"running"}`)}, "[{sh_1 npm run dev  }]"},
		"told":               {[]runtime.TranscriptEntry{user(`Background command "npm run dev" (shell sh_1) completed (exit code 0).`)}, "[]"},
		"seen to end":        {[]runtime.TranscriptEntry{call("shell_output", `{"shell_id":"sh_1"}`), result("shell_output", `{"ok":true,"shell_id":"sh_1","state":"completed"}`)}, "[]"},
		"stopped":            {[]runtime.TranscriptEntry{call("kill_shell", `{"shell_id":"sh_1"}`), result("kill_shell", `{"ok":true,"message":"Stopped."}`)}, "[]"},
		"not stopped":        {[]runtime.TranscriptEntry{call("kill_shell", `{"shell_id":"sh_1"}`), result("kill_shell", `{"ok":false,"error":"no"}`)}, "[{sh_1 npm run dev  }]"},
		"in a summary":       {[]runtime.TranscriptEntry{summary}, "[{sh_1 npm run dev  } {sh_7 make all (Build)  }]"},
	} {
		if got := fmt.Sprint(lostShells(append(begun[:2:2], c.more...))); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// A workflow that /NAME or the model started is told as lost too, once, with
// how to go on with it.
func TestLostWorkflows(t *testing.T) {
	t.Parallel()
	const started = `{"message":"It runs in the background.","run_id":"wf_1","script_path":"/s/script.js","shell_id":"sh_2","status":"started","workflow":"walk"}`
	slash := runtime.TranscriptEntry{Role: "user", Content: "<command-name>/walk</command-name>\nThe user started the saved workflow \"walk\" (walks) with /walk. " + started + "\n\nTell the user in one sentence that it runs."}
	tool := runtime.TranscriptEntry{Role: "tool", Name: runtime.ActionWorkflow, ToolCallID: "c", Content: started}
	for name, start := range map[string]runtime.TranscriptEntry{"slash": slash, "tool": tool} {
		lost := lostShells([]runtime.TranscriptEntry{start})
		if len(lost) != 1 || lost[0] != (lostShell{"sh_2", "walk", "wf_1", "/s/script.js"}) {
			t.Fatalf("%s: %v", name, lost)
		}
		for _, end := range []string{`Workflow "walk" finished (4 agents, 16s). Its result:` + "\nx", `Workflow "walk" was stopped by the user (1 agent, 2s).`, lost[0].notice()} {
			if got := lostShells([]runtime.TranscriptEntry{start, {Role: "user", Content: end}}); len(got) != 0 {
				t.Errorf("%s, told of %q: %v", name, end, got)
			}
		}
	}
}
