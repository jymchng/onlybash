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
		"running":            {nil, "[{sh_1 npm run dev}]"},
		"asked while it ran": {[]runtime.TranscriptEntry{call("shell_output", `{"shell_id":"sh_1"}`), result("shell_output", `{"ok":true,"shell_id":"sh_1","state":"running"}`)}, "[{sh_1 npm run dev}]"},
		"told":               {[]runtime.TranscriptEntry{user(`Background command "npm run dev" (shell sh_1) completed (exit code 0).`)}, "[]"},
		"seen to end":        {[]runtime.TranscriptEntry{call("shell_output", `{"shell_id":"sh_1"}`), result("shell_output", `{"ok":true,"shell_id":"sh_1","state":"completed"}`)}, "[]"},
		"stopped":            {[]runtime.TranscriptEntry{call("kill_shell", `{"shell_id":"sh_1"}`), result("kill_shell", `{"ok":true,"message":"Stopped."}`)}, "[]"},
		"not stopped":        {[]runtime.TranscriptEntry{call("kill_shell", `{"shell_id":"sh_1"}`), result("kill_shell", `{"ok":false,"error":"no"}`)}, "[{sh_1 npm run dev}]"},
		"in a summary":       {[]runtime.TranscriptEntry{summary}, "[{sh_1 npm run dev} {sh_7 make all (Build)}]"},
	} {
		if got := fmt.Sprint(lostShells(append(begun[:2:2], c.more...))); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
