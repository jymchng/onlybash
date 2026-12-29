package tui

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

func saidInHistory(m *model) string { return stripANSI(strings.Join(m.history, "")) }

// sentServer answers like a daemon with one session and lists what is asked
// of it, in order, as "METHOD PATH BODY".
func sentServer(t *testing.T, tasks string) (*client.Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			switch {
			case r.URL.Path == "/v1/tasks":
				_, _ = w.Write([]byte(`{"tasks":[` + tasks + `]}`))
			case r.URL.Path == "/v1/sessions":
				_, _ = w.Write([]byte(`{"sessions":[{"session_id":"ses_1","title":"mine"},{"session_id":"ses_2","title":"docs","background":true}]}`))
			default:
				_, _ = w.Write([]byte(`{"session_id":"ses_1","background":true,"status":"running"}`))
			}
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b, _ := json.Marshal(body)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"session_id":"ses_new","task_id":"tsk_new"}`))
	}))
	t.Cleanup(srv.Close)
	return client.New(srv.URL), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

func TestStopCommand(t *testing.T) {
	m := newModel(plainOpts())
	if m.stopCommand() != nil || !strings.Contains(saidInHistory(&m), "Nothing to stop yet") {
		t.Fatalf("no session: %s", saidInHistory(&m))
	}
	c, sent := sentServer(t, `{"task_id":"tsk_1","session_id":"ses_1","state":"RUNNING"},{"task_id":"tsk_0","session_id":"ses_1","state":"COMPLETED"}`)
	m.opts.Client, m.sessionID, m.opts.SessionTitle = c, "ses_1", "mine"
	next, cmd := m.Update(m.stopCommand()())
	all := strings.Join(sent(), "\n")
	for _, want := range []string{"POST /v1/tasks/tsk_1/cancel", `PATCH /v1/sessions/ses_1 {"background":false}`, "POST /v1/sessions/ses_1/pause"} {
		if !strings.Contains(all, want) {
			t.Errorf("not asked: %s\n%s", want, all)
		}
	}
	if strings.Contains(all, "tsk_0/cancel") {
		t.Errorf("a finished turn was cancelled:\n%s", all)
	}
	var left *BackgroundedError
	if cmd == nil || !errors.As(next.(model).backgrounded, &left) || !strings.Contains(left.Notice(), "is stopped. Its conversation is kept: onlybash --resume ses_1") {
		t.Fatalf("left with %v", left)
	}
	// A failure stays here and says so.
	if m.applyStopped(&stoppedMsg{id: "ses_1", err: errors.New("no route")}) != nil || !strings.Contains(saidInHistory(&m), "Not stopped. ") {
		t.Fatalf("failure: %s", saidInHistory(&m))
	}
}

func TestBackgroundPrompt(t *testing.T) {
	m := newModel(plainOpts())
	c, sent := sentServer(t, "")
	m.opts.Client, m.sessionID = c, "ses_1"
	m.opts.Permission = core.PermManual

	// Idle: the prompt is the next turn, sent when the session is in the background.
	msg, ok := m.runCommand("/background", "run the tests")().(backgroundedMsg)
	if got := sent(); !ok || msg.sessionID != "ses_1" || len(got) != 2 || !strings.HasPrefix(got[0], `PATCH /v1/sessions/ses_1 {"background":true`) ||
		!strings.Contains(got[1], `"input":"run the tests"`) || !strings.Contains(got[1], `"permission_mode":"manual"`) || strings.Contains(got[1], "no_approval_queue") {
		t.Fatalf("idle: %+v\n%s", msg, strings.Join(got, "\n"))
	}
	// During a turn it goes to that turn.
	n := len(sent())
	m.running, m.taskID = true, "tsk_1"
	m.runCommand("/background", "and lint")()
	if got := strings.Join(sent()[n:], "\n"); !strings.Contains(got, "POST /v1/sessions/ses_1/messages") || strings.Contains(got, "/tasks") {
		t.Fatalf("during a turn:\n%s", got)
	}
	// With no conversation yet it starts one.
	n = len(sent())
	m.running, m.sessionID = false, ""
	msg, ok = m.runCommand("/background", "write a plan")().(backgroundedMsg)
	if got := strings.Join(sent()[n:], "\n"); !ok || msg.sessionID != "ses_new" || !strings.Contains(got, `"permission_mode":"manual"`) || !strings.Contains(got, `"input":"write a plan"`) {
		t.Fatalf("new: %+v\n%s", msg, got)
	}
}

func TestConfigPairs(t *testing.T) {
	for in, want := range map[string][]configPair{
		"theme=dark":                {{"theme", "dark"}},
		"a=1 b.c=two words d=":      {{"a", "1"}, {"b.c", "two words"}, {"d", ""}},
		`x={"k": "v w=1"} y=[1, 2]`: {{"x", `{"k": "v w=1"}`}, {"y", "[1, 2]"}},
		`s="a b" t=c`:               {{"s", "a b"}, {"t", "c"}},
	} {
		if got, bad := configPairs(in); bad != "" || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q %q", in, got, bad)
		}
	}
	for _, in := range []string{"theme", "=x"} {
		if _, bad := configPairs(in); bad == "" {
			t.Errorf("%s was taken", in)
		}
	}
}

func TestConfigSet(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	was := themeName()
	t.Cleanup(func() { SetTheme(was) })
	read := func() string { b, _ := os.ReadFile(config.SettingsPath()); return string(b) }
	m := newModel(plainOpts())
	m.opts.HistoryFile = filepath.Join(t.TempDir(), "history.jsonl")

	m.runCommand("/config", "theme=light editorMode=vim compactKeepTokens=5")
	if s := read(); !strings.Contains(s, `"theme": "light"`) || !strings.Contains(s, `"compactKeepTokens": 5`) || themeName() != "light" || m.vim == nil {
		t.Fatalf("theme %s, vim %v, file:\n%s\n%s", themeName(), m.vim != nil, s, saidInHistory(&m))
	}
	before := read()
	m.runCommand("/config", "nosuchkey=1")
	if read() != before || !strings.Contains(saidInHistory(&m), "nosuchkey is not saved.") {
		t.Fatalf("an unknown key: %s", saidInHistory(&m))
	}
	// A secret is neither saved, nor shown, nor kept in the history.
	for _, line := range []string{"providers.x.apiKey=hunter2hunter2", `providers={"x": {"apiKey": "hunter2hunter2"}}`, "env.MY_TOKEN=hunter2hunter2"} {
		m.recordInput("/config " + line)
		m.runCommand("/config", line)
	}
	kept, _ := os.ReadFile(m.opts.HistoryFile)
	if read() != before || strings.Contains(saidInHistory(&m)+string(kept)+strings.Join(m.inputHistory, ""), "hunter2") {
		t.Fatalf("a secret went further: %s", saidInHistory(&m))
	}
	m.runCommand("/config", "autoCompactTokens=1000")
	if !strings.Contains(read(), `"autoCompactTokens": 1000`) {
		t.Fatalf("taken for a secret: %s", saidInHistory(&m))
	}
	// A file that counts more is named.
	if err := os.MkdirAll(".onlybash", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".onlybash/settings.local.json", []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m.runCommand("/config", "theme=light")
	if !strings.Contains(strings.Join(strings.Fields(saidInHistory(&m)), ""), "settings.local.jsonsetsittoo") {
		t.Fatalf("overridden: %s", saidInHistory(&m))
	}
	m.runCommand("/config", "--help")
	if !strings.Contains(saidInHistory(&m), "permissions.defaultMode") || !strings.Contains(saidInHistory(&m), "statusLine") {
		t.Fatalf("help: %s", saidInHistory(&m))
	}
}

func TestDebugCommand(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	dir := t.TempDir()
	client, daemon := filepath.Join(dir, "client.log"), filepath.Join(dir, "daemon.log")
	secrets := []string{"abcdef123456789", "sk-ant-REALKEY1234567", "hunter2hunter2", "s3cr3tcookie", "pw4pw4"}
	log := `12:00:00 [api] GET /v1/x: Authorization: Bearer abcdef123456789
12:00:01 [events] {"headers":{"x-api-key":"hunter2hunter2"},"tokens":42,"text":"key sk-ant-REALKEY1234567 end"}
12:00:02 [api] {\"api_key\":\"hunter2hunter2\",\"Cookie\":\"s3cr3tcookie\"}
12:00:03 [api] GET https://me:pw4pw4@host/x → 503 in 9 ms
`
	if err := os.WriteFile(client, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(daemon, []byte("level=WARN session_id=ses_1 msg=mine token=hunter2hunter2\nlevel=WARN session_id=ses_9 msg=theirs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, sent := sentServer(t, "")
	m := newModel(plainOpts())
	opened := 0
	m.opts.Client, m.sessionID, m.opts.DaemonLog = c, "ses_1", daemon
	m.opts.OpenDebug = func() (string, error) { opened++; return client, nil }
	drain(t, m.runCommand("/debug", "answers are slow"))
	got := strings.Join(sent(), "\n")
	for _, want := range []string{"They say: answers are slow", "503 in 9 ms", ":42", "msg=mine"} {
		if !strings.Contains(got, want) {
			t.Errorf("not sent: %s\n%s", want, got)
		}
	}
	if strings.Contains(got, "theirs") || strings.Contains(got, daemon) || strings.Contains(got, client) {
		t.Errorf("sent:\n%s", got)
	}
	for _, s := range secrets {
		if strings.Contains(got, s) {
			t.Errorf("%s went to the model", s)
		}
	}
	if !m.running || opened != 1 || !strings.Contains(saidInHistory(&m), "Debug logging is on from here") {
		t.Fatalf("running %v, opened %d: %s", m.running, opened, saidInHistory(&m))
	}
	// Once on it stays on; the turn reads as it was typed.
	m.running = false
	m.runCommand("/debug", "")
	if opened != 1 {
		t.Fatal("a second log was opened")
	}
	if got := typedPrompt(m.debugPrompt("answers are slow")); got != "/debug answers are slow" {
		t.Fatalf("typed: %q", got)
	}
	if got := typedPrompt(m.debugPrompt("")); got != "/debug" {
		t.Fatalf("typed: %q", got)
	}
}

func TestListAgents(t *testing.T) {
	c, _ := sentServer(t, `{"task_id":"tsk_2","session_id":"ses_2","state":"RUNNING","metadata":{"project_dir":"/work/docs"}}`)
	m := newModel(plainOpts())
	m.opts.Client, m.sessionID, m.opts.SessionTitle = c, "ses_1", "mine"
	m.subagents = []subagentEntry{{TaskID: "tsk_c", Name: "explorer", State: core.TaskRunning, Brief: "look around"}}
	next, _ := m.Update(m.listAgentsCommand()())
	m = next.(model)
	got := saidInHistory(&m)
	for _, want := range []string{"This session: mine · ses_1", "explorer · running · look around", "docs · working · ses_2 · /work/docs"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

// Conversations without a name, such as those of -p, are told apart by what was
// asked last.
func TestListAgentsWithoutANameOfTheirOwn(t *testing.T) {
	m := newModel(plainOpts())
	m.applyAgentsListed(&agentsListedMsg{sessions: []hubSession{
		{SessionID: "ses_a", Name: "onlybash-cli", Brief: "count the tests of the parser and of the printer"},
		{SessionID: "ses_b", Name: "onlybash-cli", Title: "parser", Brief: "go on"}, {SessionID: "ses_c", Name: "helper", Brief: "go on"},
	}})
	got := saidInHistory(&m)
	for _, want := range []string{"“count the tests of the parser and of th…” · idle · ses_a", "parser · idle · ses_b", "helper · idle · ses_c"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestSmallCommandNames(t *testing.T) {
	m := newModel(plainOpts())
	for typed, want := range map[string]string{"/bashes": "/tasks", "/peers": "/list-agents", "/settings": "/config", "/stats": "/stats", "/stop": "/stop", "/debug": "/debug"} {
		if name, _, ok := m.slashLine(typed); !ok || fullCommandName(name) != want {
			t.Errorf("%s is %s (%v)", typed, fullCommandName(name), ok)
		}
	}
	m.runCommand("/stats", "")
	if m.info == nil || m.info.tabs[m.info.tab] != "Stats" {
		t.Fatal("/stats does not open on Stats")
	}
}
