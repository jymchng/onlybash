package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

func onHost(t *testing.T) model {
	t.Helper()
	m := newModel(plainOpts())
	m.opts.Client = client.New("http://127.0.0.1:1").Rebase("/v1/remote/hosts/box")
	m.opts.RemoteServer, m.opts.Attached, m.opts.Workspace = true, true, t.TempDir()
	return m
}

// "!" ran on this computer, in the folder of that name here, and the model
// took the output for the host's.
func TestShellInAConversationOnAHost(t *testing.T) {
	m := onHost(t)
	m.startShell("cat where.txt")
	if m.shellRunning {
		t.Fatal("the command runs here")
	}
	if got := strings.Join(strings.Fields(saidInHistory(&m)), " "); !strings.Contains(got, "!cat where.txt ⎿ Not run: this conversation works on box") {
		t.Fatal(got)
	}
	m.execCommand("/memory")
	if m.memoryPanel != nil || !strings.Contains(saidInHistory(&m), "its memory files are there") {
		t.Error("/memory shows this computer's files")
	}
	here := newModel(plainOpts())
	here.opts.Client = client.New("http://127.0.0.1:1")
	if here.startShell("true"); !here.shellRunning {
		t.Fatal("not run in a conversation here")
	}
	here.interruptShell("esc")
}

func TestErrorOfAHost(t *testing.T) {
	m := onHost(t)
	for _, c := range []struct {
		err  error
		want string
	}{
		{&client.APIError{Status: 502, Code: "remote_host", Message: `host "box": timed out`}, `box does not answer (host "box": timed out). What runs there goes on. Try again. Check it: onlybash remote test box`},
		{&client.APIError{Status: 401, Code: "unauthorized", Message: "bad"}, "box refused the token. Give it the right one: onlybash remote login box"},
		{&client.APIError{Status: 500, Code: "internal", Message: "disk full"}, "OnlyBash on box failed: disk full. Try again."},
		{errors.New("a sentence"), "a sentence"},
	} {
		if got := m.errText(c.err, ""); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
}
