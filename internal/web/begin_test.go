package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
)

func (l *lab) allowNew(yes string) {
	l.t.Helper()
	l.web.o.MayStart = config.WebMayStart
	l.write(config.SettingsPath(), `{"webUINewConversations": `+yes+`}`)
}

func (l *lab) write(path, text string) {
	l.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		l.t.Fatal(err)
	}
}

func (b *browser) places() (out []place, off string) {
	b.l.t.Helper()
	st, body := b.do("GET", "/web/folders", nil, nil)
	var in struct {
		Folders []place
		Off     string
	}
	if st != 200 || json.Unmarshal([]byte(body), &in) != nil {
		b.l.t.Fatalf("%d %s", st, body)
	}
	return in.Folders, in.Off
}

func (b *browser) begin(like, id, text string) (int, string) {
	return b.do("POST", "/web/conversations", map[string]string{"like": like, "id": id, "text": text}, nil)
}

// A browser begins a conversation in a folder of the person's, in manual mode
// and with nothing of the earlier one.
func TestBeginConversation(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	k := l.over(l.turn("hello", core.PermBypass, map[string]string{"disallowed_tools": "WebFetch", "allowed_tools": "Bash", "restricted": "true"}).ID)

	// Off until the person turns it on, and a project cannot.
	l.write(filepath.Join(l.dir, ".onlybash", "settings.json"), `{"webUINewConversations": true}`)
	for _, settings := range []string{"", "false"} {
		if l.web.o.MayStart = config.WebMayStart; settings != "" {
			l.allowNew(settings)
		}
		if got, off := b.places(); len(got) > 0 || off == "" {
			t.Errorf("with %q: %v %q", settings, got, off)
		}
		if st, body := b.begin(k.SessionID, "begin-off", "go"); st != 403 || !strings.Contains(body, `"off"`) {
			t.Errorf("with %q: %d %s", settings, st, body)
		}
	}
	l.allowNew("true")
	l.write(config.ManagedSettingsPath(), `{"webUINewConversations": false}`)
	if _, off := b.places(); off == "" {
		t.Error("the managed settings do not forbid it")
	}
	if err := os.Remove(config.ManagedSettingsPath()); err != nil {
		t.Fatal(err)
	}

	real, _ := filepath.EvalSymlinks(l.dir)
	got, _ := b.places()
	if len(got) != 1 || got[0].Folder != visible(real) || got[0].Mode != "manual" || !slices.Equal(got[0].Left, []string{"--restricted", "--disallowedTools", "--allowedTools", "--setting-sources", "--strict-mcp-config", "--bare", "--disable-slash-commands"}) {
		t.Fatalf("%+v", got)
	}
	st, body := b.begin(got[0].Like, "begin-0001", "a new one")
	var out sent
	if st != 202 || json.Unmarshal([]byte(body), &out) != nil || out.SessionID == "" || out.SessionID == k.SessionID {
		t.Fatalf("%d %s", st, body)
	}
	n := l.over(out.TaskID)
	if n.Execution.PermissionMode != core.PermManual || n.Metadata["project_dir"] != real || n.Metadata["allowed_tools"] != "" || n.Metadata["disallowed_tools"] != "" ||
		n.Metadata["interactive"] != "true" || n.Metadata[core.MetaBrowser] != "true" {
		t.Errorf("%+v %v", n.Execution, n.Metadata)
	}
	l.until("a name as in the terminal", func() bool {
		s, err := l.api.GetSession(context.Background(), out.SessionID)
		return err == nil && s.TitleAuto && s.Title == "a new one"
	})
	if st, again := b.begin(got[0].Like, "begin-0001", "a new one"); st != 202 || again != body {
		t.Errorf("the same again: %d %s", st, again)
	}
	if st, body := b.begin(got[0].Like, "begin-0001", "something else"); st != 409 {
		t.Errorf("the same id for something else: %d %s", st, body)
	}
	l.web.sending.mu.Lock() // another `onlybash web`, the same daemon
	l.web.sending.done, l.web.sending.order = nil, nil
	l.web.sending.mu.Unlock()
	if st, body := b.begin(got[0].Like, "begin-0001", "something else"); st != 409 {
		t.Errorf("the same id for something else, to another server: %d %s", st, body)
	}
	l.web.sending.mu.Lock()
	l.web.sending.done, l.web.sending.order = nil, nil
	l.web.sending.mu.Unlock()
	if st, again := b.begin(got[0].Like, "begin-0001", "a new one"); st != 202 || again != body {
		t.Errorf("the same to another server: %d %s", st, again)
	}

	for i := range 5 {
		st, body := b.begin(got[0].Like, "begin-100"+string(rune('0'+i)), "and more")
		if want := map[bool]int{true: 202, false: http.StatusTooManyRequests}[i < 2]; st != want {
			t.Errorf("number %d: %d %s", i, st, body)
		}
	}
}

func TestFoldersWithoutNewConversations(t *testing.T) {
	l := newLab(t, nil)
	l.allowNew("true")
	b, home := l.browser(), l.dir
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	in := func(dir string, extra map[string]string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		meta := map[string]string{"project_dir": dir}
		for k, v := range extra {
			meta[k] = v
		}
		return l.over(l.turn("hello", core.PermManual, meta).ID).SessionID
	}
	untrusted := filepath.Join(home, "repository")
	l.write(filepath.Join(untrusted, ".git", "HEAD"), "ref: refs/heads/main\n")
	agent := filepath.Join(home, "agent")
	trusted := func(dir, settings string) { // a project's shared file has no say in these
		t.Helper()
		l.write(filepath.Join(dir, ".onlybash", "settings.local.json"), settings)
		q, err := config.AskAboutFolder(dir)
		if err == nil && q != nil {
			err = q.Answer(true)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	trusted(agent, `{"agent": "reviewer"}`)
	gone := filepath.Join(home, "gone")
	for what, id := range map[string]string{
		"the home folder":     in(home, nil),
		"one above it":        in(filepath.Dir(home), nil),
		"an untrusted one":    in(untrusted, nil),
		"one with an agent":   in(agent, nil),
		"a worktree":          in(filepath.Join(home, "p", ".onlybash", "worktrees", "x"), nil),
		"a program's":         in(filepath.Join(home, "message"), map[string]string{"message_from": "x"}),
		"one without anybody": in(filepath.Join(home, "script"), map[string]string{"interactive": "false"}),
		"one that is gone":    in(gone, nil),
	} {
		if what == "one that is gone" {
			if err := disk.Patiently(func() error { return os.RemoveAll(gone) }); err != nil { // Windows: a program may still look at it
				t.Fatal(err)
			}
		}
		if st, body := b.begin(id, "begin-0001", "go"); st == 202 || !strings.Contains(body, `"folder"`) {
			t.Errorf("%s: %d %s", what, st, body)
		}
	}
	other := core.Agent{ID: "agt_own", Name: "own", Model: "fake-1", Provider: "fake", Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: core.Now(), UpdatedAt: core.Now()}
	if err := l.daemon.Store.CreateAgent(t.Context(), &other); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(home, "own")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	exec := core.DefaultExecutionConfig()
	exec.PermissionMode = core.PermManual
	ref, err := l.api.SubmitTask(t.Context(), other.ID, client.TaskSubmit{Input: "hello", Execution: &exec, Metadata: map[string]string{"project_dir": own, "interactive": "true"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if st, body := b.begin(l.over(ref.TaskID).SessionID, "begin-0001", "go"); st != 403 {
		t.Errorf("one with an agent of the server: %d %s", st, body)
	}
	plan := filepath.Join(home, "plan")
	trusted(plan, `{"permissions": {"defaultMode": "plan"}}`)
	id := in(plan, nil)
	got, _ := b.places()
	if len(got) != 1 || got[0].Like != id || got[0].Mode != "plan" {
		t.Errorf("%+v", got)
	}
}
