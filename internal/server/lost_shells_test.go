package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #469: a background command ends with the daemon. The model, which waits
// to be told of its end, asked for its output and got "no shell in this session".
func TestLostBackgroundCommandIsReported(t *testing.T) {
	dir := t.TempDir()
	first := model.NewFake([]model.FakeTurn{{ToolCalls: []model.ToolCall{
		{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 60","description":"Wait a minute","run_in_background":true}`}}}, {Text: "it runs"}, {Text: "yes"}})
	srv := crashServer(t, dir, first, nil)
	crashSeed(t, srv)
	wantNoNotice(t, crashTurn(t, srv, first, "tsk_1"))
	if got := crashTurn(t, srv, first, "tsk_2"); strings.Contains(got, "did not finish") {
		t.Fatalf("it runs, and yet:\n%s", got)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	p := answers(2)
	srv = crashServer(t, dir, p, nil)
	wantIn(t, crashTurn(t, srv, p, "tsk_3"), `Background command "Wait a minute" (shell sh_`, "did not finish: the OnlyBash daemon ended while it ran", "continue")
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	p = answers(1)
	if got := crashTurn(t, crashServer(t, dir, p, nil), p, "tsk_4"); strings.Contains(got, "did not finish") {
		t.Errorf("told twice:\n%s", got)
	}
}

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
